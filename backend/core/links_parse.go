package core

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"NeoBox/backend/i18n"
)

var base64Encodings = []*base64.Encoding{
	base64.StdEncoding,
	base64.URLEncoding,
	base64.RawStdEncoding,
	base64.RawURLEncoding,
}

// decodeBase64Any decodes a base64 payload written in any of the four common
// spellings: the standard or the URL-safe alphabet, padded or not.
func decodeBase64Any(payload string) ([]byte, error) {
	clean := strings.TrimSpace(payload)
	for _, enc := range base64Encodings {
		if decoded, err := enc.DecodeString(clean); err == nil {
			return decoded, nil
		}
	}
	if rem := len(clean) % 4; rem != 0 {
		padded := clean + strings.Repeat("=", 4-rem)
		if decoded, err := base64.StdEncoding.DecodeString(padded); err == nil {
			return decoded, nil
		}
		if decoded, err := base64.URLEncoding.DecodeString(padded); err == nil {
			return decoded, nil
		}
	}
	return nil, errors.New("illegal base64 data")
}

// UnescapeOrKeep percent-decodes a URL component, leaving it untouched when it
// is not valid escaping.
func UnescapeOrKeep(component string) string {
	if unescaped, err := url.PathUnescape(component); err == nil {
		return unescaped
	}
	return component
}

// copyFirstWireGuardPeer replaces the "peers" list of a WireGuard outbound with
// a copy and returns the first peer, ready to be modified.
func copyFirstWireGuardPeer(outbound map[string]interface{}) map[string]interface{} {
	if outboundType, _ := outbound["type"].(string); outboundType != "wireguard" {
		return nil
	}
	peers, _ := outbound["peers"].([]interface{})
	if len(peers) == 0 {
		return nil
	}

	copied := make([]interface{}, 0, len(peers))
	var first map[string]interface{}
	for _, item := range peers {
		peer, ok := item.(map[string]interface{})
		if !ok {
			copied = append(copied, item)
			continue
		}
		clone := make(map[string]interface{}, len(peer))
		for k, v := range peer {
			clone[k] = v
		}
		if first == nil {
			first = clone
		}
		copied = append(copied, clone)
	}
	outbound["peers"] = copied
	return first
}

// withPrefixLength gives a WireGuard interface address the prefix length
// sing-box requires.
func withPrefixLength(address string) string {
	if strings.Contains(address, "/") {
		return address
	}
	if strings.Contains(address, ":") {
		return address + "/128"
	}
	return address + "/32"
}

// parseReserved reads the three reserved bytes WARP-style WireGuard peers
// prepend to each packet.
func parseReserved(value string) []int {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}

	if parts := strings.Split(value, ","); len(parts) == 3 {
		reserved := make([]int, 0, 3)
		for _, part := range parts {
			b, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || b < 0 || b > 255 {
				return nil
			}
			reserved = append(reserved, b)
		}
		return reserved
	}

	if decoded, err := decodeBase64Any(value); err == nil && len(decoded) == 3 {
		return []int{int(decoded[0]), int(decoded[1]), int(decoded[2])}
	}
	return nil
}

func isFragmentRequested(params url.Values) bool {
	for _, key := range []string{"fragment", "record_fragment", "anti-dpi", "antidpi"} {
		v := strings.ToLower(params.Get(key))
		if v == "1" || v == "true" || v == "yes" {
			return true
		}
	}
	return false
}

func isFragmentRequestedVMess(data map[string]interface{}) bool {
	for _, key := range []string{"fragment", "record_fragment", "anti-dpi", "antidpi"} {
		if v, ok := data[key]; ok {
			switch val := v.(type) {
			case bool:
				if val {
					return true
				}
			case string:
				vStr := strings.ToLower(val)
				if vStr == "1" || vStr == "true" || vStr == "yes" {
					return true
				}
			case int:
				if val == 1 {
					return true
				}
			case float64:
				if val == 1 {
					return true
				}
			}
		}
	}
	return false
}

type tlsBuildOpts struct {
	serverName    string
	fallbackHost  string
	fingerprint   string
	defaultFP     string
	alpn          []string
	insecure      bool
	reality       bool
	publicKey     string
	shortID       string
	mlkem768      bool
	recordFrag    bool
}

func buildTLSConfig(opts tlsBuildOpts) map[string]interface{} {
	sni := opts.serverName
	if sni == "" {
		sni = opts.fallbackHost
	}
	tlsMap := map[string]interface{}{
		"enabled":     true,
		"server_name": sni,
	}

	fp := opts.fingerprint
	if fp == "" {
		fp = opts.defaultFP
	}
	if fp != "" {
		tlsMap["utls"] = map[string]interface{}{
			"enabled":     true,
			"fingerprint": fp,
		}
	}
	if len(opts.alpn) > 0 {
		tlsMap["alpn"] = opts.alpn
	}
	if opts.insecure {
		tlsMap["insecure"] = true
	}
	if opts.reality {
		tlsMap["reality"] = map[string]interface{}{
			"enabled":    true,
			"public_key": opts.publicKey,
			"short_id":   opts.shortID,
		}
	}
	if opts.mlkem768 && !opts.reality {
		tlsMap["curve_preferences"] = []string{"X25519MLKEM768", "X25519", "P256"}
	}
	if opts.recordFrag {
		tlsMap["record_fragment"] = true
	}
	return tlsMap
}

