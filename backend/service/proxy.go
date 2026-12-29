package service

import (
	"NeoBox/backend/core"
	"NeoBox/backend/platform"
)

const systemProxyAddr = core.ProxyListenAddr

func (s *AppService) loadProxyBackup() {
	if p := platform.Current(); p != nil && p.Proxy() != nil {
		p.Proxy().SetUserDataDir(s.userDataDir)
	}
}

func (s *AppService) setSystemProxy(enable bool) {
	p := platform.Current()
	if p == nil || p.Proxy() == nil {
		return
	}
	if s.userDataDir != "" {
		p.Proxy().SetUserDataDir(s.userDataDir)
	}
	if enable {
		if err := p.Proxy().SetSystemProxy(systemProxyAddr); err != nil {
			s.logWarn("proxy", "SetSystemProxy failed: %v", err)
		}
		return
	}
	if err := p.Proxy().RestoreSystemProxy(); err != nil {
		s.logWarn("proxy", "RestoreSystemProxy failed: %v", err)
	}
}
