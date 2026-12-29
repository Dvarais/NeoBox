package core

import (
	"context"
	"fmt"
	"os"
	"time"
)

// OutboundSelectorTag is the well-known tag for the main proxy selector outbound.
const OutboundSelectorTag = "proxy-out"

// OutboundAutoTag is the well-known tag for the automatic urltest failover group.
const OutboundAutoTag = "auto-out"

// AutoServerLink is the virtual pseudo-link representing automatic urltest failover mode.
const AutoServerLink = "neobox://auto"

// FakeIPPrefix is the CIDR range used by sing-box FakeDNS and the matching route rule.
const FakeIPPrefix = "198.18.0.0/15"

// GenerateConfig generates a sing-box configuration for a single proxy outbound.
// Preserved for backward compatibility.
func GenerateConfig(outbound map[string]interface{}, settings Settings, useSystemProxy bool, cacheDBPath string, clashSecret string) (map[string]interface{}, error) {
	return GenerateConfigWithCandidates(nil, outbound, settings, useSystemProxy, cacheDBPath, clashSecret)
}

// GenerateConfigWithCandidates generates a sing-box configuration containing multiple candidates
// in a "selector" outbound group, allowing zero-downtime hot-switching between servers via the Clash API.
func GenerateConfigWithCandidates(candidates []map[string]interface{}, outbound map[string]interface{}, settings Settings, useSystemProxy bool, cacheDBPath string, clashSecret string) (map[string]interface{}, error) {
	outboundTag, ok := outbound["tag"].(string)
	if !ok || outboundTag == "" {
		return nil, fmt.Errorf("outbound map is missing required string field 'tag'")
	}

	workOutbound := make(map[string]interface{}, len(outbound))
	for k, v := range outbound {
		workOutbound[k] = v
	}
	selectorDefaultOverride, _ := workOutbound["_selector_default"].(string)
	delete(workOutbound, "_selector_default")

	activeType, _ := workOutbound["type"].(string)
	useSelector := len(candidates) > 1 && activeType != "wireguard"
	targetDetourTag := outboundTag
	if useSelector {
		targetDetourTag = OutboundSelectorTag
	}

	resolveCtx, resolveCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer resolveCancel()

	// 1. DNS servers
	dnsServers, err := buildDNSServers(resolveCtx, settings, targetDetourTag)
	if err != nil {
		return nil, err
	}

	// 2. Parallel domain resolution and candidate preparation
	prep := resolveAndPrepareCandidates(
		resolveCtx, workOutbound, outboundTag, activeType, useSelector,
		targetDetourTag, selectorDefaultOverride, candidates, settings.TlsFragment,
	)

	// 3. Outbounds, inbounds, routing rules, DNS rules, and rule_set/http_clients
	outboundsList := buildOutbounds(prep)
	inboundsSection := buildInbounds(settings, useSystemProxy)
	routeRules := buildRouteRules(settings, prep)
	dnsRules := buildDNSRules(settings, prep.serverDomainList)
	routeSection, httpClients := buildRouteAndRulesets(settings, routeRules, targetDetourTag, activeType, cacheDBPath)

	// 4. Assemble final config
	logLevel := "warn"
	if settings.VerboseLogging {
		logLevel = "info"
	}

	config := map[string]interface{}{
		"log": map[string]interface{}{
			"level":     logLevel,
			"timestamp": true,
			"output":    os.DevNull,
		},
		"dns": map[string]interface{}{
			"servers":         dnsServers,
			"rules":           dnsRules,
			"final":           "dns-remote",
			"strategy":        "ipv4_only",
			"reverse_mapping": true,
			"optimistic":      true,
		},
		"inbounds":  inboundsSection,
		"outbounds": outboundsList,
		"route":     routeSection,
		"experimental": map[string]interface{}{
			"cache_file": map[string]interface{}{
				"enabled":      true,
				"path":         cacheDBPath,
				"store_fakeip": true,
				"store_dns":    true,
			},
			"clash_api": map[string]interface{}{
				"external_controller": ClashAPIAddr,
				"secret":              clashSecret,
			},
		},
	}

	if activeType == "wireguard" {
		config["endpoints"] = []interface{}{workOutbound}
	}
	if len(httpClients) > 0 {
		config["http_clients"] = httpClients
	}

	return config, nil
}
