//go:build windows

package security

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// A block-all rule with no exception for the VPN server cuts the tunnel itself,
// which leaves nothing running that could take the rule back down. Refusing to
// arm is the only safe outcome, so these inputs must all be rejected.
func TestResolveKillSwitchHostRejectsUnusableAddresses(t *testing.T) {
	for _, host := range []string{"", "127.0.0.1", "localhost"} {
		t.Run("host="+host, func(t *testing.T) {
			ips, err := resolveKillSwitchHost(host)
			if err == nil {
				t.Errorf("expected %q to be rejected, got %v", host, ips)
			}
			if ips != nil {
				t.Errorf("no addresses should be returned on rejection, got %v", ips)
			}
		})
	}
}

func TestResolveKillSwitchHostAcceptsLiteralIPs(t *testing.T) {
	tests := []struct {
		name string
		host string
	}{
		{"IPv4", "203.0.113.10"},
		{"IPv6", "2001:db8::1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ips, err := resolveKillSwitchHost(tc.host)
			if err != nil {
				t.Fatalf("resolveKillSwitchHost(%q) failed: %v", tc.host, err)
			}
			if len(ips) != 1 || !ips[0].Equal(net.ParseIP(tc.host)) {
				t.Errorf("got %v, want a single address equal to %s", ips, tc.host)
			}
		})
	}
}

// With FakeDNS on, resolution inside this process is answered by the tunnel and
// returns a synthetic 198.18.x.x address. Allow-listing that would omit the real
// server, so the block-all rule would cut the very tunnel it protects.
//
// This is not hypothetical: it is what an earlier version of this test hit on a
// developer machine with FakeDNS active, where even a reserved .invalid name
// resolved successfully.
func TestFakeIPAddressesAreNotUsableExceptions(t *testing.T) {
	for _, addr := range []string{"198.18.0.1", "198.18.2.131", "198.19.255.254"} {
		if isRoutableServerIP(net.ParseIP(addr)) {
			t.Errorf("%s is inside the fake-IP range and must not be used as a firewall exception", addr)
		}
	}

	for _, addr := range []string{"203.0.113.10", "8.8.8.8", "2001:db8::1"} {
		if !isRoutableServerIP(net.ParseIP(addr)) {
			t.Errorf("%s is a real address and must be usable as a firewall exception", addr)
		}
	}
}

func TestUnroutableAddressesAreRejected(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "0.0.0.0", "224.0.0.1", "::1", "::"} {
		if isRoutableServerIP(net.ParseIP(addr)) {
			t.Errorf("%s must not be usable as a firewall exception", addr)
		}
	}
}

// The same guard must apply to a literal address, not only to a resolved name,
// so there is no path that installs a rule for an unusable exception.
func TestResolveKillSwitchHostRejectsFakeIPLiteral(t *testing.T) {
	ips, err := resolveKillSwitchHost("198.18.2.131")
	if err == nil {
		t.Fatalf("expected a literal fake IP to be rejected, got %v", ips)
	}
	if !strings.Contains(err.Error(), "kill switch") {
		t.Errorf("the error should explain that the kill switch was not armed, got: %v", err)
	}
}

// Cleanup must cover the legacy rule names too, otherwise users upgrading from
// an older build keep a block-all rule nobody removes.
func TestKillSwitchRuleNamesCoverLegacyRules(t *testing.T) {
	required := []string{
		"NeoBox-KillSwitch",
		"NeoBox-KillSwitch-LAN",
		"NeoBox-KillSwitch-Allow",
		"NeoBox-KillSwitch-IPv6",
		"NeoBox-KillSwitch-LANv6",
	}

	for _, want := range required {
		found := false
		for _, got := range killSwitchRuleNames {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("rule %q is never cleaned up", want)
		}
	}
}

// runNetsh must surface the failure rather than swallow it — that swallowing is
// what let a Kill Switch report success while nothing was blocking traffic.
func TestRunNetshReportsFailure(t *testing.T) {
	err := runNetsh("advfirewall", "firewall", "show", "rule", "name=NeoBox-Definitely-No-Such-Rule")
	if err == nil {
		t.Fatal("expected an error for a rule that does not exist")
	}
	if !strings.Contains(err.Error(), "netsh") {
		t.Errorf("the error should name the failing command, got: %v", err)
	}
}

