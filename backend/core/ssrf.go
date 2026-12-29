package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"syscall"
)

var restrictedCIDRs = []string{
	"0.0.0.0/8",          // Current network (RFC 1122)
	"10.0.0.0/8",         // Private network (RFC 1918)
	"100.64.0.0/10",      // Shared Address Space / CGNAT (RFC 6598)
	"127.0.0.0/8",        // Loopback (RFC 1122)
	"169.254.0.0/16",     // Link-local / Cloud Metadata (RFC 3927)
	"172.16.0.0/12",      // Private network (RFC 1918)
	"192.0.0.0/24",       // IETF Protocol Assignments (RFC 6890)
	"192.0.2.0/24",       // Documentation / TEST-NET-1 (RFC 5737)
	"192.168.0.0/16",     // Private network (RFC 1918)
	FakeIPPrefix,         // Network Interconnect Benchmark Testing / FakeIP (RFC 2544)
	"198.51.100.0/24",    // Documentation / TEST-NET-2 (RFC 5737)
	"203.0.113.0/24",     // Documentation / TEST-NET-3 (RFC 5737)
	"224.0.0.0/4",        // Multicast (RFC 5771)
	"240.0.0.0/4",        // Reserved for future use (RFC 1112)
	"255.255.255.255/32", // Limited Broadcast (RFC 919)
	"::/96",              // IPv4-compatible IPv6 (deprecated RFC 4291)
	"::/128",             // Unspecified IPv6
	"::1/128",            // Loopback IPv6 (RFC 4291)
	"fc00::/7",           // Unique Local Addresses / ULA (RFC 4193)
	"fe80::/10",          // Link-Local Unicast (RFC 4291)
	"ff00::/8",           // Multicast (RFC 4291)
	"64:ff9b::/96",       // IPv4/IPv6 translation (RFC 6052)
	"100::/64",           // Discard prefix (RFC 6666)
	"2001::/32",          // Teredo tunneling prefix (RFC 4380)
	"2001:db8::/32",      // Documentation (RFC 3849)
	"2002::/16",          // 6to4 prefix (RFC 3056)
	"fec0::/10",          // Site-Local Unicast (deprecated RFC 3879)
	"192.175.48.0/24",    // AS112 direct delegation (RFC 7535)
}

var restrictedPrefixes []netip.Prefix

func init() {
	for _, cidr := range restrictedCIDRs {
		if prefix, err := netip.ParsePrefix(cidr); err == nil {
			restrictedPrefixes = append(restrictedPrefixes, prefix)
		}
	}
}

// IsPublicAddr reports whether the given netip.Addr is a publicly routable address.
func IsPublicAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()

	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}

	for _, prefix := range restrictedPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// IsPublicIP preserves backward compatibility for net.IP callers.
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok || !addr.IsValid() {
		return false
	}
	return IsPublicAddr(addr)
}

func isRestrictedHost(rawHost string) bool {
	host := strings.TrimSpace(strings.ToLower(rawHost))
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	if host == "" {
		return true
	}
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".onion") {
		return true
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return !IsPublicAddr(addr)
	}
	return false
}

type allowInsecureHTTPContextKey struct{}

// WithAllowInsecureHTTP attaches a permission flag to the context to allow plain HTTP subscriptions.
func WithAllowInsecureHTTP(ctx context.Context) context.Context {
	return context.WithValue(ctx, allowInsecureHTTPContextKey{}, true)
}

func isAllowInsecureHTTP(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(allowInsecureHTTPContextKey{}).(bool)
	return v
}

// resolveAndVerifyPublicIPs ensures host is neither a restricted/private IP nor
// a domain resolving to any private/restricted IP. Resolution failures are
// returned explicitly rather than silently bypassed.
func resolveAndVerifyPublicIPs(ctx context.Context, rawHost string) error {
	host := strings.Trim(strings.TrimSpace(rawHost), "[]")
	if isRestrictedHost(host) {
		return fmt.Errorf("subscription host %q is private or restricted: SSRF protection", host)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if !IsPublicAddr(addr) {
			return fmt.Errorf("subscription IP %s is private or restricted: SSRF protection", addr.String())
		}
		return nil
	}
	ips, err := ResolveHost(ctx, host)
	if err != nil {
		return fmt.Errorf("failed to resolve subscription host %q: %w", host, err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("subscription host %q resolved to no IP addresses", host)
	}
	for _, ip := range ips {
		if !IsPublicIP(ip) {
			return fmt.Errorf("subscription host %q resolved to private or restricted IP %s: SSRF protection", host, ip.String())
		}
	}
	return nil
}

func refuseInsecureRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if !strings.EqualFold(req.URL.Scheme, "https") && !(strings.EqualFold(req.URL.Scheme, "http") && isAllowInsecureHTTP(req.Context())) {
		return fmt.Errorf("refusing redirect to %s: subscriptions must stay on HTTPS", req.URL.Scheme)
	}
	return resolveAndVerifyPublicIPs(req.Context(), req.URL.Hostname())
}

func safeDialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	addr, err := netip.ParseAddr(strings.Trim(strings.TrimSpace(host), "[]"))
	if err != nil {
		return fmt.Errorf("ssrf guard: unable to parse resolved IP %q: %w", host, err)
	}
	if !IsPublicAddr(addr) {
		return fmt.Errorf("ssrf guard: connection to private or restricted IP %s blocked", addr.String())
	}
	return nil
}

// ssrfGuardedTransport validates destination hosts before forwarding through the
// local proxy transport, preventing proxy-mediated SSRF / DNS rebinding.
type ssrfGuardedTransport struct {
	base *http.Transport
}

func (t *ssrfGuardedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := resolveAndVerifyPublicIPs(req.Context(), req.URL.Hostname()); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(req)
}

func (t *ssrfGuardedTransport) CloseIdleConnections() {
	t.base.CloseIdleConnections()
}
