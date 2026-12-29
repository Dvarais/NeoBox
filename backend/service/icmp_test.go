//go:build windows

package service

import (
	"context"
	"testing"
	"time"
)

// Loopback answers ICMP without leaving the machine, so this stays offline and
// deterministic while still exercising the real iphlpapi call — the part where
// a wrong struct layout or byte order would show up.
func TestICMPEchoLoopback(t *testing.T) {
	rtt := icmpEchoLatency(context.Background(), "127.0.0.1", 2*time.Second)
	if rtt < 0 {
		t.Fatalf("icmpEchoLatency(127.0.0.1) = %d, want a round-trip time", rtt)
	}
	if rtt > 1000 {
		t.Errorf("loopback round trip of %d ms is implausible", rtt)
	}
}

// A host that cannot answer must report "unknown" rather than a made-up time.
func TestICMPEchoUnreachable(t *testing.T) {
	// 240.0.0.0/4 is reserved and has no route anywhere, so the call fails
	// outright. Documentation ranges are a poorer choice than they look: a
	// router on the path may answer for them, which it did while this was
	// being written.
	if rtt := icmpEchoLatency(context.Background(), "240.0.0.1", 500*time.Millisecond); rtt != -1 {
		t.Errorf("icmpEchoLatency(unreachable) = %d, want -1", rtt)
	}
}

func TestICMPEchoLatencyContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)

	start := time.Now()
	rtt := icmpEchoLatency(ctx, "240.0.0.1", 5*time.Second)
	elapsed := time.Since(start)

	if rtt != -1 {
		t.Fatalf("icmpEchoLatency with cancelled ctx = %d, want -1", rtt)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("icmpEchoLatency blocked %v after context cancellation, expected prompt abort", elapsed)
	}
}

// PingServer uses an honest HTTP 204 end-to-end check through the proxy protocol.
// A dead node — whether TCP or UDP — must return -1 instead of a false-positive ping.
func TestPingServer_DeadNodesReturnMinusOne(t *testing.T) {
	s := &AppService{}

	// Dead UDP-only WireGuard peer without a listening server: must return -1
	wireguardLink := "wireguard://cHJpdmF0ZS1rZXktZm9yLXRoZS1uZW9ib3gtdGVzdHM=@127.0.0.1:51820" +
		"?address=172.16.0.2&publickey=cHVibGljLWtleS1mb3ItdGhlLW5lb2JveC10ZXN0cw%3D%3D#local"
	if rtt := s.PingServer(wireguardLink); rtt != -1 {
		t.Errorf("PingServer(unreachable wireguard) = %d, want -1", rtt)
	}

	// Dead TCP protocol with closed port: must return -1
	vlessLink := "vless://11111111-2222-3333-4444-555555555555@127.0.0.1:1#dead"
	if rtt := s.PingServer(vlessLink); rtt != -1 {
		t.Errorf("PingServer(closed tcp port) = %d, want -1", rtt)
	}

	// Invalid link: must return -1
	if rtt := s.PingServer("not-a-link"); rtt != -1 {
		t.Errorf("PingServer(invalid) = %d, want -1", rtt)
	}
}