func buildTransportConfig(network, path, host, serviceName, method, defaultHost string) (map[string]interface{}, error) {
	switch network {
	case "ws":
		if path == "" {
			path = "/"
		}
		if host == "" {
			host = defaultHost
		}
		return map[string]interface{}{
			"type": "ws",
			"path": path,
			"headers": map[string]string{
				"Host": host,
			},
		}, nil
	case "grpc":
		svc := strings.Trim(UnescapeOrKeep(serviceName), "/")
		return map[string]interface{}{
			"type":         "grpc",
			"service_name": svc,
		}, nil
	case "httpupgrade":
		if path == "" {
			path = "/"
		}
		if host == "" {
			host = defaultHost
		}
		return map[string]interface{}{
			"type": "httpupgrade",
			"host": host,
			"path": path,
		}, nil
	case "xhttp", "splithttp":
		return nil, errors.New(i18n.T(i18n.ErrTransportUnsupported, network))
	case "http", "h2":
		if path == "" {
			path = "/"
		}
		if host == "" {
			host = defaultHost
		}
		if method == "" {
			method = "GET"
		}
		return map[string]interface{}{
			"type":   "http",
			"host":   []string{host},
			"path":   path,
			"method": method,
		}, nil
	default:
		return nil, nil
	}
}

var validVMessSecurity = map[string]bool{
	"auto":              true,
	"none":              true,
	"zero":              true,
	"aes-128-cfb":       true,
	"aes-128-gcm":       true,
	"chacha20-poly1305": true,
}

