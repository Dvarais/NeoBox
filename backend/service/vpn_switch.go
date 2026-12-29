package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"NeoBox/backend/core"
	"NeoBox/backend/platform"
)

// VPN selector candidates, zero-downtime hot-switching, and Kill Switch target resolution.

// buildCandidates collects valid non-wireguard proxy candidates from subscriptions,
// assigns unique outbound tags, and builds the link-to-tag mapping for the Clash API selector.
// When activeOutbound is nil (e.g. for Auto mode), all valid subscription proxies are collected.
func (s *AppService) buildCandidates(activeLink string, activeOutbound map[string]interface{}) ([]map[string]interface{}, map[string]string) {
	linkToTag := make(map[string]string)
	trimmedActive := strings.TrimSpace(activeLink)
	var activeTag string
	var activeType string
	if activeOutbound != nil {
		activeType, _ = activeOutbound["type"].(string)
		activeTag, _ = activeOutbound["tag"].(string)
		if activeTag == "" {
			activeTag = parseServerNameFromLink(trimmedActive)
			if activeTag == "" {
				activeTag = "proxy"
			}
			activeOutbound["tag"] = activeTag
		}
		linkToTag[trimmedActive] = activeTag

		// WireGuard is defined as an endpoint in sing-box, not an outbound.
		// Endpoints cannot be placed inside a selector outbound group.
		if activeType == "wireguard" {
			return []map[string]interface{}{activeOutbound}, linkToTag
		}
	}

	s.settings.fileMu.Lock()
	data := s.readSubscriptionsLocked()
	s.settings.fileMu.Unlock()

	var subs []Subscription
	if data != nil {
		if err := json.Unmarshal(data, &subs); err != nil {
			s.logWarn("vpn", "buildCandidates failed to unmarshal subscriptions: %v", err)
		}
	}

	totalEstimated := 1
	for _, sub := range subs {
		totalEstimated += len(sub.Links)
	}

	usedTags := make(map[string]bool, totalEstimated)
	seenLinks := make(map[string]bool, totalEstimated)
	candidates := make([]map[string]interface{}, 0, totalEstimated)

	if activeOutbound != nil {
		usedTags[activeTag] = true
		seenLinks[trimmedActive] = true
		candidates = append(candidates, activeOutbound)
	}

	for _, sub := range subs {
		for _, rawLink := range sub.Links {
			lnk := strings.TrimSpace(rawLink)
			if lnk == "" || seenLinks[lnk] || lnk == core.AutoServerLink {
				continue
			}
			seenLinks[lnk] = true

			candOut, err := core.ParseProxyLink(lnk)
			if err != nil {
				continue
			}
			cType, _ := candOut["type"].(string)
			if cType == "wireguard" {
				continue
			}

			cTag, _ := candOut["tag"].(string)
			if cTag == "" {
				cTag = parseServerNameFromLink(lnk)
			}
			if cTag == "" {
				cTag = "proxy"
			}
			uniqueTag := cTag
			counter := 2
			for usedTags[uniqueTag] {
				uniqueTag = fmt.Sprintf("%s-%d", cTag, counter)
				counter++
			}
			usedTags[uniqueTag] = true
			candOut["tag"] = uniqueTag
			linkToTag[lnk] = uniqueTag
			candidates = append(candidates, candOut)
		}
	}

	if len(candidates) >= 2 {
		linkToTag[core.AutoServerLink] = core.OutboundAutoTag
	}

	return candidates, linkToTag
}

// switchSelectorTag issues a PUT /proxies/proxy-out request to sing-box Clash API
// to switch active outbound to targetTag with zero-downtime.
func (s *AppService) switchSelectorTag(ctx context.Context, addr, secret, targetTag string) error {
	payload, err := json.Marshal(map[string]string{"name": targetTag})
	if err != nil {
		return err
	}
	_, err = fetchClashWithBody(ctx, http.MethodPut, addr, "/proxies/"+core.OutboundSelectorTag, secret, bytes.NewReader(payload))
	return err
}

