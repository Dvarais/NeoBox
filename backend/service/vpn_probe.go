package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"NeoBox/backend/core"
)

// VPN latency and throughput probes (Clash API fast-path and ephemeral core fallback).

// PingServer measures genuine round-trip latency to a proxy node by testing
// end-to-end HTTP 204 connectivity through the proxy protocol.
// When the VPN is connected, it uses the fast-path Clash API /proxies/{tag}/delay
// on the running core with zero CPU/RAM overhead; otherwise it falls back to
// the standalone ephemeral core with worker pool concurrency limiting.
func (s *AppService) PingServer(link string) int {
	trimmed := strings.TrimSpace(link)
	if trimmed == "" {
		return -1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	// Fast path: if VPN is connected and node tag is registered in the Clash API selector
	if s.getVPNState() == VPNStateConnected {
		clashAddr := s.clashAddress()
		s.vpn.stateMu.Lock()
		secret := s.vpn.clashSecret
		targetTag, found := s.vpn.serverLinkToTag[trimmed]
		s.vpn.stateMu.Unlock()

		if found && targetTag != "" {
			path := fmt.Sprintf("/proxies/%s/delay?url=%s&timeout=3500", url.PathEscape(targetTag), url.QueryEscape(core.DefaultDelayTestURL))
			respBytes, err := fetchClash(ctx, http.MethodGet, clashAddr, path, secret)
			if err == nil {
				var result struct {
					Delay int `json:"delay"`
				}
				if json.Unmarshal(respBytes, &result) == nil && result.Delay > 0 {
					return result.Delay
				}
			}
			// When registered in the running core's selector and Clash API returned error or timeout,
			// the node is genuinely unreachable. Avoid spinning up an ephemeral instance with the remaining context.
			return -1
		}
	}

	// Fallback path: standalone ephemeral sing-box instance with semaphore rate-limiting
	delay, err := core.MeasureProxyDelay(ctx, trimmed, "")
	if err == nil && delay >= 0 {
		return delay
	}
	return -1
}

// measureActiveConnectionSpeed downloads the speedtest payload through the currently active VPN tunnel
// via local HTTP proxy (127.0.0.1:10808) with zero extra process overhead.
func (s *AppService) measureActiveConnectionSpeed(ctx context.Context, testURL string, byteCount int64) (float64, error) {
	return s.measureSpeedWithProxy(ctx, core.ProxyListenAddr, testURL, byteCount)
}

func (s *AppService) measureSpeedWithProxy(ctx context.Context, proxyAddr, testURL string, byteCount int64) (float64, error) {
	if testURL == "" {
		testURL = core.DefaultSpeedTestURL
	}
	proxyURL, err := url.Parse("http://" + proxyAddr)
	if err != nil {
		return 0, err
	}

	transport := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		DisableKeepAlives: true,
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   20 * time.Second,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", core.GetRandomUserAgent())

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return 0, fmt.Errorf("speedtest endpoint returned HTTP %d", resp.StatusCode)
	}

	var src io.Reader = resp.Body
	if byteCount > 0 {
		src = io.LimitReader(resp.Body, byteCount)
	}
	totalRead, err := io.Copy(io.Discard, src)
	if err != nil {
		return 0, err
	}

	elapsed := time.Since(start)
	if totalRead == 0 {
		return 0, fmt.Errorf("no bytes transferred during speedtest")
	}
	if elapsed < 10*time.Millisecond {
		elapsed = 10 * time.Millisecond
	}

	mbps := (float64(totalRead) * 8.0) / (elapsed.Seconds() * 1_000_000.0)
	return mbps, nil
}

// ServerSpeedPayload represents the typed Wails response for TestServerSpeed,
// matching frontend ServerSpeedResult in frontend/modules/api.ts.
type ServerSpeedPayload struct {
	Success bool    `json:"success"`
	Mbps    float64 `json:"mbps,omitempty"`
	Speed   float64 `json:"speed,omitempty"`
	Error   string  `json:"error,omitempty"`
}

// TestServerSpeed tests the effective downstream throughput in Mbps of a proxy server.
// If the VPN is active and testing the current server, it downloads through the live tunnel.
// Otherwise, it spins up an ephemeral core instance to measure throughput before connecting.
func (s *AppService) TestServerSpeed(link string) ServerSpeedPayload {
	trimmedLink := strings.TrimSpace(link)
	if trimmedLink == "" {
		s.vpn.stateMu.Lock()
		trimmedLink = s.vpn.activeServerLink
		s.vpn.stateMu.Unlock()
	}
	if trimmedLink == "" {
		return ServerSpeedPayload{
			Success: false,
			Error:   "no server specified",
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	s.vpn.stateMu.Lock()
	activeLink := s.vpn.activeServerLink
	s.vpn.stateMu.Unlock()
	vpnConnected := s.getVPNState() == VPNStateConnected

	if trimmedLink == core.AutoServerLink && !vpnConnected {
		return ServerSpeedPayload{
			Success: false,
			Error:   "speed test in auto mode requires an active connection",
		}
	}

	var mbps float64
	var err error

	// If VPN is connected and testing the currently active server (or in Auto mode)
	if vpnConnected && (trimmedLink == activeLink || trimmedLink == core.AutoServerLink) {
		mbps, err = s.measureActiveConnectionSpeed(ctx, "", 5_000_000)
	} else {
		// Testing a disconnected or non-active server
		mbps, err = core.MeasureProxySpeed(ctx, trimmedLink, "", 5_000_000)
	}

	if err != nil {
		return ServerSpeedPayload{
			Success: false,
			Error:   err.Error(),
		}
	}

	roundedMbps := math.Round(mbps*10) / 10
	return ServerSpeedPayload{
		Success: true,
		Mbps:    roundedMbps,
		Speed:   roundedMbps,
	}
}
