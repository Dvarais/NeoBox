package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParseProxyLink_HysteriaServerPorts(t *testing.T) {
	t.Run("hysteria2 range normalized to colon", func(t *testing.T) {
		ob, err := ParseProxyLink("hysteria2://pw@example.com:443?mport=20000-50000#hy2")
		if err != nil {
			t.Fatalf("ParseProxyLink failed: %v", err)
		}
		want := []string{"20000:50000"}
		if got, ok := ob["server_ports"].([]string); !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("server_ports = %#v, want %#v", ob["server_ports"], want)
		}
	})

	t.Run("hysteria2 mixed list with single port and colon range", func(t *testing.T) {
		ob, err := ParseProxyLink("hysteria2://pw@example.com:443?mport=443,20000-50000,60000:61000#hy2")
		if err != nil {
			t.Fatalf("ParseProxyLink failed: %v", err)
		}
		want := []string{"443:443", "20000:50000", "60000:61000"}
		if got, ok := ob["server_ports"].([]string); !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("server_ports = %#v, want %#v", ob["server_ports"], want)
		}
	})

	t.Run("hysteria v1 range normalized to colon", func(t *testing.T) {
		ob, err := ParseProxyLink("hysteria://example.com:443?auth=pw&mport=20000-30000#hy1")
		if err != nil {
			t.Fatalf("ParseProxyLink failed: %v", err)
		}
		want := []string{"20000:30000"}
		if got, ok := ob["server_ports"].([]string); !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("server_ports = %#v, want %#v", ob["server_ports"], want)
		}
	})

	t.Run("invalid mport values are rejected", func(t *testing.T) {
		for _, mport := range []string{"abc", "50000-20000", "0-100", "70000", "1:2:3"} {
			ob, err := ParseProxyLink("hysteria2://pw@example.com:443?mport=" + mport)
			if err == nil {
				if raw, exists := ob["server_ports"]; exists {
					t.Errorf("mport=%q: expected server_ports to be rejected/omitted, got %#v", mport, raw)
				}
			}
		}
	})

	t.Run("partial invalid mport drops invalid entry", func(t *testing.T) {
		ob, err := ParseProxyLink("hysteria2://pw@example.com:443?mport=20000-30000,bad,50000-20000")
		if err != nil {
			t.Fatalf("ParseProxyLink failed: %v", err)
		}
		want := []string{"20000:30000"}
		if got, ok := ob["server_ports"].([]string); !ok || !reflect.DeepEqual(got, want) {
			t.Fatalf("server_ports = %#v, want %#v", ob["server_ports"], want)
		}
	})
}

func TestParseProxyLink_VLESSTrojanTLSOptions(t *testing.T) {
	cases := []struct {
		name         string
		link         string
		wantInsecure bool
		wantALPN     []string
	}{
		{
			name:         "vless insecure and alpn",
			link:         "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls&insecure=1&alpn=h2,http/1.1#v",
			wantInsecure: true,
			wantALPN:     []string{"h2", "http/1.1"},
		},
		{
			name:         "vless allowInsecure=true",
			link:         "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls&allowInsecure=true#v",
			wantInsecure: true,
		},
		{
			name:         "trojan allowInsecure and alpn",
			link:         "trojan://pw@example.com:443?security=tls&allowInsecure=1&alpn=http/1.1#t",
			wantInsecure: true,
			wantALPN:     []string{"http/1.1"},
		},
		{
			name:     "vless grpc default alpn h2",
			link:     "vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls&type=grpc&serviceName=svc#v",
			wantALPN: []string{"h2"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ob, err := ParseProxyLink(tc.link)
			if err != nil {
				t.Fatalf("ParseProxyLink failed: %v", err)
			}
			tlsMap, ok := ob["tls"].(map[string]interface{})
			if !ok {
				t.Fatalf("missing tls map in %#v", ob)
			}
			gotInsecure, _ := tlsMap["insecure"].(bool)
			if gotInsecure != tc.wantInsecure {
				t.Errorf("insecure = %v, want %v", gotInsecure, tc.wantInsecure)
			}
			gotALPN, _ := tlsMap["alpn"].([]string)
			if !reflect.DeepEqual(gotALPN, tc.wantALPN) {
				t.Errorf("alpn = %#v, want %#v", gotALPN, tc.wantALPN)
			}
		})
	}
}