// SwitchServer performs zero-downtime hot-switching to the specified proxy server link
// via sing-box's Clash API selector without restarting TUN interface, dropping sockets,
// or experiencing 3-second downtime.
//
// If the VPN is not connected, the target node is WireGuard, or the node was not
// in the selector candidates, it reports fallbackRequired: true so the caller can
// cleanly fall back to RestartXray.
func (s *AppService) SwitchServer(link string) map[string]interface{} {
	trimmedLink := strings.TrimSpace(link)
	if trimmedLink == "" {
		return map[string]interface{}{
			"success":          false,
			"hotSwitched":      false,
			"fallbackRequired": false,
			"error":            "empty proxy link",
		}
	}

	s.acquireLifecycle()
	defer s.releaseLifecycle()

	if s.getVPNState() != VPNStateConnected {
		return map[string]interface{}{
			"success":          false,
			"hotSwitched":      false,
			"fallbackRequired": true,
			"error":            "vpn is not connected",
		}
	}

	s.vpn.stateMu.Lock()
	activeLink := s.vpn.activeServerLink
	secret := s.vpn.clashSecret
	targetTag, found := s.vpn.serverLinkToTag[trimmedLink]
	oldTag := s.vpn.serverLinkToTag[activeLink]
	s.vpn.stateMu.Unlock()

	// Already active on this exact server
	if activeLink == trimmedLink {
		return map[string]interface{}{
			"success":       true,
			"hotSwitched":   true,
			"alreadyActive": true,
		}
	}

	// If node is not found in selector mapping (e.g. WireGuard, or node added after startCore)
	if !found || targetTag == "" {
		return map[string]interface{}{
			"success":          false,
			"hotSwitched":      false,
			"fallbackRequired": true,
			"error":            "node is not in selector group",
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), clashRequestTimeout)
	defer cancel()

	clashAddr := s.clashAddress()

	if err := s.switchSelectorTag(ctx, clashAddr, secret, targetTag); err != nil {
		return map[string]interface{}{
			"success":          false,
			"hotSwitched":      false,
			"fallbackRequired": true,
			"error":            fmt.Sprintf("clash api selector switch failed: %v", err),
		}
	}

	// Update Windows Firewall Kill Switch if active (after core outbound switch succeeds)
	var settings core.Settings
	if err := json.Unmarshal([]byte(s.GetSettings()), &settings); err == nil && settings.KillSwitch {
		var ksHosts string
		if trimmedLink == core.AutoServerLink {
			autoCandidates, _ := s.buildCandidates(core.AutoServerLink, nil)
			ksHosts = killSwitchTargetHosts(core.AutoServerLink, nil, autoCandidates)
		} else {
			targetOutbound, err := core.ParseProxyLink(trimmedLink)
			if err != nil {
				// Rollback selector if parsing fails
				if oldTag != "" {
					if rbErr := s.switchSelectorTag(ctx, clashAddr, secret, oldTag); rbErr != nil {
						s.logWarn("vpn", "rollback selector to %q failed: %v", oldTag, rbErr)
					}
				}
				return map[string]interface{}{
					"success":          false,
					"hotSwitched":      false,
					"fallbackRequired": true,
					"error":            fmt.Sprintf("failed to parse target link for killswitch: %v", err),
				}
			}
			ksHosts, _ = core.ServerEndpoint(targetOutbound)
		}
		if err := s.enableKillSwitch(ksHosts); err != nil {
			// Rollback selector if firewall update fails
			if oldTag != "" {
				if rbErr := s.switchSelectorTag(ctx, clashAddr, secret, oldTag); rbErr != nil {
					s.logWarn("vpn", "rollback selector to %q failed: %v", oldTag, rbErr)
				}
			}
			return map[string]interface{}{
				"success":          false,
				"hotSwitched":      false,
				"fallbackRequired": true,
				"error":            fmt.Sprintf("failed to update killswitch firewall rule: %v", err),
			}
		}
	}

	// Hot-switch succeeded: update internal state
	s.vpn.stateMu.Lock()
	s.vpn.activeServerLink = trimmedLink
	s.vpn.stateMu.Unlock()

	// Sever any existing keep-alive connections on the previous outbound so all
	// traffic and IP checks immediately route through the new node.
	if _, err := fetchClash(ctx, http.MethodDelete, clashAddr, "/connections", secret); err != nil {
		s.logWarn("vpn", "close existing connections after switch failed: %v", err)
	}

	// Keep watchdog synchronized so it probes the newly active node
	s.vpn.watchdogMu.Lock()
	s.vpn.watchdogLink = trimmedLink
	s.watchdogEpoch++
	s.vpn.watchdogMu.Unlock()

	// Persist lastSelectedServer to state.json
	s.settings.fileMu.Lock()
	secrets := s.readSecretSettingsLocked()
	secrets["lastSelectedServer"] = trimmedLink
	if err := s.writeSecretSettingsLocked(secrets); err != nil {
		s.logWarn("vpn", "failed to persist lastSelectedServer: %v", err)
	}
	s.settings.fileMu.Unlock()

	// Update tray icon & tooltip with new server name
	srvName := parseServerNameFromLink(trimmedLink)
	s.setTrayConnected(true, srvName)

	// Flush local OS DNS cache
	if err := platform.Current().DNS().FlushCache(); err != nil {
		s.logWarn("dns", "flush cache after switch failed: %v", err)
	}

	// Notify frontend
	s.emitSafe("server-switched", map[string]interface{}{
		"link": trimmedLink,
		"name": srvName,
	})

	return map[string]interface{}{
		"success":     true,
		"hotSwitched": true,
	}
}

