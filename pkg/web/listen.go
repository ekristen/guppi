package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os/exec"
	"strings"
	"time"
)

// DefaultPort is the port guppi web serves on when the listen address names none.
const DefaultPort = "7777"

// Listen is where guppi web serves and the Host names it answers to besides
// loopback ones.
type Listen struct {
	Addr  string
	Hosts []string
}

// The tailnet's addresses: Tailscale's CGNAT range and its IPv6 ULA.
var tailnet = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48")}

// IsTailnet is whether host is a tailnet address.
func IsTailnet(host string) bool { return isTailnet(host) }

func isTailnet(host string) bool {
	a, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	for _, p := range tailnet {
		if p.Contains(a.Unmap()) {
			return true
		}
	}
	return false
}

// TailscaleSelf is this machine on the tailnet: its MagicDNS name and addresses.
// A variable so tests can stand in for the tailscale CLI.
var TailscaleSelf = func(ctx context.Context) (dnsName string, ips []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tailscale", "status", "--json").Output()
	if err != nil {
		return "", nil, fmt.Errorf("tailscale status: %w", err)
	}
	var st struct {
		Self struct {
			DNSName      string
			TailscaleIPs []string
		}
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return "", nil, fmt.Errorf("tailscale status: %w", err)
	}
	return strings.TrimSuffix(st.Self.DNSName, "."), st.Self.TailscaleIPs, nil
}

// ErrNotLocal is returned for a listen address neither on loopback nor the tailnet.
var ErrNotLocal = errors.New("guppi web listens on loopback or the tailnet only")

// ResolveListen turns --listen into an address and the Host names to answer to.
// spec is a loopback or tailnet host:port (a bare host takes DefaultPort), or
// "tailscale[:port]" for this machine's tailnet IPv4 address. A tailnet listen
// answers to its address and this machine's MagicDNS name, full and short. extra
// adds names, such as the one a port forward presents.
func ResolveListen(ctx context.Context, spec string, extra []string) (Listen, error) {
	host, port, err := net.SplitHostPort(spec)
	if err != nil {
		host, port = spec, DefaultPort
	}
	l := Listen{Hosts: append([]string(nil), extra...)}
	switch {
	case strings.EqualFold(host, "tailscale"):
		name, ips, err := TailscaleSelf(ctx)
		if err != nil {
			return Listen{}, err
		}
		host = ""
		for _, ip := range ips {
			if a, err := netip.ParseAddr(ip); err == nil && a.Is4() {
				host = ip
				break
			}
		}
		if host == "" && len(ips) > 0 {
			host = ips[0]
		}
		if host == "" {
			return Listen{}, errors.New("tailscale status: this machine has no tailnet address")
		}
		l.Hosts = append(l.Hosts, tailnetNames(name)...)
	case isLoopback(host):
	case isTailnet(host):
		if name, _, err := TailscaleSelf(ctx); err == nil {
			l.Hosts = append(l.Hosts, tailnetNames(name)...)
		}
	default:
		return Listen{}, fmt.Errorf("%w: %q (use 127.0.0.1, localhost, a 100.x tailnet address or \"tailscale\")",
			ErrNotLocal, spec)
	}
	if isTailnet(host) {
		l.Hosts = append(l.Hosts, strings.Trim(host, "[]"))
	}
	l.Addr = net.JoinHostPort(strings.Trim(host, "[]"), port)
	return l, nil
}

// ResolveListens resolves each of specs (ResolveListen): the addresses, and every
// Host name any of them answers to.
func ResolveListens(ctx context.Context, specs, extra []string) (addrs, hosts []string, err error) {
	hosts = append(hosts, extra...)
	for _, spec := range specs {
		l, err := ResolveListen(ctx, spec, nil)
		if err != nil {
			return nil, nil, err
		}
		addrs = append(addrs, l.Addr)
		for _, h := range l.Hosts {
			if !hostAllowed(h, hosts) {
				hosts = append(hosts, h)
			}
		}
	}
	return addrs, hosts, nil
}

// tailnetNames is a MagicDNS name and its short form: myhost.tail1234.ts.net, myhost.
func tailnetNames(name string) []string {
	if name == "" {
		return nil
	}
	short, _, _ := strings.Cut(name, ".")
	return []string{name, short}
}

// allowedHost refuses a request whose Host is neither a loopback name nor one of
// hosts, so a page on another site cannot reach this server by pointing its own
// name at the address (DNS rebinding).
func allowedHost(h http.Handler, hosts []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r.Host, hosts) {
			http.Error(w, fmt.Sprintf("guppi web does not answer to the name %q: start it with --allow-host %s",
				hostOnly(r.Host), hostOnly(r.Host)), http.StatusMisdirectedRequest)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func hostOnly(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		hostport = h
	}
	return strings.Trim(hostport, "[]")
}

func hostAllowed(hostport string, hosts []string) bool {
	if isLoopback(hostport) {
		return true
	}
	h := hostOnly(hostport)
	for _, a := range hosts {
		if strings.EqualFold(h, hostOnly(a)) {
			return true
		}
	}
	return false
}