func TestParseProxyLink_VMessFixes(t *testing.T) {
	t.Run("trailing slash, url-encoded padding, embedded whitespace", func(t *testing.T) {
		raw := `{"v":"2","ps":"vm-ws","add":"example.com","port":443,"id":"11111111-1111-1111-1111-111111111111","scy":"aes-128-gcm","net":"grpc","serviceName":"my.svc","path":"/fallback","tls":"tls","alpn":"h2,http/1.1","allowInsecure":1}`
		b64 := base64.StdEncoding.EncodeToString([]byte(raw))
		// URL-encode padding and inject space + tab + trailing slash.
		b64 = strings.ReplaceAll(b64, "=", "%3D")
		if len(b64) > 20 {
			b64 = b64[:10] + " \t" + b64[10:]
		}
		ob, err := ParseProxyLink("vmess://" + b64 + "/")
		if err != nil {
			t.Fatalf("ParseProxyLink failed: %v", err)
		}
		if ob["security"] != "aes-128-gcm" {
			t.Errorf("security = %#v, want aes-128-gcm", ob["security"])
		}
		tlsMap, _ := ob["tls"].(map[string]interface{})
		if tlsMap == nil {
			t.Fatal("missing tls map")
		}
		if tlsMap["insecure"] != true {
			t.Errorf("tls.insecure = %#v, want true", tlsMap["insecure"])
		}
		if alpn, _ := tlsMap["alpn"].([]string); !reflect.DeepEqual(alpn, []string{"h2", "http/1.1"}) {
			t.Errorf("tls.alpn = %#v, want [h2 http/1.1]", alpn)
		}
		tr, _ := ob["transport"].(map[string]interface{})
		if tr == nil || tr["service_name"] != "my.svc" {
			t.Errorf("transport.service_name = %#v, want my.svc", tr)
		}
	})

	t.Run("scy defaults to auto when missing or invalid, respects valid values", func(t *testing.T) {
		for _, tc := range []struct {
			scy  string
			want string
		}{
			{"", "auto"},
			{"none", "none"},
			{"zero", "zero"},
			{"aes-128-gcm", "aes-128-gcm"},
			{"chacha20-poly1305", "chacha20-poly1305"},
			{"aes-128-cfb", "aes-128-cfb"},
			{"bogus-cipher", "auto"},
		} {
			m := map[string]interface{}{
				"v":    "2",
				"ps":   "t",
				"add":  "example.com",
				"port": 443,
				"id":   "11111111-1111-1111-1111-111111111111",
			}
			if tc.scy != "" {
				m["scy"] = tc.scy
			}
			b, _ := json.Marshal(m)
			ob, err := ParseProxyLink("vmess://" + base64.RawURLEncoding.EncodeToString(b))
			if err != nil {
				t.Fatalf("scy=%q: ParseProxyLink failed: %v", tc.scy, err)
			}
			if ob["security"] != tc.want {
				t.Errorf("scy=%q: got security=%q, want %q", tc.scy, ob["security"], tc.want)
			}
		}
	})

	t.Run("grpc falls back to path when serviceName absent", func(t *testing.T) {
		raw := `{"v":"2","ps":"g","add":"example.com","port":443,"id":"11111111-1111-1111-1111-111111111111","net":"grpc","path":"/fallbackSvc","tls":"tls"}`
		ob, err := ParseProxyLink("vmess://" + base64.RawURLEncoding.EncodeToString([]byte(raw)))
		if err != nil {
			t.Fatalf("ParseProxyLink failed: %v", err)
		}
		tr, _ := ob["transport"].(map[string]interface{})
		if tr == nil || tr["service_name"] != "fallbackSvc" {
			t.Errorf("transport = %#v, want service_name=fallbackSvc", tr)
		}
	})
}

