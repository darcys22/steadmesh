package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"
)

// netprobeMain verifies NetworkPolicy enforcement for the controller's probe
// Pod: it exits 0 iff an HTTP GET to --allowed connects (any status) and the
// denied endpoint resolves but cannot accept a TCP connection. The controller
// reads the verdict from Pod status via termPath (/dev/termination-log).
func netprobeMain(args []string, stdout, stderr io.Writer, termPath string) int {
	fs := flag.NewFlagSet("netprobe", flag.ContinueOnError)
	fs.SetOutput(stderr)
	allowed := fs.String("allowed", "", "URL that must be reachable")
	denied := fs.String("denied", "", "URL that must not be reachable")
	timeout := fs.Duration("timeout", 3*time.Second, "per-request timeout")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *allowed == "" || *denied == "" {
		fmt.Fprintln(stderr, "netprobe: --allowed and --denied are required")
		return 2
	}
	allowedErr := connects(*allowed, *timeout)
	blocked, deniedErr := deniedTCPBlocked(*denied, *timeout)
	ok := allowedErr == nil && deniedErr == nil && blocked
	msg := fmt.Sprintf("netprobe: allowed %s: %s; denied %s: blocked=%v error=%v; enforced=%v", *allowed, verdict(allowedErr), *denied, blocked, deniedErr, ok)
	fmt.Fprintln(stdout, msg)
	if termPath != "" {
		_ = os.WriteFile(termPath, []byte(msg+"\n"), 0o644)
	}
	if ok {
		return 0
	}
	return 1
}

// A DNS failure or a TLS/authentication error does not prove that egress
// policy blocked the connection. Test each address at the transport layer.
func deniedTCPBlocked(endpoint string, timeout time.Duration) (bool, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return false, fmt.Errorf("invalid denied URL")
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return false, fmt.Errorf("invalid denied port %q", port)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return false, err
	}
	if len(addrs) == 0 {
		return false, fmt.Errorf("denied endpoint has no address")
	}
	for _, addr := range addrs {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(addr.String(), port), timeout)
		if err == nil {
			conn.Close()
			return false, nil
		}
	}
	return true, nil
}

func verdict(err error) string {
	if err == nil {
		return "connected"
	}
	return "failed (" + err.Error() + ")"
}

// connects performs a GET and reports nil when a connection was made and an
// HTTP response (any status) was received.
func connects(url string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	c := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("timeout after %v", timeout)
		}
		return err
	}
	resp.Body.Close()
	return nil
}
