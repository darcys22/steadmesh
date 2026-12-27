// Command platform runs the trusted platform service: the seat and controller
// runtime API, channel ingress, outbox delivery, the capability gateway and the
// wake scheduler.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/darcys22/steadmesh/connectors"
	"github.com/darcys22/steadmesh/connectors/browsersession"
	"github.com/darcys22/steadmesh/connectors/github"
	"github.com/darcys22/steadmesh/connectors/linear"
	"github.com/darcys22/steadmesh/connectors/model"
	"github.com/darcys22/steadmesh/connectors/secretref"
	"github.com/darcys22/steadmesh/connectors/slack"
	"github.com/darcys22/steadmesh/connectors/terminal"
	"github.com/darcys22/steadmesh/services/auth"
	"github.com/darcys22/steadmesh/services/components"
	"github.com/darcys22/steadmesh/services/connections"
	"github.com/darcys22/steadmesh/services/platform"
	"github.com/darcys22/steadmesh/services/representative"
	"github.com/darcys22/steadmesh/services/store"
)

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return d
	}
	return def
}

type config struct {
	consoleProjectCompartments                                                                string
	consoleReviewPrivateChats                                                                 bool
	component, componentURLs                                                                  string
	credentialLedgerKey                                                                       string
	representativeConfigFile, representativeListenAddr                                        string
	databaseURL, listenAddr, metricsListenAddr, controllerUser, consoleUser, secretsNamespace string
	vaultAddr, vaultRole, vaultMount, vaultJWT                                                string
	credentialRefresh, credentialGrace, credentialMaxStale, retirementGrace                   time.Duration
}

func main() {
	var c config
	flag.StringVar(&c.component, "component", env("STEADMESH_COMPONENT", "core"), "platform role: core, board, tasks, memory, messages, delegation, slack or human-chat")
	flag.StringVar(&c.componentURLs, "component-urls", env("STEADMESH_COMPONENT_URLS", ""), "core-only JSON mapping from component names to private service URLs")
	// Read the key only from the environment; never put a secret in process arguments.
	c.credentialLedgerKey = os.Getenv("CREDENTIAL_LEDGER_KEY")
	flag.StringVar(&c.representativeConfigFile, "representative-config-file", env("REPRESENTATIVE_CONFIG_FILE", ""), "projected Secret JSON file; empty disables the external MCP listener")
	flag.StringVar(&c.representativeListenAddr, "representative-listen-addr", env("REPRESENTATIVE_LISTEN_ADDR", ":8082"), "dedicated external representative MCP listener address")
	flag.StringVar(&c.databaseURL, "database-url", env("DATABASE_URL", ""), "Postgres connection string")
	flag.StringVar(&c.listenAddr, "listen-addr", env("LISTEN_ADDR", ":8080"), "address for the API, /healthz and /readyz")
	flag.StringVar(&c.metricsListenAddr, "metrics-listen-addr", env("METRICS_LISTEN_ADDR", ":9090"), "dedicated Prometheus scrape address (empty disables scraping)")
	flag.StringVar(&c.controllerUser, "controller-username", env("CONTROLLER_USERNAME", "system:serviceaccount:steadmesh-system:steadmesh-controller"),
		"the only identity accepted on /internal/v1")
	flag.StringVar(&c.consoleProjectCompartments, "console-project-compartments", env("CONSOLE_PROJECT_COMPARTMENTS", ""), "comma-separated additional classified compartments for shared project review; default compartment is always allowed")
	privateChats, _ := strconv.ParseBool(env("CONSOLE_REVIEW_PRIVATE_CHATS", "false"))
	flag.BoolVar(&c.consoleReviewPrivateChats, "console-review-private-chats", privateChats, "allow trusted console operators to review private human and external conversations")
	flag.StringVar(&c.consoleUser, "console-username", env("CONSOLE_USERNAME", ""),
		"the only identity accepted on the read-only /console/v1 API; empty disables the console API")
	flag.StringVar(&c.secretsNamespace, "secrets-namespace", env("SECRETS_NAMESPACE", "steadmesh-system"), "namespace of k8s: secret references")
	flag.StringVar(&c.vaultAddr, "vault-addr", env("VAULT_ADDR", ""), "Vault address; empty disables vault: secret references")
	flag.StringVar(&c.vaultRole, "vault-role", env("VAULT_ROLE", "steadmesh-platform"), "Vault Kubernetes auth role")
	flag.StringVar(&c.vaultMount, "vault-mount", env("VAULT_MOUNT", ""), "Vault KV v2 mount (default secret)")
	flag.StringVar(&c.vaultJWT, "vault-jwt-path", env("VAULT_JWT_PATH", ""), "ServiceAccount token for Vault login (default in-cluster token)")
	flag.DurationVar(&c.credentialRefresh, "credential-refresh-interval", envDuration("CREDENTIAL_REFRESH_INTERVAL", connections.DefaultRefreshInterval),
		"how often every connection secret is re-resolved (Vault poll and watch backstop)")
	flag.DurationVar(&c.credentialGrace, "credential-grace", envDuration("CREDENTIAL_GRACE", connections.DefaultGrace),
		"how long the previous credential stays in use after its replacement is rejected or its secret is deleted")
	flag.DurationVar(&c.credentialMaxStale, "credential-max-stale", envDuration("CREDENTIAL_MAX_STALE", connections.DefaultMaxStale),
		"how long a credential stays in use while its secret cannot be read")
	flag.DurationVar(&c.retirementGrace, "retirement-grace", envDuration("RETIREMENT_GRACE", store.DefaultRetirementGrace),
		"how long a seat removed from the declaration may wind down (finish its turn, hand over) before it is retired; 0 retires it at once")
	flag.Parse()

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(c, log); err != nil {
		log.Error("platform stopped", "error", err)
		os.Exit(1)
	}
}