func TestParseProxyLink_ColonPasswords(t *testing.T) {
	cases := []struct {
		link string
		want string
	}{
		{"hysteria2://user:pass@example.com:443#h", "user:pass"},
		{"hy2://a:b:c@example.com:443#h", "a:b:c"},
		{"hysteria2://:pass@example.com:443#h", ":pass"},
		{"anytls://user:pass@example.com:443#a", "user:pass"},
		{"anytls://a:b:c@example.com:443#a", "a:b:c"},
		{"anytls://secret@example.com:443#a", "secret"},
	}
	for _, tc := range cases {
		t.Run(tc.link, func(t *testing.T) {
			ob, err := ParseProxyLink(tc.link)
			if err != nil {
				t.Fatalf("ParseProxyLink(%q) failed: %v", tc.link, err)
			}
			if ob["password"] != tc.want {
				t.Errorf("%s: password = %#v, want %#v", tc.link, ob["password"], tc.want)
			}
		})
	}
}

func TestParseProxyLink_ShadowsocksSIP002PercentEncoded(t *testing.T) {
	// "aes-256-gcm:???" -> "YWVzLTI1Ni1nY206Pz8/" (contains '/' and '=' after padding).
	creds := "aes-256-gcm:???>>>\xfb"
	b64 := base64.StdEncoding.EncodeToString([]byte(creds))
	if !strings.ContainsAny(b64, "+/=") {
		t.Fatalf("test setup error: base64 %q does not contain + / =", b64)
	}
	escaped := strings.NewReplacer("+", "%2B", "/", "%2F", "=", "%3D").Replace(b64)
	link := "ss://" + escaped + "@example.com:8388#ss-pct"
	ob, err := ParseProxyLink(link)
	if err != nil {
		t.Fatalf("ParseProxyLink(%q) failed: %v", link, err)
	}
	if ob["method"] != "aes-256-gcm" || ob["password"] != "???>>>\xfb" {
		t.Fatalf("got method=%#v password=%#v, want aes-256-gcm / %q", ob["method"], ob["password"], "???>>>\xfb")
	}
}

func TestVmessLinkPreservesTLSAndScy(t *testing.T) {
	n := node{
		protocol:    "vmess",
		name:        "vm-rt",
		server:      "example.com",
		port:        443,
		uuid:        "11111111-1111-1111-1111-111111111111",
		method:      "chacha20-poly1305",
		tls:         true,
		sni:         "sni.example.com",
		alpn:        []string{"h2", "http/1.1"},
		insecure:    true,
		network:     "grpc",
		serviceName: "my.grpc.svc",
	}
	link := n.link()
	ob, err := ParseProxyLink(link)
	if err != nil {
		t.Fatalf("ParseProxyLink(%q) failed: %v", link, err)
	}
	if ob["security"] != "chacha20-poly1305" {
		t.Errorf("security = %#v, want chacha20-poly1305", ob["security"])
	}
	tlsMap, _ := ob["tls"].(map[string]interface{})
	if tlsMap == nil || tlsMap["insecure"] != true {
		t.Errorf("tls.insecure lost: %#v", tlsMap)
	}
	if alpn, _ := tlsMap["alpn"].([]string); !reflect.DeepEqual(alpn, []string{"h2", "http/1.1"}) {
		t.Errorf("tls.alpn = %#v, want [h2 http/1.1]", alpn)
	}
	tr, _ := ob["transport"].(map[string]interface{})
	if tr == nil || tr["service_name"] != "my.grpc.svc" {
		t.Errorf("transport = %#v, want service_name=my.grpc.svc", tr)
	}
}

func TestClashReserved_Int64AndUint64(t *testing.T) {
	got := clashReserved([]interface{}{int64(1), uint64(2), int(3)})
	want := []int{1, 2, 3}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("clashReserved = %#v, want %#v", got, want)
	}
	if bad := clashReserved([]interface{}{int64(1), uint64(256), int(3)}); bad != nil {
		t.Fatalf("expected nil for out-of-range byte, got %#v", bad)
	}
}

