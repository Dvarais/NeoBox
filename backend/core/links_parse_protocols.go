package core

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"NeoBox/backend/i18n"
)

func newOutbound(protocol, tag string) map[string]interface{} {
	return map[string]interface{}{
		"type": protocol,
		"tag":  tag,
	}
}

func parseVlessOrTrojan(u *url.URL, protocol, tag string) (map[string]interface{}, error) {
	host, portInt, err := parseRequiredEndpoint(u, protocol, 443)
	if err != nil {
		return nil, err
	}

	outbound := newOutbound(protocol, tag)
	outbound["server"] = host
	outbound["server_port"] = portInt

	if protocol == "vless" {
		if u.User == nil || u.User.Username() == "" {
			return nil, fmt.Errorf("invalid %s link: missing user credentials", protocol)
		}
		outbound["uuid"] = u.User.Username()
	} else {
		if u.User == nil {
			return nil, fmt.Errorf("invalid %s link: missing user credentials", protocol)
		}
		password := fullUserinfoPassword(u.User)
		if password == "" {
			return nil, fmt.Errorf("invalid %s link: missing user credentials", protocol)
		}
		outbound["password"] = password
	}

	params := u.Query()
	transportType := params.Get("type")
	if transportType == "" {
		transportType = "tcp"
	}
	security := params.Get("security")
	if security == "" {
		security = "none"
	}

	if protocol == "vless" {
		if flow := params.Get("flow"); flow != "" {
			outbound["flow"] = flow
		}
	}

	if security == "tls" || security == "reality" {
		sni := params.Get("sni")
		if sni == "" {
			sni = params.Get("peer")
		}
		alpn := parseALPNParam(params.Get("alpn"))
		if len(alpn) == 0 && (transportType == "grpc" || transportType == "http" || transportType == "h2" || transportType == "xhttp" || transportType == "splithttp") {
			alpn = []string{"h2"}
		}
		mlkem := strings.EqualFold(params.Get("support-x25519mlkem768"), "true") || params.Get("support-x25519mlkem768") == "1"
		outbound["tls"] = buildTLSConfig(tlsBuildOpts{
			serverName:   sni,
			fallbackHost: host,
			fingerprint:  params.Get("fp"),
			defaultFP:    "chrome",
			alpn:         alpn,
			insecure:     parseInsecureParam(params),
			reality:      security == "reality",
			publicKey:    params.Get("pbk"),
			shortID:      params.Get("sid"),
			mlkem768:     mlkem && security == "tls",
			recordFrag:   isFragmentRequested(params),
		})
	}

	svcName := params.Get("serviceName")
	if svcName == "" {
		svcName = params.Get("servicename")
	}
	if svcName == "" {
		svcName = params.Get("path")
	}
	transport, err := buildTransportConfig(
		transportType,
		params.Get("path"),
		params.Get("host"),
		svcName,
		params.Get("method"),
		host,
	)
	if err != nil {
		return nil, err
	}
	if transport != nil {
		outbound["transport"] = transport
	}
	return outbound, nil
}

func parseVMess(body, tag string) (map[string]interface{}, error) {
	vmessData, err := decodeVMessJSON(body)
	if err != nil {
		return nil, err
	}
	return buildVMessOutbound(vmessData, tag)
}

