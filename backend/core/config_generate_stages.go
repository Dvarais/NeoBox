package core

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type preparedOutbounds struct {
	workOutbound            map[string]interface{}
	outboundTag             string
	activeType              string
	useSelector             bool
	targetDetourTag         string
	selectorDefaultOverride string
	preparedCandidates      []map[string]interface{}
	candidateTags           []string
	directIPList            []string
	serverDomainList        []string
}

func cloneTLSWithFragment(outbound map[string]interface{}, tlsFragment *bool) {
	tlsMap, ok := outbound["tls"].(map[string]interface{})
	if !ok {
		return
	}
	workTLS := make(map[string]interface{}, len(tlsMap)+1)
	for k, v := range tlsMap {
		workTLS[k] = v
	}
	if tlsFragment != nil {
		if *tlsFragment {
			workTLS["record_fragment"] = true
		} else {
			delete(workTLS, "record_fragment")
		}
	}
	outbound["tls"] = workTLS
}

func buildDNSServers(ctx context.Context, settings Settings, targetDetourTag string) ([]map[string]interface{}, error) {
	remote, err := remoteDNSServer(settings.Dns, targetDetourTag)
	if err != nil {
		return nil, err
	}
	resolveRemoteDNSHost(ctx, remote)
	dnsServers := []map[string]interface{}{
		remote,
		{
			"type": "local",
			"tag":  "dns-direct",
		},
	}

	if settings.FakeDns && settings.TunMode {
		dnsServers = append(dnsServers, map[string]interface{}{
			"tag":         "dns-fake",
			"type":        "fakeip",
			"inet4_range": FakeIPPrefix,
		})
	}
	return dnsServers, nil
}

func resolveDomainsParallel(ctx context.Context, domains []string) map[string][]net.IP {
	resolvedIPs := make(map[string][]net.IP, len(domains))
	if len(domains) == 0 {
		return resolvedIPs
	}
	var resolveMu sync.Mutex
	var wg sync.WaitGroup
	for _, domain := range domains {
		wg.Add(1)
		go func(dom string) {
			defer wg.Done()
			ips, err := ResolveHost(ctx, dom)
			if err == nil && len(ips) > 0 {
				resolveMu.Lock()
				resolvedIPs[dom] = ips
				resolveMu.Unlock()
			}
		}(domain)
	}
	wg.Wait()
	return resolvedIPs
}