func TestParseXrayExtJSON_ExtendedTransportsAndTLS(t *testing.T) {
	payload := `[
		{
			"remarks": "grpc-node",
			"outbounds": [{
				"protocol": "vless",
				"tag": "proxy",
				"settings": {"vnext": [{"address": "1.2.3.4", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111"}]}]},
				"streamSettings": {
					"network": "grpc",
					"security": "tls",
					"tlsSettings": {"serverName": "g.example.com", "alpn": ["h2", "http/1.1"], "allowInsecure": true},
					"grpcSettings": {"serviceName": "MySvc"}
				}
			}]
		},
		{
			"remarks": "hu-node",
			"outbounds": [{
				"protocol": "trojan",
				"tag": "proxy",
				"settings": {"servers": [{"address": "2.3.4.5", "port": 443, "password": "pw"}]},
				"streamSettings": {
					"network": "httpupgrade",
					"security": "tls",
					"tlsSettings": {"serverName": "hu.example.com"},
					"httpupgradeSettings": {"path": "/up", "host": "hu.example.com"}
				}
			}]
		},
		{
			"remarks": "h2-node",
			"outbounds": [{
				"protocol": "vless",
				"tag": "proxy",
				"settings": {"vnext": [{"address": "3.4.5.6", "port": 443, "users": [{"id": "22222222-2222-2222-2222-222222222222"}]}]},
				"streamSettings": {
					"network": "h2",
					"security": "tls",
					"tlsSettings": {"serverName": "h2.example.com"},
					"httpSettings": {"path": "/h2", "host": ["h2.example.com"]}
				}
			}]
		},
		{
			"remarks": "vmess-node",
			"outbounds": [{
				"protocol": "vmess",
				"tag": "proxy",
				"settings": {"vnext": [{"address": "4.5.6.7", "port": 443, "users": [{"id": "33333333-3333-3333-3333-333333333333", "security": "aes-128-gcm"}]}]},
				"streamSettings": {"network": "tcp", "security": "tls", "tlsSettings": {"serverName": "vm.example.com"}}
			}]
		},
		{
			"remarks": "ss-node",
			"outbounds": [{
				"protocol": "shadowsocks",
				"tag": "proxy",
				"settings": {"servers": [{"address": "5.6.7.8", "port": 8388, "method": "aes-256-gcm", "password": "sspw"}]}
			}]
		}
	]`
	links := parseXrayExtJSON([]byte(payload))
	if len(links) != 5 {
		t.Fatalf("got %d links, want 5: %v", len(links), links)
	}

	gOb, err := ParseProxyLink(links[0])
	if err != nil {
		t.Fatalf("grpc link parse failed: %v", err)
	}
	if tr, _ := gOb["transport"].(map[string]interface{}); tr == nil || tr["service_name"] != "MySvc" {
		t.Errorf("grpc transport = %#v, want service_name=MySvc", tr)
	}
	if tlsMap, _ := gOb["tls"].(map[string]interface{}); tlsMap == nil || tlsMap["insecure"] != true {
		t.Errorf("grpc tls.insecure = %#v, want true", tlsMap)
	} else if alpn, _ := tlsMap["alpn"].([]string); !reflect.DeepEqual(alpn, []string{"h2", "http/1.1"}) {
		t.Errorf("grpc tls.alpn = %#v, want [h2 http/1.1]", alpn)
	}

	huOb, err := ParseProxyLink(links[1])
	if err != nil {
		t.Fatalf("httpupgrade link parse failed: %v", err)
	}
	if tr, _ := huOb["transport"].(map[string]interface{}); tr == nil || tr["type"] != "httpupgrade" || tr["path"] != "/up" || tr["host"] != "hu.example.com" {
		t.Errorf("httpupgrade transport = %#v", tr)
	}

	h2Ob, err := ParseProxyLink(links[2])
	if err != nil {
		t.Fatalf("h2 link parse failed: %v", err)
	}
	if tr, _ := h2Ob["transport"].(map[string]interface{}); tr == nil || tr["type"] != "http" || tr["path"] != "/h2" {
		t.Errorf("h2 transport = %#v", tr)
	}

	vmOb, err := ParseProxyLink(links[3])
	if err != nil {
		t.Fatalf("vmess link parse failed: %v", err)
	}
	if vmOb["type"] != "vmess" || vmOb["security"] != "aes-128-gcm" {
		t.Errorf("vmess outbound = %#v", vmOb)
	}

	ssOb, err := ParseProxyLink(links[4])
	if err != nil {
		t.Fatalf("ss link parse failed: %v", err)
	}
	if ssOb["type"] != "shadowsocks" || ssOb["method"] != "aes-256-gcm" || ssOb["password"] != "sspw" {
		t.Errorf("ss outbound = %#v", ssOb)
	}
}