func buildVMessOutbound(vmessData map[string]interface{}, tag string) (map[string]interface{}, error) {
	server, _ := vmessData["add"].(string)
	server = strings.TrimSpace(server)
	if server == "" {
		return nil, errors.New("invalid vmess link: missing server address")
	}
	portVal, ok := parseIntValue(vmessData["port"])
	if !ok || portVal < 1 || portVal > 65535 {
		return nil, fmt.Errorf("invalid vmess link: invalid port %v", vmessData["port"])
	}
	uuidVal, _ := vmessData["id"].(string)
	uuidVal = strings.TrimSpace(uuidVal)
	if uuidVal == "" {
		return nil, errors.New("invalid vmess link: missing uuid")
	}
	psVal, _ := vmessData["ps"].(string)
	if psVal == "" {
		psVal = tag
	}
	if psVal == "" {
		psVal = "proxy"
	}

	scy := strings.ToLower(strings.TrimSpace(fieldString(vmessData, "scy")))
	if !validVMessSecurity[scy] {
		scy = "auto"
	}

	outbound := map[string]interface{}{
		"type":        "vmess",
		"tag":         psVal,
		"server":      server,
		"server_port": portVal,
		"uuid":        uuidVal,
		"security":    scy,
	}

	if tlsVal, _ := vmessData["tls"].(string); strings.EqualFold(tlsVal, "tls") {
		sniVal, _ := vmessData["sni"].(string)
		fpVal, _ := vmessData["fp"].(string)
		var alpn []string
		for _, a := range fieldStrings(vmessData, "alpn") {
			if trimmed := strings.TrimSpace(a); trimmed != "" {
				alpn = append(alpn, trimmed)
			}
		}
		insecure := fieldBool(vmessData, "insecure") || fieldBool(vmessData, "allowInsecure") || fieldBool(vmessData, "allowinsecure")
		outbound["tls"] = buildTLSConfig(tlsBuildOpts{
			serverName:   sniVal,
			fallbackHost: server,
			fingerprint:  fpVal,
			defaultFP:    "chrome",
			alpn:         alpn,
			insecure:     insecure,
			recordFrag:   isFragmentRequestedVMess(vmessData),
		})
	}

	netVal, _ := vmessData["net"].(string)
	pathVal, _ := vmessData["path"].(string)
	hostVal, _ := vmessData["host"].(string)
	methodVal, _ := vmessData["method"].(string)
	svcVal, _ := vmessData["serviceName"].(string)
	if svcVal == "" {
		svcVal, _ = vmessData["servicename"].(string)
	}
	if svcVal == "" {
		svcVal = pathVal
	}
	transport, err := buildTransportConfig(netVal, pathVal, hostVal, svcVal, methodVal, server)
	if err != nil {
		return nil, err
	}
	if transport != nil {
		outbound["transport"] = transport
	}
	return outbound, nil
}

func parseShadowsocks(u *url.URL, tag string) (map[string]interface{}, error) {
	outbound := newOutbound("shadowsocks", tag)
	if name, opts := parsePluginParam(u.Query().Get("plugin")); name != "" {
		outbound["plugin"] = name
		if opts != "" {
			outbound["plugin_opts"] = opts
		}
	}

	var authPart string
	if u.User != nil {
		authPart = u.User.String()
	}

	// Shadowsocks legacy base64 parsing.
	if authPart == "" && u.Hostname() != "" && u.Port() == "" {
		decoded, err := decodeBase64Any(u.Hostname())
		if err == nil && strings.Contains(string(decoded), "@") {
			parts := strings.SplitN(string(decoded), "@", 2)
			auth := parts[0]
			serverPart := strings.TrimSpace(parts[1])

			authParts := strings.SplitN(auth, ":", 2)
			if len(authParts) < 2 {
				return nil, fmt.Errorf("invalid shadowsocks legacy auth format: missing ':'")
			}
			legacyHost, portStr, err := net.SplitHostPort(serverPart)
			if err != nil {
				return nil, fmt.Errorf("invalid shadowsocks legacy server format %q: %w", serverPart, err)
			}
			portInt, err := parsePortOrDefault(portStr, 0)
			if err != nil {
				return nil, fmt.Errorf("invalid shadowsocks legacy server port: %w", err)
			}
			legacyHost = strings.TrimSpace(legacyHost)
			legacyMethod := strings.TrimSpace(authParts[0])
			legacyPass := authParts[1]
			if legacyHost == "" {
				return nil, errors.New("invalid shadowsocks legacy link: missing server address")
			}
			if legacyMethod == "" || legacyPass == "" {
				return nil, errors.New("invalid shadowsocks legacy link: missing method or password")
			}
			outbound["server"] = legacyHost
			outbound["server_port"] = portInt
			outbound["method"] = legacyMethod
			outbound["password"] = legacyPass
			return outbound, nil
		}
	}

	host, portInt, err := parseRequiredEndpoint(u, "shadowsocks", 0)
	if err != nil {
		return nil, err
	}
	outbound["server"] = host
	outbound["server_port"] = portInt

	var ssMethod, ssPassword string
	if authPart != "" {
		decodedFromB64 := false
		if !strings.Contains(authPart, ":") {
			if decoded, err := decodeBase64Any(UnescapeOrKeep(authPart)); err == nil {
				authPart = string(decoded)
				decodedFromB64 = true
			}
		}
		authParts := strings.SplitN(authPart, ":", 2)
		if len(authParts) == 2 {
			if decodedFromB64 {
				ssMethod = strings.TrimSpace(authParts[0])
				ssPassword = authParts[1]
			} else {
				ssMethod = strings.TrimSpace(UnescapeOrKeep(authParts[0]))
				ssPassword = UnescapeOrKeep(authParts[1])
			}
		}
	}
	if ssMethod == "" || ssPassword == "" {
		return nil, errors.New("invalid shadowsocks link: missing method or password")
	}
	outbound["method"] = ssMethod
	outbound["password"] = ssPassword
	return outbound, nil
}