// GetAutoSelectedNode queries Clash API GET /proxies/auto-out to report which proxy node
// sing-box's urltest group has currently selected based on lowest latency.
func (s *AppService) GetAutoSelectedNode() map[string]interface{} {
	if s.getVPNState() != VPNStateConnected {
		return map[string]interface{}{
			"node":    "",
			"running": false,
			"isAuto":  false,
		}
	}

	clashAddr := s.clashAddress()
	s.vpn.stateMu.Lock()
	secret := s.vpn.clashSecret
	activeLink := s.vpn.activeServerLink
	s.vpn.stateMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), clashRequestTimeout)
	defer cancel()

	respBytes, err := fetchClash(ctx, http.MethodGet, clashAddr, "/proxies/"+core.OutboundAutoTag, secret)
	if err != nil {
		return map[string]interface{}{
			"node":    "",
			"running": true,
			"isAuto":  activeLink == core.AutoServerLink,
			"error":   err.Error(),
		}
	}

	var data struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Now  string `json:"now"`
	}
	if err := json.Unmarshal(respBytes, &data); err != nil {
		return map[string]interface{}{
			"node":    "",
			"running": true,
			"isAuto":  activeLink == core.AutoServerLink,
			"error":   err.Error(),
		}
	}

	return map[string]interface{}{
		"node":    data.Now,
		"running": true,
		"isAuto":  activeLink == core.AutoServerLink,
	}
}

func killSwitchTargetHosts(link string, outbound map[string]interface{}, candidates []map[string]interface{}) string {
	if link == core.AutoServerLink {
		seen := make(map[string]bool, len(candidates))
		var hosts []string
		for _, c := range candidates {
			host, _ := core.ServerEndpoint(c)
			host = strings.TrimSpace(host)
			if host != "" && !seen[host] {
				seen[host] = true
				hosts = append(hosts, host)
			}
		}
		return strings.Join(hosts, ",")
	}
	host, _ := core.ServerEndpoint(outbound)
	return host
}