// Список разрешённых адресов Kill Switch.
//
// Проверять его отдельно приходится потому, что netsh разбирает remoteip
// целиком: одна запись, которую он не принял, отменяет всё правило, а следом —
// и подключение. Пользователь при этом видит только «Не удалось включить Kill
// Switch», без указания на виновный адрес.
//
// Так и случилось с ::1: netsh отвергает адрес IPv6-петли в remoteip в любой
// записи, и Kill Switch не включался вообще ни у кого.
func TestKillSwitchLANListIsWellFormed(t *testing.T) {
	entries := strings.Split(killSwitchLANRemoteIPs, ",")
	if len(entries) == 0 {
		t.Fatal("список разрешённых адресов пуст")
	}

	for _, entry := range entries {
		if entry != strings.TrimSpace(entry) {
			t.Errorf("%q содержит пробелы — netsh разбирает список по запятым без обрезки", entry)
		}
		if strings.Contains(entry, "/") {
			if _, err := netip.ParsePrefix(entry); err != nil {
				t.Errorf("%q не разбирается как подсеть: %v", entry, err)
			}
			continue
		}
		if _, err := netip.ParseAddr(entry); err != nil {
			t.Errorf("%q не разбирается как адрес: %v", entry, err)
		}
	}
}

// netsh не принимает адрес IPv6-петли в remoteip ни в каком виде: ::1, ::1/128,
// 0:0:0:0:0:0:0:1, диапазон ::1-::1 — на всё «Указан недопустимый IP-адрес».
// Потери от его отсутствия нет: трафик петли брандмауэр Windows не фильтрует.
func TestKillSwitchLANListHasNoIPv6Loopback(t *testing.T) {
	for _, entry := range strings.Split(killSwitchLANRemoteIPs, ",") {
		addr := entry
		if i := strings.Index(addr, "/"); i >= 0 {
			addr = addr[:i]
		}
		parsed, err := netip.ParseAddr(addr)
		if err != nil {
			continue // подсети проверяет тест выше
		}
		if parsed.Is6() && parsed.IsLoopback() {
			t.Errorf("%q — адрес IPv6-петли; netsh отвергнет его и правило не создастся", entry)
		}
	}
}

// Канальные адреса занимают fe80::/10 (fe80–febf). Более узкая маска,
// стоявшая здесь раньше, оставляла часть из них без разрешения.
func TestKillSwitchLANListCoversLinkLocalAndULA(t *testing.T) {
	// Представители диапазонов, которые правило обязано покрывать.
	musts := map[string]string{
		"канальный IPv6 вне fe80:":  "feb0::1",
		"уникальный локальный IPv6": "fd12:3456::1",
		"частная сеть 10/8":         "10.1.2.3",
		"частная сеть 192.168/16":   "192.168.1.1",
		"частная сеть 172.16/12":    "172.20.0.1",
	}

	var prefixes []netip.Prefix
	for _, entry := range strings.Split(killSwitchLANRemoteIPs, ",") {
		if p, err := netip.ParsePrefix(entry); err == nil {
			prefixes = append(prefixes, p)
		}
	}

	for name, sample := range musts {
		addr := netip.MustParseAddr(sample)
		covered := false
		for _, p := range prefixes {
			if p.Contains(addr) {
				covered = true
				break
			}
		}
		if !covered {
			t.Errorf("%s (%s) не покрыт разрешающим правилом — такая сеть окажется отрезанной", name, sample)
		}
	}
}

func TestKillSwitchPolicyRegex(t *testing.T) {
	samples := []struct {
		input string
	}{
		{"Firewall Policy                       BlockInbound,AllowOutbound"},
		{"Политика брандмауэра                  BlockInbound,AllowOutbound"},
		{"Firewall Policy                       BlockInbound,BlockOutbound"},
		{"firewall policy blockinbound , allowoutbound"},
		{"AllowInbound,AllowOutbound"},
	}

	for _, tc := range samples {
		match := policyRegex.FindString(tc.input)
		if match == "" {
			t.Errorf("failed to extract policy from %q", tc.input)
		}
	}
}