func parseTUIC(u *url.URL, tag string) (map[string]interface{}, error) {
	host, portInt, err := parseRequiredEndpoint(u, "tuic", 443)
	if err != nil {
		return nil, err
	}
	if u.User == nil || u.User.Username() == "" {
		return nil, errors.New("invalid tuic link: missing user credentials")
	}

	outbound := newOutbound("tuic", tag)
	outbound["server"] = host
	outbound["server_port"] = portInt
	outbound["uuid"] = u.User.Username()
	p, _ := u.User.Password()
	outbound["password"] = p

	params := u.Query()
	cc := params.Get("congestion_control")
	if cc == "" {
		cc = "bbr"
	}
	outbound["congestion_control"] = cc

	alpn := parseALPNParam(params.Get("alpn"))
	if len(alpn) == 0 {
		alpn = []string{"h3"}
	}
	outbound["alpn"] = alpn

	outbound["tls"] = buildTLSConfig(tlsBuildOpts{
		serverName:   params.Get("sni"),
		fallbackHost: host,
	})
	return outbound, nil
}

func parseHysteria2(u *url.URL, tag string) (map[string]interface{}, error) {
	host, portInt, err := parseRequiredEndpoint(u, "hysteria2", 443)
	if err != nil {
		return nil, err
	}
	password := fullUserinfoPassword(u.User)
	if password == "" {
		return nil, errors.New("invalid hysteria2 link: missing auth password")
	}

	outbound := newOutbound("hysteria2", tag)
	outbound["server"] = host
	outbound["server_port"] = portInt
	outbound["password"] = password

	params := u.Query()
	if obfsType := params.Get("obfs"); obfsType != "" {
		outbound["obfs"] = map[string]interface{}{
			"type":     obfsType,
			"password": params.Get("obfs-password"),
		}
	}
	if up := params.Get("upmbps"); up != "" {
		if v, err := strconv.Atoi(up); err == nil {
			outbound["up_mbps"] = v
		}
	}
	if down := params.Get("downmbps"); down != "" {
		if v, err := strconv.Atoi(down); err == nil {
			outbound["down_mbps"] = v
		}
	}
	if ports := parseServerPorts(params.Get("mport")); len(ports) > 0 {
		outbound["server_ports"] = ports
	}

	sni := params.Get("sni")
	if sni == "" {
		sni = params.Get("peer")
	}
	alpn := parseALPNParam(params.Get("alpn"))
	if len(alpn) == 0 {
		alpn = []string{"h3"}
	}
	outbound["tls"] = buildTLSConfig(tlsBuildOpts{
		serverName:   sni,
		fallbackHost: host,
		alpn:         alpn,
		insecure:     parseInsecureParam(params),
	})
	return outbound, nil
}

func parseHysteria(u *url.URL, tag string) (map[string]interface{}, error) {
	host, portInt, err := parseRequiredEndpoint(u, "hysteria", 443)
	if err != nil {
		return nil, err
	}

	outbound := newOutbound("hysteria", tag)
	outbound["server"] = host
	outbound["server_port"] = portInt

	params := u.Query()
	auth := params.Get("auth")
	if auth == "" {
		auth = params.Get("authStr")
	}
	if auth != "" {
		outbound["auth_str"] = auth
	}
	if obfs := params.Get("obfsParam"); obfs != "" {
		outbound["obfs"] = obfs
	}
	if up := params.Get("up"); up != "" {
		outbound["up"] = up
	}
	if down := params.Get("down"); down != "" {
		outbound["down"] = down
	}
	if ports := parseServerPorts(params.Get("mport")); len(ports) > 0 {
		outbound["server_ports"] = ports
	}

	sni := params.Get("peer")
	if sni == "" {
		sni = params.Get("sni")
	}
	alpn := parseALPNParam(params.Get("alpn"))
	if len(alpn) == 0 {
		alpn = []string{"h3"}
	}
	outbound["tls"] = buildTLSConfig(tlsBuildOpts{
		serverName:   sni,
		fallbackHost: host,
		alpn:         alpn,
		insecure:     parseInsecureParam(params),
	})
	return outbound, nil
}