// retirementGrace maps the flag to platform.Options, where zero means the
// default and a negative value means none.
func retirementGrace(d time.Duration) time.Duration {
	if d <= 0 {
		return -1
	}
	return d
}

func run(c config, log *slog.Logger) error {
	role, err := components.ParseRole(c.component)
	if err != nil {
		return err
	}
	routes, err := components.ParseRoutes(c.componentURLs)
	if err != nil {
		return err
	}
	if !role.IsCore() && (len(routes) != 0 || c.representativeConfigFile != "" || c.consoleUser != "") {
		return errors.New("component routes, console and representative listeners are core-only")
	}
	if c.databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	var ledgerKey []byte
	if c.credentialLedgerKey != "" {
		var err error
		ledgerKey, err = base64.StdEncoding.DecodeString(c.credentialLedgerKey)
		if err != nil || len(ledgerKey) != 32 {
			return errors.New("CREDENTIAL_LEDGER_KEY must be base64-encoded 32 bytes")
		}
	}
	var externalAuth *representative.FileAuthenticator
	if c.representativeConfigFile != "" {
		var err error
		externalAuth, err = representative.NewFileAuthenticator(c.representativeConfigFile)
		if err != nil {
			return fmt.Errorf("representative gateway configuration: %w", err)
		}
		if c.representativeListenAddr == "" || c.representativeListenAddr == c.listenAddr || c.representativeListenAddr == c.metricsListenAddr {
			return errors.New("representative gateway requires a separate listener")
		}
	}
	if c.metricsListenAddr != "" && c.metricsListenAddr == c.listenAddr {
		return errors.New("metrics requires a separate listener")
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, c.databaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	kcfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(clientcmd.NewDefaultClientConfigLoadingRules(), nil).ClientConfig()
	if err != nil {
		return fmt.Errorf("kubernetes config: %w", err)
	}
	kube, err := kubernetes.NewForConfig(kcfg)
	if err != nil {
		return err
	}
	var secrets connectors.Secrets
	resolvers := map[string]connectors.Secrets{}
	if role.IsCore() || role.Adapter() != "" {
		resolvers["k8s"] = secretref.NewKubernetes(kube, c.secretsNamespace)
	}
	var vaultLogin *secretref.Vault
	if c.vaultAddr != "" && (role.IsCore() || role.Adapter() != "") {
		v, err := secretref.NewVault(c.vaultAddr, c.vaultRole, c.vaultMount, c.vaultJWT)
		if err != nil {
			return fmt.Errorf("vault: %w", err)
		}
		resolvers["vault"] = v
		vaultLogin = v
	}

	if len(resolvers) != 0 {
		secrets = secretref.NewMulti(resolvers)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	if vaultLogin != nil {
		// The platform's own Vault login, separate from the credentials
		// stored in Vault (those are reported per connection).
		reg.MustRegister(
			prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "steadmesh_vault_login_ok",
				Help: "1 when the platform holds a valid Vault login."}, func() float64 {
				if vaultLogin.LoginStatus().LoggedIn {
					return 1
				}
				return 0
			}),
			prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "steadmesh_vault_login_expiry_seconds",
				Help: "Seconds until the platform's Vault login lease ends (0 when it does not expire)."}, func() float64 {
				if exp := vaultLogin.LoginStatus().ExpiresAt; !exp.IsZero() {
					return time.Until(exp).Seconds()
				}
				return 0
			}),
		)
	}
	p := platform.New(ctx, platform.Options{
		Component:                  role,
		ComponentRoutes:            routes,
		Store:                      st,
		Auth:                       auth.NewTokenReview(kube, st, c.controllerUser, c.consoleUser),
		Console:                    c.consoleUser != "",
		ConsoleProjectCompartments: parseCompartments(c.consoleProjectCompartments),
		ConsoleReviewPrivateChats:  c.consoleReviewPrivateChats,
		Factories: connections.Factories{
			Communication: map[string]func(connectors.Config) (connectors.Communication, error){"slack": slack.New, "terminal": terminal.New},
			Tracker:       map[string]func(connectors.Config) (connectors.Tracker, error){"linear": linear.New, "github": github.New, "browser_session": browsersession.New},
			Model:         map[string]func(connectors.Config) (connectors.Model, error){"anthropic": model.New, "openai": model.New, "model": model.New},
		},
		Secrets:             secrets,
		CredentialLedgerKey: ledgerKey,
		CredentialRefresh:   c.credentialRefresh,
		CredentialGrace:     c.credentialGrace,
		CredentialMaxStale:  c.credentialMaxStale,
		RetirementGrace:     retirementGrace(c.retirementGrace),
		Registry:            reg,
		Log:                 log,
	})
	if err := p.Start(ctx); err != nil {
		return err
	}
	srv := &http.Server{Addr: c.listenAddr, Handler: p.Handler, ReadHeaderTimeout: 10 * time.Second}
	servers := []*http.Server{srv}
	if c.metricsListenAddr != "" {
		servers = append(servers, &http.Server{Addr: c.metricsListenAddr, Handler: p.MetricsHandler, ReadHeaderTimeout: 5 * time.Second})
	}
	if externalAuth != nil {
		servers = append(servers, &http.Server{Addr: c.representativeListenAddr, Handler: representative.New(st, externalAuth), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10})
	}
	errc := make(chan error, len(servers))
	for _, server := range servers {
		go func() { errc <- server.ListenAndServe() }()
	}
	log.Info("platform listening", "component", role, "addr", c.listenAddr, "metrics_addr", c.metricsListenAddr)

	select {
	case err = <-errc:
		stop()
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, server := range servers {
		err = errors.Join(err, server.Shutdown(shutdown))
	}
	p.Wait()
	return err
}

func parseCompartments(raw string) []string {
	out := []string{}
	for _, key := range strings.Split(raw, ",") {
		if key = strings.TrimSpace(key); key != "" {
			out = append(out, key)
		}
	}
	return out
}
