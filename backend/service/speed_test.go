package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPingServer_ClashAPIFastPath(t *testing.T) {
	link := "vless://00000000-0000-0000-0000-000000000001@1.1.1.1:443?type=tcp#Node-1"
	tag := "Node-1"

	var receivedPath string
	var receivedAuth string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedPath = r.URL.Path
		receivedAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"delay": 35}`))
	}))
	defer srv.Close()

	addr := strings.TrimPrefix(srv.URL, "http://")
	s := &AppService{}
	s.setVPNState(VPNStateConnected)
	s.vpn.stateMu.Lock()
	s.vpn.clashAddr = addr
	s.vpn.clashSecret = "secret-xyz"
	s.vpn.serverLinkToTag = map[string]string{
		link: tag,
	}
	s.vpn.stateMu.Unlock()

	delay := s.PingServer(link)
	if delay != 35 {
		t.Errorf("PingServer delay = %d, want 35", delay)
	}

	if !strings.HasPrefix(receivedPath, "/proxies/"+tag+"/delay") {
		t.Errorf("receivedPath = %s, want prefix /proxies/%s/delay", receivedPath, tag)
	}
	if receivedAuth != "Bearer secret-xyz" {
		t.Errorf("receivedAuth = %s, want Bearer secret-xyz", receivedAuth)
	}
}

func TestPingServer_FallbackWhenDisconnected(t *testing.T) {
	s := &AppService{}
	s.setVPNState(VPNStateDisconnected)

	// An invalid link should cleanly return -1 without panicking
	delay := s.PingServer("invalid-link://test")
	if delay != -1 {
		t.Errorf("expected -1 for invalid link when disconnected, got %d", delay)
	}
}

func TestTestServerSpeed_NoServerSpecified(t *testing.T) {
	s := &AppService{}
	s.setVPNState(VPNStateDisconnected)

	res := s.TestServerSpeed("")
	if res.Success != false {
		t.Errorf("expected success: false, got %v", res)
	}
	if res.Error != "no server specified" {
		t.Errorf("expected 'no server specified', got %v", res.Error)
	}
}

func TestMeasureActiveConnectionSpeed_DirectServer(t *testing.T) {
	// 100 KB payload served through a local HTTP proxy endpoint so
	// measureSpeedWithProxy exercises the real proxy transport and Mbps calculation.
	payload := make([]byte, 100*1024)
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		_, _ = w.Write(payload)
	}))
	defer proxySrv.Close()

	s := &AppService{}
	ctx := context.Background()
	proxyAddr := strings.TrimPrefix(proxySrv.URL, "http://")

	mbps, err := s.measureSpeedWithProxy(ctx, proxyAddr, "http://speedtest.invalid/100kb", int64(len(payload)))
	if err != nil {
		t.Fatalf("measureSpeedWithProxy failed: %v", err)
	}
	if mbps <= 0 {
		t.Fatalf("expected positive Mbps measurement, got %f", mbps)
	}

	res := s.TestServerSpeed("invalid-link://test")
	if res.Success != false {
		t.Errorf("expected success: false for invalid link, got %v", res)
	}
}

func TestTestServerSpeed_AutoModeDisconnected(t *testing.T) {
	s := &AppService{}
	s.setVPNState(VPNStateDisconnected)

	res := s.TestServerSpeed("neobox://auto")
	if res.Success != false {
		t.Errorf("expected success: false for auto mode when disconnected, got %v", res)
	}
	if res.Error != "speed test in auto mode requires an active connection" {
		t.Errorf("expected 'speed test in auto mode requires an active connection', got %v", res.Error)
	}
}

func TestServerSpeedPayload_JSON(t *testing.T) {
	p := ServerSpeedPayload{
		Success: true,
		Mbps:    45.6,
		Speed:   45.6,
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	expected := `{"success":true,"mbps":45.6,"speed":45.6}`
	if string(data) != expected {
		t.Errorf("got %s, want %s", string(data), expected)
	}

	pErr := ServerSpeedPayload{
		Success: false,
		Error:   "speed test failed",
	}
	dataErr, err := json.Marshal(pErr)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	expectedErr := `{"success":false,"error":"speed test failed"}`
	if string(dataErr) != expectedErr {
		t.Errorf("got %s, want %s", string(dataErr), expectedErr)
	}
}

func TestStreamTraffic_UsesClashAddr(t *testing.T) {
	var receivedPath string
	gotSample := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"up": 100, "down": 200}` + "\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-gotSample:
		default:
			close(gotSample)
		}
		<-ctx.Done()
	}))
	defer srv.Close()

	s := &AppService{}
	s.vpn.stateMu.Lock()
	s.vpn.clashAddr = strings.TrimPrefix(srv.URL, "http://")
	s.vpn.stateMu.Unlock()

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.streamTraffic(ctx)
	}()

	<-gotSample
	cancel()
	<-errCh

	if receivedPath != "/traffic" {
		t.Errorf("expected request to /traffic on clashAddr, got %q", receivedPath)
	}
}
