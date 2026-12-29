package core

import (
	"context"
	"fmt"
	randv2 "math/rand/v2"
	"net"
	"net/netip"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

var realisticUserAgents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36 Edg/125.0.0.0",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:127.0) Gecko/20100101 Firefox/127.0",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36",
	"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36 OPR/112.0.0.0",
}

const subscriptionClientUA = "v2rayN/6.45"

func getRandomUserAgent() string {
	return realisticUserAgents[randv2.IntN(len(realisticUserAgents))]
}

// GetRandomUserAgent returns a random browser User-Agent string from the pool.
func GetRandomUserAgent() string {
	return getRandomUserAgent()
}

var dohProviders = map[string]struct{ hostname, path, owner string }{
	"1.1.1.1":         {"cloudflare-dns.com", "/dns-query", "cloudflare"},
	"1.0.0.1":         {"cloudflare-dns.com", "/dns-query", "cloudflare"},
	"8.8.8.8":         {"dns.google", "/dns-query", "google"},
	"8.8.4.4":         {"dns.google", "/dns-query", "google"},
	"9.9.9.9":         {"dns.quad9.net", "/dns-query", "quad9"},
	"149.112.112.112": {"dns.quad9.net", "/dns-query", "quad9"},
	"94.140.14.14":    {"dns.adguard-dns.com", "/dns-query", "adguard"},
}

// DNSResolverOwners returns a map of resolver address to network owner substring.
func DNSResolverOwners() map[string]string {
	owners := make(map[string]string, len(dohProviders))
	for address, provider := range dohProviders {
		owners[address] = provider.owner
	}
	return owners
}

const defaultDoHAddress = "1.1.1.1"

func isDoHHostname(value string) bool {
	if value == "" || strings.ContainsAny(value, " \t/\\?#@:[]") {
		return false
	}
	if !strings.Contains(value, ".") || strings.Contains(value, "..") || strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") {
		return false
	}
	if _, err := netip.ParseAddr(value); err == nil {
		return false
	}
	return true
}

// ValidateDNSSetting validates a custom DNS field and returns an empty string when valid.
func ValidateDNSSetting(setting string) string {
	if _, err := remoteDNSServer(setting, "proxy"); err != nil {
		return err.Error()
	}
	return ""
}

func remoteDNSServer(setting, outboundTag string) (map[string]interface{}, error) {
	address := strings.TrimSpace(setting)
	if address == "" {
		address = defaultDoHAddress
	}

	server := map[string]interface{}{
		"type":   "https",
		"tag":    "dns-remote",
		"path":   "/dns-query",
		"detour": outboundTag,
	}

	if provider, ok := dohProviders[address]; ok {
		server["server"] = address
		server["path"] = provider.path
		server["tls"] = map[string]interface{}{
			"enabled":     true,
			"server_name": provider.hostname,
		}
		return server, nil
	}

	if !strings.Contains(address, "://") && isDoHHostname(address) {
		address = "https://" + address + "/dns-query"
	}

	if !strings.Contains(address, "://") {
		if addr, err := netip.ParseAddr(address); err == nil {
			if !isRoutableDestination(addr) {
				return nil, fmt.Errorf(
					"DNS server %q cannot be reached: it is a local or loopback address, and DNS "+
						"queries travel inside the tunnel, where that address belongs to the "+
						"server's network rather than yours", address)
			}
			if addr.Is6() {
				address = "https://[" + addr.String() + "]/dns-query"
			} else {
				address = "https://" + addr.String() + "/dns-query"
			}
		}
	}

	if !strings.HasPrefix(address, "https://") {
		return nil, fmt.Errorf(
			"DNS server %q is not usable: give a hostname (dns.example.com), a DoH URL "+
				"(https://dns.example.com/dns-query), or one of %s. Plain DNS is not "+
				"accepted: it travels inside the tunnel, where the server operator would read it",
			address, strings.Join(sortedProviderAddresses(), ", "))
	}

	parsed, err := url.Parse(address)
	if err != nil || parsed.Hostname() == "" {
		return nil, fmt.Errorf("DNS server %q is not a valid URL", address)
	}

	host := parsed.Hostname()
	path := parsed.EscapedPath()
	if path == "" || path == "/" {
		path = "/dns-query"
	}
	server["server"] = host
	server["path"] = path
	if port := parsed.Port(); port != "" {
		portNum, err := strconv.Atoi(port)
		if err != nil || portNum < 1 || portNum > 65535 {
			return nil, fmt.Errorf("DNS server %q has an invalid port", address)
		}
		server["server_port"] = portNum
	}

	tlsOpts := map[string]interface{}{"enabled": true}
	if provider, ok := dohProviders[host]; ok {
		tlsOpts["server_name"] = provider.hostname
	} else if net.ParseIP(host) == nil {
		tlsOpts["server_name"] = host
	}
	server["tls"] = tlsOpts

	if net.ParseIP(host) == nil {
		server["domain_resolver"] = "dns-direct"
	}
	return server, nil
}

func sortedProviderAddresses() []string {
	addresses := make([]string, 0, len(dohProviders))
	for address := range dohProviders {
		addresses = append(addresses, address)
	}
	sort.Strings(addresses)
	return addresses
}

func resolveRemoteDNSHost(ctx context.Context, remote map[string]interface{}) {
	if remote["domain_resolver"] == nil {
		return
	}
	host, _ := remote["server"].(string)
	ips, err := ResolveHost(ctx, host)
	if err != nil || len(ips) == 0 {
		return
	}
	for _, ip := range ips {
		if ip4 := ip.To4(); ip4 != nil {
			remote["server"] = ip4.String()
			delete(remote, "domain_resolver")
			return
		}
	}
	if len(ips) > 0 {
		remote["server"] = ips[0].String()
		delete(remote, "domain_resolver")
	}
}

// Settings represents the NeoBox application settings.
type Settings struct {
	TunMode              bool         `json:"tunMode"`
	FakeDns              bool         `json:"fakeDns"`
	Dns                  string       `json:"dns"`
	ProcessMode          string       `json:"processMode"` // "blacklist" or "whitelist"
	ProcessList          []string     `json:"processList"`
	ProcessListBlacklist []string     `json:"processListBlacklist"`
	ProcessListWhitelist []string     `json:"processListWhitelist"`
	BypassRu             bool         `json:"bypassRu"`
	BlockQuic            bool         `json:"blockQuic"`
	KillSwitch           bool         `json:"killSwitch"`
	DnsLeakProtection    *bool        `json:"dnsLeak"`
	Ipv6LeakProtection   *bool        `json:"ipv6Leak"`
	CustomRules          []CustomRule `json:"customRules"`
	VerboseLogging       bool         `json:"verboseLogging"`
	TlsFragment          *bool        `json:"tlsFragment"`
	AllowLan             bool         `json:"allowLan"`
	BlockTorrent         bool         `json:"blockTorrent"`
	AllowInsecureHttp    bool         `json:"allowInsecureHttp"`
}

// CustomRule represents a single user-defined routing rule.
type CustomRule struct {
	Action string `json:"action"` // "direct", "block", "proxy"
	Type   string `json:"type"`   // "domain", "domain_suffix", "domain_keyword", "ip_cidr"
	Value  string `json:"value"`
}

func boolDefault(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}