func parseAnyTLS(u *url.URL, tag string) (map[string]interface{}, error) {
	host, portInt, err := parseRequiredEndpoint(u, "anytls", 443)
	if err != nil {
		return nil, err
	}

	outbound := newOutbound("anytls", tag)
	outbound["server"] = host
	outbound["server_port"] = portInt

	if u.User != nil {
		outbound["password"] = fullUserinfoPassword(u.User)
	}

	params := u.Query()
	outbound["tls"] = buildTLSConfig(tlsBuildOpts{
		serverName:   params.Get("sni"),
		fallbackHost: host,
		fingerprint:  params.Get("fp"),
		alpn:         parseALPNParam(params.Get("alpn")),
		insecure:     parseInsecureParam(params),
	})
	return outbound, nil
}

func parseSocks(u *url.URL, tag string) (map[string]interface{}, error) {
	host, portInt, err := parseRequiredEndpoint(u, "socks", 1080)
	if err != nil {
		return nil, err
	}

	outbound := newOutbound("socks", tag)
	outbound["server"] = host
	outbound["server_port"] = portInt
	outbound["version"] = "5"

	if u.User != nil {
		if username := u.User.Username(); username != "" {
			outbound["username"] = username
		}
		if password, ok := u.User.Password(); ok && password != "" {
			outbound["password"] = password
		}
	}
	return outbound, nil
}

func parseWireGuard(u *url.URL, tag string) (map[string]interface{}, error) {
	host, portInt, err := parseRequiredEndpoint(u, "wireguard", 51820)
	if err != nil {
		return nil, err
	}
	if u.User == nil || u.User.Username() == "" {
		return nil, errors.New("invalid wireguard link: missing private key")
	}
	params := u.Query()

	var addresses []string
	for _, address := range strings.Split(params.Get("address"), ",") {
		if address = strings.TrimSpace(address); address != "" {
			addresses = append(addresses, withPrefixLength(address))
		}
	}
	if len(addresses) == 0 {
		return nil, errors.New(i18n.T(i18n.ErrWireGuardNoAddress))
	}

	peer := map[string]interface{}{
		"address":     host,
		"port":        portInt,
		"public_key":  params.Get("publickey"),
		"allowed_ips": []string{"0.0.0.0/0", "::/0"},
	}
	if psk := params.Get("presharedkey"); psk != "" {
		peer["pre_shared_key"] = psk
	}
	if keepalive, err := strconv.Atoi(params.Get("keepalive")); err == nil && keepalive > 0 {
		peer["persistent_keepalive_interval"] = keepalive
	}
	if reserved := parseReserved(params.Get("reserved")); reserved != nil {
		peer["reserved"] = reserved
	}

	outbound := newOutbound("wireguard", tag)
	outbound["address"] = addresses
	outbound["private_key"] = u.User.Username()
	outbound["peers"] = []interface{}{peer}
	if mtu, err := strconv.Atoi(params.Get("mtu")); err == nil && mtu > 0 {
		outbound["mtu"] = mtu
	}
	return outbound, nil
}

func parseHTTPProxy(u *url.URL, tag string) (map[string]interface{}, error) {
	host, portInt, err := parseRequiredEndpoint(u, "http", 80)
	if err != nil {
		return nil, err
	}

	outbound := newOutbound("http", tag)
	outbound["server"] = host
	outbound["server_port"] = portInt

	if u.User != nil {
		if username := u.User.Username(); username != "" {
			outbound["username"] = username
		}
		if password, ok := u.User.Password(); ok && password != "" {
			outbound["password"] = password
		}
	}

	params := u.Query()
	if tlsParam := params.Get("tls"); tlsParam == "1" || tlsParam == "true" {
		insecure := params.Get("insecure") == "1" || params.Get("insecure") == "true"
		outbound["tls"] = buildTLSConfig(tlsBuildOpts{
			serverName:   params.Get("sni"),
			fallbackHost: host,
			insecure:     insecure,
		})
	}
	return outbound, nil
}