func pickBestIP(ips []net.IP) string {
	for _, ip := range ips {
		if ip4 := ip.To4(); ip4 != nil {
			return ip4.String()
		}
	}
	if len(ips) > 0 {
		return ips[0].String()
	}
	return ""
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func resolveAndPrepareCandidates(
	ctx context.Context,
	workOutbound map[string]interface{},
	outboundTag string,
	activeType string,
	useSelector bool,
	targetDetourTag string,
	selectorDefaultOverride string,
	candidates []map[string]interface{},
	tlsFragment *bool,
) *preparedOutbounds {
	allServerDomains := make(map[string]bool)
	allDirectIPs := make(map[string]bool)

	origDomain, _ := ServerEndpoint(workOutbound)
	origDomain = strings.Trim(origDomain, "[]")
	serverDomain := origDomain
	workOutbound["domain_resolver"] = "dns-direct"
	if origDomain != "" && net.ParseIP(origDomain) == nil {
		allServerDomains[origDomain] = true
	}

	cloneTLSWithFragment(workOutbound, tlsFragment)
	wgPeer := copyFirstWireGuardPeer(workOutbound)

	var domainsToResolve []string
	seenDomains := make(map[string]bool)
	if serverDomain != "" && net.ParseIP(serverDomain) == nil {
		domainsToResolve = append(domainsToResolve, serverDomain)
		seenDomains[serverDomain] = true
	}
	if useSelector {
		for _, cand := range candidates {
			if cand == nil {
				continue
			}
			d, _ := ServerEndpoint(cand)
			d = strings.Trim(d, "[]")
			if d != "" && net.ParseIP(d) == nil && !seenDomains[d] {
				domainsToResolve = append(domainsToResolve, d)
				seenDomains[d] = true
			}
		}
	}

	resolvedIPs := resolveDomainsParallel(ctx, domainsToResolve)

	if ips, ok := resolvedIPs[serverDomain]; ok {
		if best := pickBestIP(ips); best != "" {
			if wgPeer != nil {
				wgPeer["address"] = best
			} else {
				workOutbound["server"] = best
			}
		}
	}
	serverHost, _ := ServerEndpoint(workOutbound)
	cleanHost := strings.Trim(serverHost, "[]")
	if net.ParseIP(cleanHost) != nil {
		allDirectIPs[cleanHost] = true
	}

	preparedCandidates := []map[string]interface{}{workOutbound}
	candidateTags := []string{outboundTag}
	usedTags := map[string]bool{outboundTag: true}

	if useSelector {
		for i, cand := range candidates {
			if cand == nil {
				continue
			}
			cType, _ := cand["type"].(string)
			if cType == "wireguard" {
				continue
			}
			cTag, _ := cand["tag"].(string)
			if cTag == "" {
				cTag = fmt.Sprintf("proxy-%d", i+1)
			}
			if cTag == outboundTag && i == 0 {
				continue
			}
			uniqueTag := cTag
			counter := 2
			for usedTags[uniqueTag] {
				uniqueTag = fmt.Sprintf("%s-%d", cTag, counter)
				counter++
			}
			usedTags[uniqueTag] = true

			wCand := make(map[string]interface{}, len(cand))
			for k, v := range cand {
				wCand[k] = v
			}
			wCand["tag"] = uniqueTag
			wCand["domain_resolver"] = "dns-direct"

			cloneTLSWithFragment(wCand, tlsFragment)

			cDomain, _ := ServerEndpoint(wCand)
			cDomain = strings.Trim(cDomain, "[]")
			if cDomain != "" && net.ParseIP(cDomain) == nil {
				allServerDomains[cDomain] = true
				if ips, ok := resolvedIPs[cDomain]; ok {
					if best := pickBestIP(ips); best != "" {
						wCand["server"] = best
					}
				}
			}
			cH, _ := ServerEndpoint(wCand)
			cCleanH := strings.Trim(cH, "[]")
			if net.ParseIP(cCleanH) != nil {
				allDirectIPs[cCleanH] = true
			}

			preparedCandidates = append(preparedCandidates, wCand)
			candidateTags = append(candidateTags, uniqueTag)
		}
	}

	return &preparedOutbounds{
		workOutbound:            workOutbound,
		outboundTag:             outboundTag,
		activeType:              activeType,
		useSelector:             useSelector,
		targetDetourTag:         targetDetourTag,
		selectorDefaultOverride: selectorDefaultOverride,
		preparedCandidates:      preparedCandidates,
		candidateTags:           candidateTags,
		directIPList:            sortedKeys(allDirectIPs),
		serverDomainList:        sortedKeys(allServerDomains),
	}
}

func buildOutbounds(prep *preparedOutbounds) []interface{} {
	if prep.activeType == "wireguard" {
		return []interface{}{
			map[string]interface{}{"type": "direct", "tag": "direct"},
			map[string]interface{}{"type": "block", "tag": "block"},
		}
	}

	var outboundsList []interface{}
	if prep.useSelector {
		selectorOutbounds := make([]string, 0, len(prep.candidateTags)+1)
		selectorOutbounds = append(selectorOutbounds, OutboundAutoTag)
		selectorOutbounds = append(selectorOutbounds, prep.candidateTags...)

		selectorDefault := prep.outboundTag
		if prep.selectorDefaultOverride != "" {
			selectorDefault = prep.selectorDefaultOverride
		}

		selectorOutbound := map[string]interface{}{
			"type":                        "selector",
			"tag":                         OutboundSelectorTag,
			"outbounds":                   selectorOutbounds,
			"default":                     selectorDefault,
			"interrupt_exist_connections": true,
		}

		autoOutbound := map[string]interface{}{
			"type":                        "urltest",
			"tag":                         OutboundAutoTag,
			"outbounds":                   prep.candidateTags,
			"url":                         "https://www.gstatic.com/generate_204",
			"interval":                    "3m",
			"tolerance":                   50,
			"idle_timeout":                "30m",
			"interrupt_exist_connections": true,
		}

		outboundsList = append(outboundsList, selectorOutbound, autoOutbound)
		for _, cand := range prep.preparedCandidates {
			outboundsList = append(outboundsList, cand)
		}
	} else {
		outboundsList = append(outboundsList, prep.workOutbound)
	}
	outboundsList = append(outboundsList,
		map[string]interface{}{"type": "direct", "tag": "direct"},
		map[string]interface{}{"type": "block", "tag": "block"},
	)
	return outboundsList
}

func buildInbounds(settings Settings, useSystemProxy bool) []map[string]interface{} {
	listen := ProxyListenHost
	if settings.AllowLan {
		listen = "0.0.0.0"
	}
	inboundsSection := []map[string]interface{}{
		{
			"type":             "mixed",
			"tag":              "mixed-in",
			"listen":           listen,
			"listen_port":      ProxyListenPort,
			"set_system_proxy": useSystemProxy,
		},
	}
	if settings.TunMode {
		inboundsSection = append(inboundsSection, map[string]interface{}{
			"type":           "tun",
			"tag":            "tun-in",
			"interface_name": "tun-neobox",
			"address":        []string{"172.18.0.1/30", "fdfe:dcba:9876::1/126"},
			"auto_route":     true,
			"strict_route":   true,
			"udp_mapping":    "endpoint_independent",
			"udp_filtering":  "endpoint_independent",
			"udp_timeout":    "5m",
			"stack":          "mixed",
			"mtu":            9000,
		})
	}
	return inboundsSection
}

func buildRouteRules(settings Settings, prep *preparedOutbounds) []map[string]interface{} {
	tunMode := settings.TunMode
	processMode := settings.ProcessMode
	if processMode == "" {
		processMode = "blacklist"
	}
	var processList []string
	if processMode == "blacklist" {
		if len(settings.ProcessListBlacklist) > 0 {
			processList = settings.ProcessListBlacklist
		} else {
			processList = settings.ProcessList
		}
	} else {
		processList = settings.ProcessListWhitelist
	}

	activeInbounds := []string{"mixed-in"}
	if tunMode {
		activeInbounds = append(activeInbounds, "tun-in")
	}

	routeRules := []map[string]interface{}{
		{"inbound": activeInbounds, "action": "sniff", "timeout": "1s"},
		{"port": []int{53}, "action": "hijack-dns"},
		{"protocol": "dns", "action": "hijack-dns"},
		{"network": "udp", "port": []int{5351}, "action": "reject", "method": "default"},
	}

	for _, ipStr := range prep.directIPList {
		ip := net.ParseIP(ipStr)
		if ip == nil {
			continue
		}
		cidr := ipStr + "/128"
		if ip4 := ip.To4(); ip4 != nil {
			cidr = ip4.String() + "/32"
		}
		routeRules = append(routeRules, map[string]interface{}{
			"ip_cidr":  []string{cidr},
			"action":   "route",
			"outbound": "direct",
		})
	}
	for _, d := range prep.serverDomainList {
		routeRules = append(routeRules, map[string]interface{}{
			"domain":   []string{d},
			"action":   "route",
			"outbound": "direct",
		})
	}

	if boolDefault(settings.Ipv6LeakProtection, true) {
		routeRules = append(routeRules, map[string]interface{}{
			"ip_version": 6, "action": "reject",
		})
	}

	if settings.BlockTorrent {
		routeRules = append(routeRules, map[string]interface{}{
			"protocol": []string{"bittorrent"},
			"action":   "reject",
			"method":   "default",
		})
	}

	if settings.BlockQuic {
		routeRules = append(routeRules, map[string]interface{}{
			"network": "udp",
			"port":    []int{443},
			"action":  "reject",
			"method":  "default",
		})
	}

	for _, rule := range settings.CustomRules {
		if rule.Value == "" || rule.Type == "" || rule.Action == "" {
			continue
		}
		var outbound string
		switch rule.Action {
		case "direct":
			outbound = "direct"
		case "block":
			outbound = "block"
		case "proxy":
			outbound = prep.targetDetourTag
		default:
			continue
		}
		ruleEntry := map[string]interface{}{
			"action":   "route",
			"outbound": outbound,
		}
		switch rule.Type {
		case "domain":
			ruleEntry["domain"] = []string{rule.Value}
		case "domain_suffix":
			ruleEntry["domain_suffix"] = []string{rule.Value}
		case "domain_keyword":
			ruleEntry["domain_keyword"] = []string{rule.Value}
		case "ip_cidr":
			ruleEntry["ip_cidr"] = []string{rule.Value}
		case "process":
			if !tunMode {
				continue
			}
			name, ok := NormaliseProcessName(rule.Value)
			if !ok {
				continue
			}
			ruleEntry["process_name"] = []string{name}
		default:
			continue
		}
		routeRules = append(routeRules, ruleEntry)
	}

	if tunMode && len(processList) > 0 && processMode == "blacklist" {
		routeRules = append(routeRules, map[string]interface{}{
			"process_name": processList,
			"action":       "route",
			"outbound":     "direct",
		})
	}

	routeRules = append(routeRules, map[string]interface{}{
		"ip_is_private": true,
		"action":        "route",
		"outbound":      "direct",
	})

	if settings.BypassRu {
		routeRules = append(routeRules, map[string]interface{}{
			"rule_set": []string{"geoip-ru", "geosite-category-ru"},
			"action":   "route",
			"outbound": "direct",
		})
	}

	whitelistCatchAll := false
	if tunMode && len(processList) > 0 && processMode != "blacklist" {
		routeRules = append(routeRules, map[string]interface{}{
			"process_name": processList,
			"action":       "route",
			"outbound":     prep.targetDetourTag,
		})
		whitelistCatchAll = true
	}

	if settings.FakeDns && tunMode {
		routeRules = append(routeRules, map[string]interface{}{
			"ip_cidr":  []string{FakeIPPrefix},
			"action":   "route",
			"outbound": prep.targetDetourTag,
		})
	}

	if whitelistCatchAll {
		routeRules = append(routeRules, map[string]interface{}{
			"action":   "route",
			"outbound": "direct",
		})
	}

	return routeRules
}

func buildDNSRules(settings Settings, serverDomainList []string) []map[string]interface{} {
	domains := []string{"localhost", "wails.localhost"}
	seenDNSEntry := map[string]bool{"localhost": true, "wails.localhost": true}
	for _, d := range serverDomainList {
		if !seenDNSEntry[d] {
			seenDNSEntry[d] = true
			domains = append(domains, d)
		}
	}
	firstDNSRule := map[string]interface{}{
		"domain_suffix": []string{".local", ".localhost"},
		"domain":        domains,
		"server":        "dns-direct",
	}
	dnsRules := []map[string]interface{}{firstDNSRule}
	if settings.BypassRu {
		dnsRules = append(dnsRules, map[string]interface{}{
			"rule_set": []string{"geosite-category-ru"},
			"action":   "route",
			"server":   "dns-direct",
		})
	}
	if settings.FakeDns && settings.TunMode {
		dnsRules = append(dnsRules, map[string]interface{}{
			"query_type": []string{"A", "AAAA"},
			"action":     "route",
			"server":     "dns-fake",
		})
	} else if boolDefault(settings.Ipv6LeakProtection, true) {
		dnsRules = append(dnsRules, map[string]interface{}{
			"query_type": []string{"AAAA"},
			"action":     "route",
			"server":     "dns-remote",
		})
	}
	return dnsRules
}

func buildRouteAndRulesets(
	settings Settings,
	routeRules []map[string]interface{},
	targetDetourTag string,
	activeType string,
	cacheDBPath string,
) (map[string]interface{}, []map[string]interface{}) {
	defaultResolver := "dns-direct"
	if boolDefault(settings.DnsLeakProtection, true) {
		defaultResolver = "dns-remote"
	}
	routeSection := map[string]interface{}{
		"rules":                   routeRules,
		"auto_detect_interface":   true,
		"default_domain_resolver": defaultResolver,
		"final":                   targetDetourTag,
	}

	if !settings.BypassRu {
		return routeSection, nil
	}

	downloadDetour := targetDetourTag
	if activeType == "wireguard" {
		downloadDetour = "direct"
	}
	httpClients := []map[string]interface{}{
		{
			"tag":    "ruleset-client",
			"detour": downloadDetour,
		},
	}
	routeSection["default_http_client"] = "ruleset-client"

	rulesDir := filepath.Join(filepath.Dir(cacheDBPath), "rules")
	routeSection["rule_set"] = []map[string]interface{}{
		{
			"tag":          "geoip-ru",
			"type":         "remote",
			"format":       "binary",
			"url":          "https://raw.githubusercontent.com/SagerNet/sing-geoip/rule-set/geoip-ru.srs",
			"initial_path": filepath.Join(rulesDir, "geoip-ru.srs"),
			"http_client":  "ruleset-client",
		},
		{
			"tag":          "geosite-category-ru",
			"type":         "remote",
			"format":       "binary",
			"url":          "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-category-ru.srs",
			"initial_path": filepath.Join(rulesDir, "geosite-category-ru.srs"),
			"http_client":  "ruleset-client",
		},
	}
	return routeSection, httpClients
}
