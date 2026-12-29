package service

import (
	"context"
	"time"

	"NeoBox/backend/platform"
)

func icmpEchoLatency(ctx context.Context, host string, timeout time.Duration) int {
	if ctx != nil {
		if ctx.Err() != nil {
			return -1
		}
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return -1
			}
			if remaining < timeout {
				timeout = remaining
			}
		}
	}

	p := platform.Current()
	if p == nil || p.Prober() == nil {
		return -1
	}

	if ctx == nil {
		return p.Prober().Ping(host, timeout)
	}

	ch := make(chan int, 1)
	go func() {
		ch <- p.Prober().Ping(host, timeout)
	}()

	select {
	case rtt := <-ch:
		return rtt
	case <-ctx.Done():
		return -1
	}
}