func TestKillSwitchRuleNamesIncludeAppAndTUN(t *testing.T) {
	required := []string{"NeoBox-KillSwitch-App", "NeoBox-KillSwitch-TUN"}
	for _, req := range required {
		found := false
		for _, name := range killSwitchRuleNames {
			if name == req {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected killSwitchRuleNames to include %s", req)
		}
	}
}

func TestWFPAbortsWhenPermitAppOrServerFilterFails(t *testing.T) {
	makeFakeDrv := func(aborted, committed *bool, appErr, ip4Err error) wfpDriver {
		return wfpDriver{
			openEngine:  func(*fwpmSession0) (uintptr, error) { return 42, nil },
			closeEngine: func(uintptr) error { return nil },
			beginTxn:    func(uintptr) error { return nil },
			commitTxn:   func(uintptr) error { *committed = true; return nil },
			abortTxn:    func(uintptr) { *aborted = true },
			addProvider: func(uintptr, *fwpmProvider0) error { return nil },
			addSublayer: func(uintptr, *fwpmSublayer0) error { return nil },
			addFilter:   func(uintptr, *fwpmFilter0) error { return nil },
			permitApp: func(uintptr, windows.GUID, windows.GUID, uint8, string) error {
				return appErr
			},
			permitServerIP4: func(uintptr, windows.GUID, windows.GUID, uint8, net.IP) error {
				return ip4Err
			},
			permitServerIP6: func(uintptr, windows.GUID, windows.GUID, uint8, net.IP) error {
				return nil
			},
			executablePath: func() (string, error) { return `C:\NeoBox.exe`, nil },
		}
	}

	t.Cleanup(func() {
		wfpMu.Lock()
		activeWFPEngine = 0
		wfpMu.Unlock()
	})

	t.Run("permitApp error aborts transaction", func(t *testing.T) {
		var aborted, committed bool
		drv := makeFakeDrv(&aborted, &committed, errors.New("app filter failed"), nil)
		err := enableWFPKillSwitchWithDriver(drv, []net.IP{net.ParseIP("1.1.1.1")}, "")
		if err == nil {
			t.Fatal("expected error when permitApp fails, got nil")
		}
		if !aborted || committed {
			t.Fatalf("expected abort without commit, got aborted=%v committed=%v", aborted, committed)
		}
	})

	t.Run("permitServerIP4 error aborts transaction", func(t *testing.T) {
		var aborted, committed bool
		drv := makeFakeDrv(&aborted, &committed, nil, errors.New("ip4 filter failed"))
		err := enableWFPKillSwitchWithDriver(drv, []net.IP{net.ParseIP("1.1.1.1")}, "")
		if err == nil {
			t.Fatal("expected error when permitServerIP4 fails, got nil")
		}
		if !aborted || committed {
			t.Fatalf("expected abort without commit, got aborted=%v committed=%v", aborted, committed)
		}
	})
}

func TestWFPPermitsIPv6ServerWithByteArray16(t *testing.T) {
	t.Cleanup(func() {
		wfpMu.Lock()
		activeWFPEngine = 0
		wfpMu.Unlock()
	})

	var addedFilters []fwpmFilter0
	var ip6Captured []net.IP
	drv := wfpDriver{
		openEngine:      func(*fwpmSession0) (uintptr, error) { return 42, nil },
		closeEngine:     func(uintptr) error { return nil },
		beginTxn:        func(uintptr) error { return nil },
		commitTxn:       func(uintptr) error { return nil },
		abortTxn:        func(uintptr) {},
		addProvider:     func(uintptr, *fwpmProvider0) error { return nil },
		addSublayer:     func(uintptr, *fwpmSublayer0) error { return nil },
		addFilter:       func(_ uintptr, f *fwpmFilter0) error { addedFilters = append(addedFilters, *f); return nil },
		permitApp:       func(uintptr, windows.GUID, windows.GUID, uint8, string) error { return nil },
		permitServerIP4: func(uintptr, windows.GUID, windows.GUID, uint8, net.IP) error { return nil },
		permitServerIP6: func(engine uintptr, provider, sublayer windows.GUID, weight uint8, ip16 net.IP) error {
			ip6Captured = append(ip6Captured, ip16)
			return addPermitServerIP6FilterWith(func(_ uintptr, f *fwpmFilter0) error {
				addedFilters = append(addedFilters, *f)
				return nil
			}, engine, provider, sublayer, weight, ip16)
		},
		executablePath: func() (string, error) { return `C:\NeoBox.exe`, nil },
	}

	target := net.ParseIP("2001:db8::1")
	if err := enableWFPKillSwitchWithDriver(drv, []net.IP{target}, ""); err != nil {
		t.Fatalf("enableWFPKillSwitchWithDriver failed: %v", err)
	}
	if len(ip6Captured) != 1 || !ip6Captured[0].Equal(target) {
		t.Fatalf("expected permitServerIP6 to be called for %s, got %v", target, ip6Captured)
	}

	foundIP6Filter := false
	for _, f := range addedFilters {
		if f.layerKey == layerALEAuthConnectV6 && f.action.actionType == fwpActionPermit && f.numFilterConditions == 1 {
			if f.filterCondition != nil && f.filterCondition.fieldKey == condRemoteAddress && f.filterCondition.conditionValue.valType == fwpByteArray16Type {
				foundIP6Filter = true
			}
		}
	}
	if !foundIP6Filter {
		t.Fatal("expected FWP_BYTE_ARRAY16_TYPE permit filter on layerALEAuthConnectV6")
	}
}

func TestBuildTunFirewallRuleCmd_NoCommandInterpolation(t *testing.T) {
	malicious := "tun0'; Start-Process calc.exe; '"
	cmd := buildTunFirewallRuleCmd(context.Background(), malicious)
	joinedArgs := strings.Join(cmd.Args, " ")
	if strings.Contains(joinedArgs, "Start-Process") || strings.Contains(joinedArgs, malicious) {
		t.Fatalf("tunName was interpolated into PowerShell command args: %s", joinedArgs)
	}
	foundEnv := false
	for _, e := range cmd.Env {
		if e == "NEOBOX_TUN_ALIAS="+malicious {
			foundEnv = true
			break
		}
	}
	if !foundEnv {
		t.Fatalf("expected NEOBOX_TUN_ALIAS env var to carry tunName, got env=%v", cmd.Env)
	}
}

func TestWFPCanonicalGUIDsAndWeightType(t *testing.T) {
	wantGUIDs := map[string]windows.GUID{
		"layerALEAuthConnectV4": {Data1: 0xc38d57d1, Data2: 0x05a7, Data3: 0x4c33, Data4: [8]byte{0x90, 0x4f, 0x7f, 0xbc, 0xee, 0xe6, 0x0e, 0x82}},
		"layerALEAuthConnectV6": {Data1: 0x4a72393b, Data2: 0x319f, Data3: 0x44bc, Data4: [8]byte{0x84, 0xc3, 0xba, 0x54, 0xdc, 0xb3, 0xb6, 0xb4}},
		"layerALEAuthRecvV4":    {Data1: 0xe1cd9fe7, Data2: 0xf4b5, Data3: 0x4273, Data4: [8]byte{0x96, 0xc0, 0x59, 0x2e, 0x48, 0x7b, 0x86, 0x50}},
		"layerALEAuthRecvV6":    {Data1: 0xa3b42c97, Data2: 0x9f04, Data3: 0x4672, Data4: [8]byte{0xb8, 0x7e, 0xce, 0xe9, 0xc4, 0x83, 0x25, 0x7f}},
		"condALEAppID":          {Data1: 0xd78e1e87, Data2: 0x8644, Data3: 0x4ea5, Data4: [8]byte{0x94, 0x37, 0xd8, 0x09, 0xec, 0xef, 0xc9, 0x71}},
		"condRemoteAddress":     {Data1: 0xb235ae9a, Data2: 0x1d64, Data3: 0x49b8, Data4: [8]byte{0xa4, 0x4c, 0x5f, 0xf3, 0xd9, 0x09, 0x50, 0x45}},
		"condLocalInterface":    {Data1: 0x4cd62a49, Data2: 0x59c3, Data3: 0x4969, Data4: [8]byte{0xb7, 0xf3, 0xbd, 0xa5, 0xd3, 0x28, 0x90, 0xa4}},
		"condFlags":             {Data1: 0x632ce23b, Data2: 0x5167, Data3: 0x435c, Data4: [8]byte{0x86, 0xd7, 0xe9, 0x03, 0x68, 0x4a, 0xa8, 0x0c}},
	}
	gotGUIDs := map[string]windows.GUID{
		"layerALEAuthConnectV4": layerALEAuthConnectV4,
		"layerALEAuthConnectV6": layerALEAuthConnectV6,
		"layerALEAuthRecvV4":    layerALEAuthRecvV4,
		"layerALEAuthRecvV6":    layerALEAuthRecvV6,
		"condALEAppID":          condALEAppID,
		"condRemoteAddress":     condRemoteAddress,
		"condLocalInterface":    condLocalInterface,
		"condFlags":             condFlags,
	}
	for name, want := range wantGUIDs {
		if got := gotGUIDs[name]; got != want {
			t.Errorf("%s GUID mismatch:\n got: %+v\nwant: %+v", name, got, want)
		}
	}

	if fwpUint8 != 1 {
		t.Fatalf("fwpUint8 = %d, want 1 (FWP_UINT8)", fwpUint8)
	}

	var filters []fwpmFilter0
	collect := func(_ uintptr, f *fwpmFilter0) error {
		filters = append(filters, *f)
		return nil
	}
	prov, _ := windows.GenerateGUID()
	sub, _ := windows.GenerateGUID()

	if err := addPermitLoopbackWith(collect, 1, prov, sub, 15); err != nil {
		t.Fatal(err)
	}
	if err := addPermitServerIP6FilterWith(collect, 1, prov, sub, 13, net.ParseIP("2001:db8::1")); err != nil {
		t.Fatal(err)
	}
	if err := addPermitTunFilterWith(collect, 1, prov, sub, 12, 99); err != nil {
		t.Fatal(err)
	}
	if err := addBlockAllFilterWith(collect, 1, prov, sub); err != nil {
		t.Fatal(err)
	}
	if len(filters) == 0 {
		t.Fatal("expected filters to be collected")
	}
	for i, f := range filters {
		if f.weight.valType != fwpUint8 {
			t.Errorf("filter[%d].weight.valType = %d, want fwpUint8 (%d)", i, f.weight.valType, fwpUint8)
		}
	}
}

func TestWFPRearmIsAtomicAndIncludesLAN(t *testing.T) {
	wfpMu.Lock()
	activeWFPEngine = 100
	wfpMu.Unlock()
	t.Cleanup(func() {
		wfpMu.Lock()
		activeWFPEngine = 0
		wfpMu.Unlock()
	})

	var events []string
	var addedFilters []fwpmFilter0
	drv := wfpDriver{
		openEngine: func(*fwpmSession0) (uintptr, error) {
			events = append(events, "open:200")
			return 200, nil
		},
		closeEngine: func(eng uintptr) error {
			events = append(events, "close:"+string(rune('0'+eng/100))+"00")
			return nil
		},
		beginTxn:  func(uintptr) error { return nil },
		commitTxn: func(uintptr) error { events = append(events, "commit:200"); return nil },
		abortTxn:  func(uintptr) { events = append(events, "abort") },
		addProvider: func(uintptr, *fwpmProvider0) error { return nil },
		addSublayer: func(uintptr, *fwpmSublayer0) error { return nil },
		addFilter: func(_ uintptr, f *fwpmFilter0) error {
			addedFilters = append(addedFilters, *f)
			return nil
		},
		permitApp:       func(uintptr, windows.GUID, windows.GUID, uint8, string) error { return nil },
		permitServerIP4: func(uintptr, windows.GUID, windows.GUID, uint8, net.IP) error { return nil },
		permitServerIP6: func(uintptr, windows.GUID, windows.GUID, uint8, net.IP) error { return nil },
		executablePath:  func() (string, error) { return `C:\NeoBox.exe`, nil },
	}

	if err := enableWFPKillSwitchWithDriver(drv, []net.IP{net.ParseIP("1.1.1.1")}, ""); err != nil {
		t.Fatalf("enableWFPKillSwitchWithDriver failed: %v", err)
	}

	// Must commit 200 BEFORE closing 100
	commitIdx, closeIdx := -1, -1
	for i, ev := range events {
		if ev == "commit:200" {
			commitIdx = i
		}
		if ev == "close:100" {
			closeIdx = i
		}
	}
	if commitIdx == -1 || closeIdx == -1 || closeIdx < commitIdx {
		t.Fatalf("expected commit:200 before close:100, got events: %v", events)
	}

	// Must include LAN V4 and V6 mask permit filters
	var v4Masks, v6Masks int
	for _, f := range addedFilters {
		if f.action.actionType == fwpActionPermit && f.numFilterConditions == 1 && f.filterCondition != nil {
			switch f.filterCondition.conditionValue.valType {
			case fwpV4AddrMask:
				v4Masks++
			case fwpV6AddrMask:
				v6Masks++
			}
		}
	}
	if v4Masks < 3 || v6Masks < 2 {
		t.Fatalf("expected WFP LAN permit filters (v4>=3, v6>=2), got v4=%d v6=%d", v4Masks, v6Masks)
	}

	// If commit fails, old engine (200) must remain active and not be closed
	events = nil
	drvFail := drv
	drvFail.openEngine = func(*fwpmSession0) (uintptr, error) { return 300, nil }
	drvFail.closeEngine = func(eng uintptr) error {
		if eng == 200 {
			t.Fatalf("old engine 200 must NOT be closed when new commit fails")
		}
		return nil
	}
	drvFail.commitTxn = func(uintptr) error { return errors.New("commit failed") }
	if err := enableWFPKillSwitchWithDriver(drvFail, []net.IP{net.ParseIP("1.1.1.1")}, ""); err == nil {
		t.Fatal("expected error when commit fails")
	}
	wfpMu.Lock()
	cur := activeWFPEngine
	wfpMu.Unlock()
	if cur != 200 {
		t.Fatalf("expected activeWFPEngine to remain 200 after failed re-arm, got %d", cur)
	}
}

func TestSavePoliciesDoesNotOverwriteBaseline(t *testing.T) {
	savedPoliciesMu.Lock()
	orig := savedPolicies
	savedPolicies = map[string]string{"publicprofile": "blockinbound,allowoutbound"}
	savedPoliciesMu.Unlock()
	t.Cleanup(func() {
		savedPoliciesMu.Lock()
		savedPolicies = orig
		savedPoliciesMu.Unlock()
	})

	saveCurrentFirewallPoliciesWith(
		func() bool { return false },
		func(profile string) (string, error) { return "blockinbound,blockoutbound", nil },
	)

	savedPoliciesMu.Lock()
	got := savedPolicies["publicprofile"]
	savedPoliciesMu.Unlock()
	if got != "blockinbound,allowoutbound" {
		t.Fatalf("savedPolicies overwritten to %q, expected preserved baseline", got)
	}

	// Also when savedPolicies is empty but killswitch rules/blockoutbound already active, must NOT save blockoutbound
	savedPoliciesMu.Lock()
	savedPolicies = make(map[string]string)
	savedPoliciesMu.Unlock()

	saveCurrentFirewallPoliciesWith(
		func() bool { return true },
		func(profile string) (string, error) { return "blockinbound,blockoutbound", nil },
	)

	savedPoliciesMu.Lock()
	n := len(savedPolicies)
	savedPoliciesMu.Unlock()
	if n != 0 {
		t.Fatalf("expected savedPolicies to stay empty when rules already present, got %v", savedPolicies)
	}
}

func TestDisableKillSwitchPropagatesRestoreErrorAndDetectsStuckBlockOutbound(t *testing.T) {
	errRestore := errors.New("access denied restoring policy")
	err := disableKillSwitchWith(
		func() error { return nil },
		func() error { return errRestore },
		func() {},
		func() bool { return false },
	)
	if !errors.Is(err, errRestore) {
		t.Fatalf("expected restore error to propagate, got %v", err)
	}

	stuck := killSwitchRulesPresentWith(
		func() bool { return false },
		func(name string) bool { return false },
		func(profile string) (string, error) { return "blockinbound,blockoutbound", nil },
	)
	if !stuck {
		t.Fatal("expected KillSwitchRulesPresent to report true when a profile is stuck in blockoutbound")
	}
}
