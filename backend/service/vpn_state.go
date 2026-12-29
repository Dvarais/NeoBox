package service

// VPNState represents the lifecycle phase of the VPN connection.
type VPNState int32

const (
	VPNStateDisconnected VPNState = iota
	VPNStateConnecting
	VPNStateConnected
	VPNStateDisconnecting
	VPNStateReconnecting
)

// String returns human-readable representation of VPNState.
func (s VPNState) String() string {
	switch s {
	case VPNStateDisconnected:
		return "disconnected"
	case VPNStateConnecting:
		return "connecting"
	case VPNStateConnected:
		return "connected"
	case VPNStateDisconnecting:
		return "disconnecting"
	case VPNStateReconnecting:
		return "reconnecting"
	default:
		return "unknown"
	}
}

func (s *AppService) getVPNState() VPNState {
	return VPNState(s.vpn.vpnState.Load())
}

func (s *AppService) setVPNState(st VPNState) {
	s.vpn.vpnState.Store(int32(st))
}

func (s *AppService) casVPNState(expected, next VPNState) bool {
	return s.vpn.vpnState.CompareAndSwap(int32(expected), int32(next))
}

func (s *AppService) isVPNConnected() bool {
	return s.getVPNState() == VPNStateConnected
}
