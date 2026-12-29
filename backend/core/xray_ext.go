package core

import (
	"encoding/json"
	"strings"
)

// parseXrayExtJSON converts an xray-ext JSON subscription array into canonical
// proxy share links by populating the shared node model from subscription_formats.go.
func parseXrayExtJSON(bodyBytes []byte) []string {
	var jsonArray []map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &jsonArray); err != nil {
		return nil
	}

	var links []string
	for _, item := range jsonArray {
		outbounds, _ := item["outbounds"].([]interface{})
		itemRemarks, _ := item["remarks"].(string)

		for _, outboundVal := range outbounds {
			outbound, ok := outboundVal.(map[string]interface{})
			if !ok {
				continue
			}
			proto, _ := outbound["protocol"].(string)
			tag, _ := outbound["tag"].(string)
			remarks := itemRemarks
			if remarks == "" {
				remarks = tag
			}
			if remarks == "" {
				remarks = "Proxy"
			}
			if strings.Contains(remarks, "Автовыбор") && tag == "auto" {
				continue
			}

			n := xrayExtOutboundToNode(proto, remarks, outbound)
			if n == nil {
				continue
			}
			if link := n.link(); link != "" {
				links = append(links, link)
			}
		}
	}
	return links
}

func xrayExtOutboundToNode(proto, remarks string, outbound map[string]interface{}) *node {
	settings := fieldMap(outbound, "settings")
	stream := fieldMap(outbound, "streamSettings")

	n := &node{
		protocol: proto,
		name:     remarks,
		network:  fieldString(stream, "network"),
	}
	if n.network == "" {
		n.network = "tcp"
	}

	switch proto {
	case "vless", "vmess":
		vnexts, _ := settings["vnext"].([]interface{})
		if len(vnexts) == 0 {
			return nil
		}
		vnext, ok := vnexts[0].(map[string]interface{})
		if !ok {
			return nil
		}
		n.server = fieldString(vnext, "address")
		n.port, _ = parseIntValue(vnext["port"])
		users, _ := vnext["users"].([]interface{})
		if len(users) == 0 {
			return nil
		}
		user, ok := users[0].(map[string]interface{})
		if !ok {
			return nil
		}
		n.uuid = fieldString(user, "id")
		if proto == "vless" {
			n.flow = fieldString(user, "flow")
		} else {
			n.method = fieldString(user, "security")
		}

	case "trojan":
		servers, _ := settings["servers"].([]interface{})
		if len(servers) == 0 {
			return nil
		}
		srv, ok := servers[0].(map[string]interface{})
		if !ok {
			return nil
		}
		n.server = fieldString(srv, "address")
		n.port, _ = parseIntValue(srv["port"])
		n.password = fieldString(srv, "password")

	case "shadowsocks", "ss":
		n.protocol = "ss"
		servers, _ := settings["servers"].([]interface{})
		if len(servers) == 0 {
			return nil
		}
		srv, ok := servers[0].(map[string]interface{})
		if !ok {
			return nil
		}
		n.server = fieldString(srv, "address")
		n.port, _ = parseIntValue(srv["port"])
		n.method = fieldString(srv, "method")
		n.password = fieldString(srv, "password")

	default:
		return nil
	}

	if n.server == "" || n.port < 1 || n.port > 65535 {
		return nil
	}

	switch fieldString(stream, "security") {
	case "reality":
		n.reality = true
		if reality := fieldMap(stream, "realitySettings"); reality != nil {
			n.sni = fieldString(reality, "serverName")
			n.fingerprint = fieldString(reality, "fingerprint")
			n.publicKey = fieldString(reality, "publicKey")
			n.shortID = fieldString(reality, "shortId")
		}
	case "tls":
		n.tls = true
		if tls := fieldMap(stream, "tlsSettings"); tls != nil {
			n.sni = fieldString(tls, "serverName")
			n.fingerprint = fieldString(tls, "fingerprint")
			n.alpn = fieldStrings(tls, "alpn")
			n.insecure = fieldBool(tls, "allowInsecure") || fieldBool(tls, "insecure")
		}
	}

	switch n.network {
	case "ws":
		if ws := fieldMap(stream, "wsSettings"); ws != nil {
			n.path = fieldString(ws, "path")
			if headers := fieldMap(ws, "headers"); headers != nil {
				n.host = fieldString(headers, "Host")
				if n.host == "" {
					n.host = fieldString(headers, "host")
				}
			}
		}
	case "grpc":
		if grpc := fieldMap(stream, "grpcSettings"); grpc != nil {
			n.serviceName = fieldString(grpc, "serviceName")
		}
	case "httpupgrade":
		if hu := fieldMap(stream, "httpupgradeSettings"); hu != nil {
			n.path = fieldString(hu, "path")
			n.host = fieldString(hu, "host")
		}
	case "http", "h2":
		if h2 := fieldMap(stream, "httpSettings"); h2 != nil {
			n.path = fieldString(h2, "path")
			if hosts := fieldStrings(h2, "host"); len(hosts) > 0 {
				n.host = hosts[0]
			}
		}
	}
	return n
}
