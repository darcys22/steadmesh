package main

import (
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Token and endpoint are provided separately from model-accessible seat config.
func runApprovals(args []string) error {
	fs := flag.NewFlagSet("approvals", flag.ContinueOnError)
	endpoint := fs.String("endpoint", os.Getenv("STEADMESH_APPROVAL_URL"), "platform URL (HTTPS or loopback port-forward)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	parts := fs.Args()
	if len(parts) == 0 {
		return errors.New("usage: orgctl approvals [--endpoint URL] list | show ID | approve ID HASH | deny ID HASH")
	}
	u, err := url.Parse(*endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return errors.New("set --endpoint to an HTTPS platform address or a loopback port-forward")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/v1/connector-approvals"
	method := http.MethodGet
	switch {
	case parts[0] == "list" && len(parts) == 1:
	case parts[0] == "show" && len(parts) == 2,
		(parts[0] == "approve" || parts[0] == "deny") && len(parts) == 3:
		id, err := uuid.Parse(parts[1])
		if err != nil {
			return fmt.Errorf("invalid approval id: %w", err)
		}
		u.Path += "/" + id.String()
		if len(parts) == 3 {
			b, err := hex.DecodeString(parts[2])
			if err != nil || len(b) != 32 {
				return errors.New("use the binding_hash returned by show")
			}
			action := "approved"
			if parts[0] == "deny" {
				action = "denied"
			}
			u.Path += "/" + action + "/" + hex.EncodeToString(b)
			method = http.MethodPost
		}
	default:
		return errors.New("expected list, show ID, approve ID HASH, or deny ID HASH")
	}
	token := os.Getenv("STEADMESH_APPROVAL_TOKEN")
	if token == "" {
		return errors.New("set STEADMESH_APPROVAL_TOKEN to a user token for audience steadmesh-approval")
	}
	req, err := http.NewRequest(method, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	c := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("review request failed: %s", res.Status)
	}
	_, err = io.Copy(os.Stdout, res.Body)
	return err
}