func TestMaxLinkLengthAfterNormalization(t *testing.T) {
	// Prefix + spaces such that raw length == maxLinkLength (4096), but after " " -> "%20" it exceeds maxLinkLength.
	prefix := "https://example.com/"
	urlWithSpaces := prefix + strings.Repeat("a ", (maxLinkLength-len(prefix))/2)
	if len(urlWithSpaces) > maxLinkLength {
		t.Fatalf("test setup error: raw len %d > %d", len(urlWithSpaces), maxLinkLength)
	}
	if _, err := FetchSubscriptionPayloadContext(context.Background(), urlWithSpaces); err == nil || !strings.Contains(err.Error(), "4096") {
		t.Fatalf("expected FetchSubscriptionPayloadContext to reject URL exceeding maxLinkLength (4096) after space normalization, got: %v", err)
	}

	proxyPrefix := "vless://11111111-1111-1111-1111-111111111111@example.com:443?sni="
	proxyWithSpaces := proxyPrefix + strings.Repeat("a ", (maxLinkLength-len(proxyPrefix))/2)
	if len(proxyWithSpaces) > maxLinkLength {
		t.Fatalf("test setup error: raw proxy len %d > %d", len(proxyWithSpaces), maxLinkLength)
	}
	if _, err := ParseProxyLink(proxyWithSpaces); err == nil || !strings.Contains(err.Error(), "4096") {
		t.Fatalf("expected ParseProxyLink to reject link exceeding maxLinkLength (4096) after space normalization, got: %v", err)
	}
}