func stripWhitespace(s string) string {
	if !strings.ContainsAny(s, " \t\r\n") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\r', '\n':
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func parseALPNParam(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseInsecureParam(params url.Values) bool {
	for _, key := range []string{"insecure", "allowInsecure", "allowinsecure"} {
		v := strings.ToLower(strings.TrimSpace(params.Get(key)))
		if v == "1" || v == "true" {
			return true
		}
	}
	return false
}

// parseServerPorts normalizes a comma-separated mport query value into the
// []string of "start:end" ranges required by sing-quic/hysteria.ParsePorts.
// Invalid tokens are discarded rather than forwarded raw.
func parseServerPorts(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	for _, token := range strings.Split(raw, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		sep := ""
		if strings.Contains(token, ":") {
			sep = ":"
		} else if strings.Contains(token, "-") {
			sep = "-"
		}
		if sep == "" {
			p, err := strconv.Atoi(token)
			if err != nil || p < 1 || p > 65535 {
				continue
			}
			out = append(out, fmt.Sprintf("%d:%d", p, p))
			continue
		}
		parts := strings.Split(token, sep)
		if len(parts) != 2 {
			continue
		}
		start, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		end, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil || start < 1 || end < start || end > 65535 {
			continue
		}
		out = append(out, fmt.Sprintf("%d:%d", start, end))
	}
	return out
}

// fullUserinfoPassword reconstructs the full userinfo secret when a password
// itself contains ':'. Go's url.Userinfo splits on the first ':', so taking
// Username() alone truncates passwords like "user:pass", and taking Password()
// alone drops the prefix before ':'.
func fullUserinfoPassword(u *url.Userinfo) string {
	if u == nil {
		return ""
	}
	user := u.Username()
	if pass, hasColon := u.Password(); hasColon {
		if user == "" && pass == "" {
			return ""
		}
		return user + ":" + pass
	}
	return user
}

func decodeVMessJSON(body string) (map[string]interface{}, error) {
	b64Str := stripWhitespace(body)
	b64Str = strings.TrimRight(b64Str, "/")
	b64Str = UnescapeOrKeep(b64Str)
	decodedBytes, err := decodeBase64Any(b64Str)
	if err != nil {
		return nil, fmt.Errorf("failed to decode vmess base64: %w", err)
	}
	var vmessData map[string]interface{}
	if err := json.Unmarshal(decodedBytes, &vmessData); err != nil {
		return nil, fmt.Errorf("failed to parse vmess json: %w", err)
	}
	return vmessData, nil
}

func parseLegacyShadowsocksHost(body string) string {
	hostPort := body
	if idx := strings.IndexAny(hostPort, "?/"); idx >= 0 {
		hostPort = hostPort[:idx]
	}
	if strings.Contains(hostPort, "@") {
		return ""
	}
	decoded, err := decodeBase64Any(UnescapeOrKeep(hostPort))
	if err != nil {
		return ""
	}
	parts := strings.SplitN(string(decoded), "@", 2)
	if len(parts) != 2 {
		return ""
	}
	serverPart := strings.TrimSpace(parts[1])
	if host, _, err := net.SplitHostPort(serverPart); err == nil {
		return strings.Trim(strings.TrimSpace(host), "[]")
	}
	return ""
}

// ParseServerName returns a human-readable display name for a proxy link.
func ParseServerName(link string) string {
	sanitized := strings.TrimSpace(link)
	if sanitized == "" {
		return "Unknown Server"
	}
	if sanitized == AutoServerLink {
		return "⚡ Auto"
	}

	rawTag := ""
	if idx := strings.IndexByte(sanitized, '#'); idx >= 0 {
		rawTag = sanitized[idx+1:]
		sanitized = sanitized[:idx]
	}
	if rawTag != "" {
		if name := UnescapeOrKeep(rawTag); name != "" {
			return name
		}
	}

	if sep := strings.Index(sanitized, "://"); sep > 0 {
		scheme := strings.ToLower(sanitized[:sep])
		body := sanitized[sep+len("://"):]
		switch scheme {
		case "vmess":
			vmessData, err := decodeVMessJSON(body)
			if err != nil {
				return "Unknown Server"
			}
			if ps, _ := vmessData["ps"].(string); strings.TrimSpace(ps) != "" {
				return strings.TrimSpace(ps)
			}
			if add, _ := vmessData["add"].(string); strings.TrimSpace(add) != "" {
				return strings.TrimSpace(add)
			}
			return "Unknown Server"
		case "ss":
			if host := parseLegacyShadowsocksHost(body); host != "" {
				return host
			}
		}
	}

	norm := strings.ReplaceAll(sanitized, " ", "%20")
	norm = strings.ReplaceAll(norm, "\t", "%09")
	u, err := url.Parse(norm)
	if err != nil {
		return "Unknown Server"
	}
	if host := u.Hostname(); host != "" {
		return host
	}
	return "Unknown Server"
}

func splitRawTag(s string) (body, rawTag string) {
	if idx := strings.IndexByte(s, '#'); idx >= 0 {
		return s[:idx], s[idx+1:]
	}
	return s, ""
}

func normalizeProxyURL(rawBody, rawTag string) (*url.URL, error) {
	sanitized := strings.ReplaceAll(rawBody, " ", "%20")
	sanitized = strings.ReplaceAll(sanitized, "\t", "%09")
	normLen := len(sanitized)
	if rawTag != "" {
		normLen += 1 + len(rawTag)
	}
	if normLen > maxLinkLength {
		return nil, errors.New(i18n.T(i18n.ErrLinkTooLong, maxLinkLength))
	}
	u, err := url.Parse(sanitized)
	if err != nil {
		return nil, fmt.Errorf("failed to parse URL: %w", err)
	}
	return u, nil
}

func parseRequiredEndpoint(u *url.URL, label string, defaultPort int) (string, int, error) {
	host := u.Hostname()
	if host == "" {
		return "", 0, fmt.Errorf("invalid %s link: missing server address", label)
	}
	portInt, err := parsePortOrDefault(u.Port(), defaultPort)
	if err != nil {
		return "", 0, fmt.Errorf("invalid %s link: %w", label, err)
	}
	return host, portInt, nil
}

// ParseProxyLink parses protocol-specific proxy URLs into a generic outbound map.
// Links longer than maxLinkLength are rejected before any parsing, so a
// malformed or hostile entry cannot turn into unbounded work.
func ParseProxyLink(link string) (map[string]interface{}, error) {
	sanitized := strings.TrimSpace(link)

	if len(sanitized) > maxLinkLength {
		return nil, errors.New(i18n.T(i18n.ErrLinkTooLong, maxLinkLength))
	}

	sanitized, rawTag := splitRawTag(sanitized)
	tag := "proxy"
	if rawTag != "" {
		tag = UnescapeOrKeep(rawTag)
	}

	// Handle vmess:// before whitespace percent-encoding and url.Parse so
	// base64 payloads with spaces, tabs, trailing slashes, or %3D padding decode cleanly.
	if sep := strings.Index(sanitized, "://"); sep > 0 && strings.EqualFold(sanitized[:sep], "vmess") {
		return parseVMess(sanitized[sep+len("://"):], tag)
	}

	u, err := normalizeProxyURL(sanitized, rawTag)
	if err != nil {
		return nil, err
	}

	protocol := strings.ToLower(u.Scheme)
	switch protocol {
	case "vless", "trojan":
		return parseVlessOrTrojan(u, protocol, tag)
	case "ss":
		return parseShadowsocks(u, tag)
	case "tuic":
		return parseTUIC(u, tag)
	case "hysteria2", "hy2":
		return parseHysteria2(u, tag)
	case "hysteria":
		return parseHysteria(u, tag)
	case "anytls":
		return parseAnyTLS(u, tag)
	case "socks", "socks5":
		return parseSocks(u, tag)
	case "wireguard", "wg":
		return parseWireGuard(u, tag)
	case "http":
		return parseHTTPProxy(u, tag)
	}

	return nil, fmt.Errorf("unsupported proxy protocol: %s", protocol)
}
