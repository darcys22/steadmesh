package kube

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	seatruntime "github.com/darcys22/steadmesh/runtime"
	corev1 "k8s.io/api/core/v1"
)

// WorkloadOptions resolves the operator's endpoint in the trusted controller.
// A classified workload only receives the resulting hosts file. The original
// URL stays intact for HTTP routing and TLS name verification.
func (b *Backend) WorkloadOptions(ctx context.Context, s *seatruntime.Seat) (Options, error) {
	o := b.o
	if s.Manifest.FlowCompartment != "" {
		if err := o.pinEndpoint(ctx, o.PlatformURL); err != nil {
			return Options{}, err
		}
	}
	return o, nil
}

func endpointHost(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("classified pod endpoint must be an absolute HTTP(S) URL")
	}
	return strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), nil
}

func (o *Options) pinEndpoint(ctx context.Context, endpoint string) error {
	host, err := endpointHost(endpoint)
	if err != nil {
		return err
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return nil
	}
	addrs, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("resolve classified pod endpoint %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("classified pod endpoint %q has no addresses", host)
	}
	slices.SortFunc(addrs, netip.Addr.Compare)
	for _, addr := range addrs {
		ip := addr.Unmap().String()
		i := slices.IndexFunc(o.hostAliases, func(a corev1.HostAlias) bool { return a.IP == ip })
		if i == -1 {
			o.hostAliases = append(o.hostAliases, corev1.HostAlias{IP: ip, Hostnames: []string{host}})
		} else if !slices.Contains(o.hostAliases[i].Hostnames, host) {
			o.hostAliases[i].Hostnames = append(o.hostAliases[i].Hostnames, host)
		}
	}
	return nil
}

func (o Options) hasPinnedPlatform() bool {
	host, err := endpointHost(o.PlatformURL)
	if err != nil {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return slices.ContainsFunc(o.hostAliases, func(a corev1.HostAlias) bool { return slices.Contains(a.Hostnames, host) })
}

func (o Options) restrictDNS(pod *corev1.PodSpec) {
	pod.DNSPolicy = corev1.DNSNone
	pod.DNSConfig = &corev1.PodDNSConfig{Nameservers: []string{"127.0.0.1"}}
	pod.HostAliases = o.hostAliases
}