func TestParseServerName(t *testing.T) {
	vmessWithPS := "vmess://" + base64.RawURLEncoding.EncodeToString([]byte(`{"v":"2","ps":"VMess PS","add":"1.2.3.4","port":443,"id":"11111111-1111-1111-1111-111111111111"}`)) + "/"
	vmessNoPS := "vmess://" + base64.RawURLEncoding.EncodeToString([]byte(`{"v":"2","ps":"","add":"vm.example.com","port":443,"id":"11111111-1111-1111-1111-111111111111"}`))
	vmessWhitespace := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"WS Name","add":"1.2.3.4","port":443,"id":"11111111-1111-1111-1111-111111111111"}`))
	vmessWhitespace = strings.ReplaceAll(vmessWhitespace[:12]+" \t"+vmessWhitespace[12:], "=", "%3D")

	legacySSv4 := "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pw@198.51.100.5:8388"))
	legacySSv6 := "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pw@[2001:db8::1]:8388"))

	cases := []struct {
		name string
		link string
		want string
	}{
		{"auto link", AutoServerLink, "⚡ Auto"},
		{"auto link padded", "  " + AutoServerLink + "  ", "⚡ Auto"},
		{"fragment decoded", "vless://uuid@example.com:443#My%20Node", "My Node"},
		{"fragment literal percent", "vless://uuid@example.com:443#100%", "100%"},
		{"vmess ps no fragment", vmessWithPS, "VMess PS"},
		{"vmess add fallback", vmessNoPS, "vm.example.com"},
		{"vmess whitespace and pct pad", vmessWhitespace, "WS Name"},
		{"vmess fragment wins", vmessWithPS + "#FragWin", "FragWin"},
		{"legacy ss ipv4", legacySSv4, "198.51.100.5"},
		{"legacy ss ipv6", legacySSv6, "2001:db8::1"},
		{"ipv6 hostname", "trojan://pw@[2001:db8::2]:443", "2001:db8::2"},
		{"plain hostname", "vless://uuid@example.com:443", "example.com"},
		{"empty string", "", "Unknown Server"},
		{"invalid url", "://bad", "Unknown Server"},
		{"invalid vmess base64", "vmess://!!!not-base64!!!", "Unknown Server"},
		{"no host no fragment", "vless://", "Unknown Server"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseServerName(tc.link); got != tc.want {
				t.Errorf("ParseServerName(%q) = %q, want %q", tc.link, got, tc.want)
			}
		})
	}
}

func TestParseProxyLink_TrojanColonPasswords(t *testing.T) {
	t.Run("preserves colons in password", func(t *testing.T) {
		cases := []struct {
			name string
			link string
			want string
		}{
			{"user:pass", "trojan://user:pass@example.com:443#t", "user:pass"},
			{"leading colon", "trojan://:secret@example.com:443#t", ":secret"},
			{"multiple colons", "trojan://a:b:c@example.com:443#t", "a:b:c"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ob, err := ParseProxyLink(tc.link)
				if err != nil {
					t.Fatalf("ParseProxyLink(%q) failed: %v", tc.link, err)
				}
				if ob["password"] != tc.want {
					t.Errorf("password = %#v, want %#v", ob["password"], tc.want)
				}
			})
		}
	})

	t.Run("rejects empty credentials", func(t *testing.T) {
		for _, link := range []string{
			"trojan://example.com:443#t",
			"trojan://@example.com:443#t",
			"trojan://:@example.com:443#t",
			"hysteria2://:@example.com:443#h",
		} {
			if _, err := ParseProxyLink(link); err == nil {
				t.Errorf("ParseProxyLink(%q): expected error for empty credentials, got nil", link)
			}
		}
	})
}

func TestParseProxyLink_LegacyShadowsocksServerSplit(t *testing.T) {
	encodeLegacySS := func(payload string) string {
		return "ss://" + base64.RawURLEncoding.EncodeToString([]byte(payload))
	}

	t.Run("valid legacy endpoints", func(t *testing.T) {
		cases := []struct {
			name     string
			payload  string
			wantHost string
			wantPort int
		}{
			{"ipv6", "aes-256-gcm:pw@[2001:db8::1]:8388", "2001:db8::1", 8388},
			{"ipv4", "aes-256-gcm:pw@203.0.113.10:8388", "203.0.113.10", 8388},
			{"ipv6 with surrounding whitespace", "aes-256-gcm:pw@ [2001:db8::1]:8388 ", "2001:db8::1", 8388},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				ob, err := ParseProxyLink(encodeLegacySS(tc.payload))
				if err != nil {
					t.Fatalf("ParseProxyLink(%q) failed: %v", tc.payload, err)
				}
				if ob["server"] != tc.wantHost || ob["server_port"] != tc.wantPort {
					t.Errorf("got server=%#v server_port=%#v, want %q / %d", ob["server"], ob["server_port"], tc.wantHost, tc.wantPort)
				}
				if ob["method"] != "aes-256-gcm" || ob["password"] != "pw" {
					t.Errorf("got method=%#v password=%#v, want aes-256-gcm / pw", ob["method"], ob["password"])
				}
			})
		}
	})

	t.Run("invalid legacy endpoints rejected", func(t *testing.T) {
		cases := []struct {
			name    string
			payload string
		}{
			{"missing port", "aes-256-gcm:pw@203.0.113.10"},
			{"empty port", "aes-256-gcm:pw@203.0.113.10:"},
			{"unbracketed ipv6", "aes-256-gcm:pw@2001:db8::1:8388"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := ParseProxyLink(encodeLegacySS(tc.payload)); err == nil {
					t.Errorf("ParseProxyLink(%q): expected error, got nil", tc.payload)
				}
			})
		}
	})
}

func TestParseProxyLink_TUIC_ALPNNormalized(t *testing.T) {
	ob, err := ParseProxyLink("tuic://11111111-1111-1111-1111-111111111111:pw@example.com:443?alpn=%20h3%20,%20,h2#tuic")
	if err != nil {
		t.Fatalf("ParseProxyLink failed: %v", err)
	}
	want := []string{"h3", "h2"}
	if got, ok := ob["alpn"].([]string); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("alpn = %#v, want %#v", ob["alpn"], want)
	}

	obDefault, err := ParseProxyLink("tuic://11111111-1111-1111-1111-111111111111:pw@example.com:443?alpn=%20,%20#tuic")
	if err != nil {
		t.Fatalf("ParseProxyLink failed: %v", err)
	}
	if got, ok := obDefault["alpn"].([]string); !ok || !reflect.DeepEqual(got, []string{"h3"}) {
		t.Errorf("default alpn = %#v, want [\"h3\"]", obDefault["alpn"])
	}
}
