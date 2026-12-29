//go:build windows

package security

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows Filtering Platform (WFP) Native Subsystem
//
// Implements an ephemeral, kernel-level Kill Switch using fwpuclnt.dll.
// Unlike netsh advfirewall which modifies the persistent registry database,
// WFP dynamic sessions (FWPM_SESSION_FLAG_DYNAMIC) are tied by the kernel
// to the RPC handle of this process: if NeoBox crashes, is killed, or shuts down,
// the Windows kernel automatically and instantly tears down all filters.

var (
	modfwpuclnt = windows.NewLazySystemDLL("fwpuclnt.dll")
	modiphlpapi = windows.NewLazySystemDLL("iphlpapi.dll")

	procFwpmEngineOpen0           = modfwpuclnt.NewProc("FwpmEngineOpen0")
	procFwpmEngineClose0          = modfwpuclnt.NewProc("FwpmEngineClose0")
	procFwpmTransactionBegin0     = modfwpuclnt.NewProc("FwpmTransactionBegin0")
	procFwpmTransactionCommit0    = modfwpuclnt.NewProc("FwpmTransactionCommit0")
	procFwpmTransactionAbort0     = modfwpuclnt.NewProc("FwpmTransactionAbort0")
	procFwpmProviderAdd0          = modfwpuclnt.NewProc("FwpmProviderAdd0")
	procFwpmSubLayerAdd0          = modfwpuclnt.NewProc("FwpmSubLayerAdd0")
	procFwpmFilterAdd0            = modfwpuclnt.NewProc("FwpmFilterAdd0")
	procFwpmGetAppIdFromFileName0 = modfwpuclnt.NewProc("FwpmGetAppIdFromFileName0")
	procFwpmFreeMemory0           = modfwpuclnt.NewProc("FwpmFreeMemory0")

	procConvertInterfaceIndexToLuid = modiphlpapi.NewProc("ConvertInterfaceIndexToLuid")
)

const (
	rpcCAUthNWinNT         = 10
	fwpmSessionFlagDynamic = 0x00000001

	fwpActionBlock  = 0x00000001 | 0x00001000 // FWP_ACTION_FLAG_TERMINATING
	fwpActionPermit = 0x00000002 | 0x00001000

	fwpMatchEqual       = 0
	fwpMatchFlagsAnySet = 7

	fwpUint8            = 1
	fwpUint32           = 3
	fwpUint64           = 4
	fwpByteArray16Type  = 11
	fwpByteBlobType     = 12
	fwpV4AddrMask       = 0x100
	fwpV6AddrMask       = 0x101

	fwpConditionFlagIsLoopback = 0x00000001
)

// WFP ALE Layers and Conditions (canonical Windows SDK fwpmu.h GUIDs)
var (
	layerALEAuthConnectV4 = windows.GUID{Data1: 0xc38d57d1, Data2: 0x05a7, Data3: 0x4c33, Data4: [8]byte{0x90, 0x4f, 0x7f, 0xbc, 0xee, 0xe6, 0x0e, 0x82}}
	layerALEAuthConnectV6 = windows.GUID{Data1: 0x4a72393b, Data2: 0x319f, Data3: 0x44bc, Data4: [8]byte{0x84, 0xc3, 0xba, 0x54, 0xdc, 0xb3, 0xb6, 0xb4}}
	layerALEAuthRecvV4    = windows.GUID{Data1: 0xe1cd9fe7, Data2: 0xf4b5, Data3: 0x4273, Data4: [8]byte{0x96, 0xc0, 0x59, 0x2e, 0x48, 0x7b, 0x86, 0x50}}
	layerALEAuthRecvV6    = windows.GUID{Data1: 0xa3b42c97, Data2: 0x9f04, Data3: 0x4672, Data4: [8]byte{0xb8, 0x7e, 0xce, 0xe9, 0xc4, 0x83, 0x25, 0x7f}}

	condALEAppID       = windows.GUID{Data1: 0xd78e1e87, Data2: 0x8644, Data3: 0x4ea5, Data4: [8]byte{0x94, 0x37, 0xd8, 0x09, 0xec, 0xef, 0xc9, 0x71}}
	condRemoteAddress  = windows.GUID{Data1: 0xb235ae9a, Data2: 0x1d64, Data3: 0x49b8, Data4: [8]byte{0xa4, 0x4c, 0x5f, 0xf3, 0xd9, 0x09, 0x50, 0x45}}
	condLocalInterface = windows.GUID{Data1: 0x4cd62a49, Data2: 0x59c3, Data3: 0x4969, Data4: [8]byte{0xb7, 0xf3, 0xbd, 0xa5, 0xd3, 0x28, 0x90, 0xa4}}
	condFlags          = windows.GUID{Data1: 0x632ce23b, Data2: 0x5167, Data3: 0x435c, Data4: [8]byte{0x86, 0xd7, 0xe9, 0x03, 0x68, 0x4a, 0xa8, 0x0c}}
)

type fwpV4AddrAndMask struct {
	addr uint32
	mask uint32
}

type fwpV6AddrAndMask struct {
	addr         [16]uint8
	prefixLength uint8
}

type fwpmDisplayData0 struct {
	name        *uint16
	description *uint16
}

type fwpmSession0 struct {
	sessionKey           windows.GUID
	displayData          fwpmDisplayData0
	flags                uint32
	txnWaitTimeoutInMSec uint32
	processId            uint32
	_                    uint32 // 4-byte padding for 8-byte pointer alignment
	sid                  *windows.SID
	username             *uint16
	kernelMode           uint32
	_                    uint32 // 4-byte struct tail padding
}

type fwpByteBlob struct {
	size uint32
	_    uint32
	data *uint8
}

type fwpmProvider0 struct {
	providerKey  windows.GUID
	displayData  fwpmDisplayData0
	flags        uint32
	_            uint32
	providerData fwpByteBlob
	serviceName  *uint16
}

type fwpmSublayer0 struct {
	subLayerKey  windows.GUID
	displayData  fwpmDisplayData0
	flags        uint32
	_            uint32
	providerKey  *windows.GUID
	providerData fwpByteBlob
	weight       uint16
	_            [6]byte
}

type fwpValue0 struct {
	valType uint32
	_       [4]byte
	value   uintptr
}

type fwpConditionValue0 fwpValue0

type fwpmFilterCondition0 struct {
	fieldKey       windows.GUID
	matchType      uint32
	_              [4]byte
	conditionValue fwpConditionValue0
}

type fwpmAction0 struct {
	actionType uint32
	filterType windows.GUID
}

type fwpmFilter0 struct {
	filterKey           windows.GUID
	displayData         fwpmDisplayData0
	flags               uint32
	_                   uint32
	providerKey         *windows.GUID
	providerData        fwpByteBlob
	layerKey            windows.GUID
	subLayerKey         windows.GUID
	weight              fwpValue0
	numFilterConditions uint32
	_                   uint32
	filterCondition     *fwpmFilterCondition0
	action              fwpmAction0
	offset1             [4]byte
	providerContextKey  windows.GUID
	reserved            *windows.GUID
	filterID            uint64
	effectiveWeight     fwpValue0
}

var (
	wfpMu           sync.Mutex
	activeWFPEngine uintptr
)

type wfpDriver struct {
	openEngine      func(session *fwpmSession0) (uintptr, error)
	closeEngine     func(engine uintptr) error
	beginTxn        func(engine uintptr) error
	commitTxn       func(engine uintptr) error
	abortTxn        func(engine uintptr)
	addProvider     func(engine uintptr, p *fwpmProvider0) error
	addSublayer     func(engine uintptr, s *fwpmSublayer0) error
	addFilter       func(engine uintptr, f *fwpmFilter0) error
	permitApp       func(engine uintptr, provider, sublayer windows.GUID, weight uint8, exePath string) error
	permitServerIP4 func(engine uintptr, provider, sublayer windows.GUID, weight uint8, ip4 net.IP) error
	permitServerIP6 func(engine uintptr, provider, sublayer windows.GUID, weight uint8, ip16 net.IP) error
	executablePath  func() (string, error)
}

func defaultWFPDriver() wfpDriver {
	return wfpDriver{
		openEngine: func(session *fwpmSession0) (uintptr, error) {
			var engineHandle uintptr
			r1, _, callErr := procFwpmEngineOpen0.Call(0, rpcCAUthNWinNT, 0, uintptr(unsafe.Pointer(session)), uintptr(unsafe.Pointer(&engineHandle)))
			if r1 != 0 {
				return 0, fmt.Errorf("FwpmEngineOpen0 failed: %w (code 0x%x)", callErr, r1)
			}
			return engineHandle, nil
		},
		closeEngine: closeWFP,
		beginTxn: func(engine uintptr) error {
			if r1, _, callErr := procFwpmTransactionBegin0.Call(engine, 0); r1 != 0 {
				return fmt.Errorf("FwpmTransactionBegin0 failed: %w (code 0x%x)", callErr, r1)
			}
			return nil
		},
		commitTxn: func(engine uintptr) error {
			if r1, _, callErr := procFwpmTransactionCommit0.Call(engine); r1 != 0 {
				return fmt.Errorf("FwpmTransactionCommit0 failed: %w (code 0x%x)", callErr, r1)
			}
			return nil
		},
		abortTxn: func(engine uintptr) {
			_, _, _ = procFwpmTransactionAbort0.Call(engine)
		},
		addProvider: func(engine uintptr, p *fwpmProvider0) error {
			if r1, _, callErr := procFwpmProviderAdd0.Call(engine, uintptr(unsafe.Pointer(p)), 0); r1 != 0 {
				return fmt.Errorf("FwpmProviderAdd0 failed: %w (code 0x%x)", callErr, r1)
			}
			return nil
		},
		addSublayer: func(engine uintptr, s *fwpmSublayer0) error {
			if r1, _, callErr := procFwpmSubLayerAdd0.Call(engine, uintptr(unsafe.Pointer(s)), 0); r1 != 0 {
				return fmt.Errorf("FwpmSubLayerAdd0 failed: %w (code 0x%x)", callErr, r1)
			}
			return nil
		},
		addFilter: func(engine uintptr, f *fwpmFilter0) error {
			var filterID uint64
			if r1, _, callErr := procFwpmFilterAdd0.Call(engine, uintptr(unsafe.Pointer(f)), 0, uintptr(unsafe.Pointer(&filterID))); r1 != 0 {
				return fmt.Errorf("FwpmFilterAdd0 failed: %w (code 0x%x)", callErr, r1)
			}
			return nil
		},
		permitApp:       addPermitAppFilter,
		permitServerIP4: addPermitServerIP4Filter,
		permitServerIP6: addPermitServerIP6Filter,
		executablePath:  os.Executable,
	}
}

// IsWFPActive reports whether a dynamic WFP kernel session is currently active.
func IsWFPActive() bool {
	wfpMu.Lock()
	defer wfpMu.Unlock()
	return activeWFPEngine != 0
}

func abortAndCloseWFP(drv wfpDriver, engine uintptr) {
	if drv.abortTxn != nil {
		drv.abortTxn(engine)
	}
	if drv.closeEngine != nil {
		_ = drv.closeEngine(engine)
	}
}

// EnableWFPKillSwitch arms a dynamic kernel WFP session with fail-safe zero-persisted state.
func EnableWFPKillSwitch(serverIPs []net.IP, tunIfName string) error {
	return enableWFPKillSwitchWithDriver(defaultWFPDriver(), serverIPs, tunIfName)
}

func enableWFPKillSwitchWithDriver(drv wfpDriver, serverIPs []net.IP, tunIfName string) error {
	wfpMu.Lock()
	defer wfpMu.Unlock()

	// Keep any existing session armed until the replacement transaction commits
	// so re-arming during server switches never opens a traffic-leak window.
	oldEngine := activeWFPEngine

	nameUTF16, err := windows.UTF16PtrFromString("NeoBox Dynamic Kill Switch")
	if err != nil {
		return err
	}
	descUTF16, _ := windows.UTF16PtrFromString("Ephemeral WFP Kill Switch Session")

	session := fwpmSession0{
		displayData: fwpmDisplayData0{
			name:        nameUTF16,
			description: descUTF16,
		},
		flags:                fwpmSessionFlagDynamic,
		txnWaitTimeoutInMSec: windows.INFINITE,
	}

	engineHandle, err := drv.openEngine(&session)
	if err != nil {
		return err
	}

	// Begin atomic transaction
	if err := drv.beginTxn(engineHandle); err != nil {
		_ = drv.closeEngine(engineHandle)
		return err
	}

	providerGUID, err := windows.GenerateGUID()
	if err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return err
	}
	sublayerGUID, err := windows.GenerateGUID()
	if err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return err
	}

	// Register Provider
	provider := fwpmProvider0{
		providerKey: providerGUID,
		displayData: fwpmDisplayData0{name: nameUTF16},
	}
	if err := drv.addProvider(engineHandle, &provider); err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return err
	}

	// Register SubLayer with maximum weight (0xFFFF) so Kill Switch rules evaluate before standard firewall
	sublayer := fwpmSublayer0{
		subLayerKey: sublayerGUID,
		displayData: fwpmDisplayData0{name: nameUTF16},
		providerKey: &providerGUID,
		weight:      0xFFFF,
	}
	if err := drv.addSublayer(engineHandle, &sublayer); err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return err
	}

	// Permit Loopback (weight 15)
	if err := addPermitLoopbackWith(drv.addFilter, engineHandle, providerGUID, sublayerGUID, 15); err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return fmt.Errorf("addPermitLoopback failed: %w", err)
	}

	// Permit LAN / RFC 1918 / link-local / ULA subnets (weight 14)
	if err := addPermitLANFiltersWith(drv.addFilter, engineHandle, providerGUID, sublayerGUID, 14); err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return fmt.Errorf("addPermitLANFilters failed: %w", err)
	}

	// Permit current executable (NeoBox app & sing-box runtime) (weight 14)
	exePath, err := drv.executablePath()
	if err != nil || exePath == "" {
		abortAndCloseWFP(drv, engineHandle)
		return fmt.Errorf("resolve executable path for WFP permit failed: %w", err)
	}
	if err := drv.permitApp(engineHandle, providerGUID, sublayerGUID, 14, exePath); err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return fmt.Errorf("addPermitAppFilter failed: %w", err)
	}

	// Permit direct connections to VPN server IPs (weight 13)
	for _, ip := range serverIPs {
		if ip4 := ip.To4(); ip4 != nil {
			if err := drv.permitServerIP4(engineHandle, providerGUID, sublayerGUID, 13, ip4); err != nil {
				abortAndCloseWFP(drv, engineHandle)
				return fmt.Errorf("addPermitServerIP4Filter failed: %w", err)
			}
		} else if ip16 := ip.To16(); ip16 != nil {
			if err := drv.permitServerIP6(engineHandle, providerGUID, sublayerGUID, 13, ip16); err != nil {
				abortAndCloseWFP(drv, engineHandle)
				return fmt.Errorf("addPermitServerIP6Filter failed: %w", err)
			}
		}
	}

	// Permit TUN Adapter (weight 12) if active.
	// If TUN interface was specified but cannot be resolved or bound to LUID,
	// abort the transaction so Tier-2 Netsh fallback can safely handle it.
	if tunIfName != "" {
		iface, err := net.InterfaceByName(tunIfName)
		if err != nil {
			abortAndCloseWFP(drv, engineHandle)
			return fmt.Errorf("lookup TUN interface %q failed: %w", tunIfName, err)
		}
		var tunLUID uint64
		r1, _, _ := procConvertInterfaceIndexToLuid.Call(uintptr(iface.Index), uintptr(unsafe.Pointer(&tunLUID)))
		if r1 != 0 || tunLUID == 0 {
			abortAndCloseWFP(drv, engineHandle)
			return fmt.Errorf("convert interface index to LUID for %q failed (code %d)", tunIfName, r1)
		}
		if err := addPermitTunFilterWith(drv.addFilter, engineHandle, providerGUID, sublayerGUID, 12, tunLUID); err != nil {
			abortAndCloseWFP(drv, engineHandle)
			return fmt.Errorf("addPermitTunFilter failed: %w", err)
		}
	}

	// Add Block-All outbound terminating filter (weight 0)
	if err := addBlockAllFilterWith(drv.addFilter, engineHandle, providerGUID, sublayerGUID); err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return fmt.Errorf("addBlockAllFilter failed: %w", err)
	}

	// Commit atomic transaction before closing any previous session
	if err := drv.commitTxn(engineHandle); err != nil {
		abortAndCloseWFP(drv, engineHandle)
		return err
	}

	activeWFPEngine = engineHandle
	if oldEngine != 0 {
		if closeErr := drv.closeEngine(oldEngine); closeErr != nil {
			fmt.Printf("[wfp] warning: failed to close previous WFP engine: %v\n", closeErr)
		}
	}
	return nil
}

// DisableWFPKillSwitch tears down the active WFP session, unregistering all filters.
func DisableWFPKillSwitch() error {
	wfpMu.Lock()
	defer wfpMu.Unlock()

	if activeWFPEngine == 0 {
		return nil
	}
	err := closeWFP(activeWFPEngine)
	activeWFPEngine = 0
	return err
}

func closeWFP(engine uintptr) error {
	r1, _, err := procFwpmEngineClose0.Call(engine)
	if r1 != 0 {
		return fmt.Errorf("FwpmEngineClose0 failed: %w (code 0x%x)", err, r1)
	}
	return nil
}

func addPermitLoopbackWith(addFilter func(uintptr, *fwpmFilter0) error, engine uintptr, provider, sublayer windows.GUID, weight uint8) error {
	flag := uint32(fwpConditionFlagIsLoopback)
	cond := fwpmFilterCondition0{
		fieldKey:  condFlags,
		matchType: fwpMatchFlagsAnySet,
		conditionValue: fwpConditionValue0{
			valType: fwpUint32,
			value:   uintptr(flag),
		},
	}

	name, _ := windows.UTF16PtrFromString("Permit Loopback")
	layers := []windows.GUID{layerALEAuthConnectV4, layerALEAuthConnectV6}
	for _, layer := range layers {
		filter := fwpmFilter0{
			displayData:         fwpmDisplayData0{name: name},
			providerKey:         &provider,
			layerKey:            layer,
			subLayerKey:         sublayer,
			weight:              fwpValue0{valType: fwpUint8, value: uintptr(weight)},
			numFilterConditions: 1,
			filterCondition:     &cond,
			action:              fwpmAction0{actionType: fwpActionPermit},
		}
		if err := addFilter(engine, &filter); err != nil {
			return err
		}
	}
	return nil
}

func addPermitLANFiltersWith(addFilter func(uintptr, *fwpmFilter0) error, engine uintptr, provider, sublayer windows.GUID, weight uint8) error {
	name, _ := windows.UTF16PtrFromString("Permit LAN Subnet")
	for _, raw := range strings.Split(killSwitchLANRemoteIPs, ",") {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			ip := net.ParseIP(entry)
			if ip == nil {
				return fmt.Errorf("invalid LAN IP %q", entry)
			}
			if ip.To4() != nil {
				entry += "/32"
			} else {
				entry += "/128"
			}
		}
		_, ipNet, err := net.ParseCIDR(entry)
		if err != nil {
			return fmt.Errorf("invalid LAN CIDR %q: %w", entry, err)
		}
		if ip4 := ipNet.IP.To4(); ip4 != nil {
			v4Mask := fwpV4AddrAndMask{
				addr: binary.BigEndian.Uint32(ip4),
				mask: binary.BigEndian.Uint32(ipNet.Mask),
			}
			cond := fwpmFilterCondition0{
				fieldKey:  condRemoteAddress,
				matchType: fwpMatchEqual,
				conditionValue: fwpConditionValue0{
					valType: fwpV4AddrMask,
					value:   uintptr(unsafe.Pointer(&v4Mask)),
				},
			}
			filter := fwpmFilter0{
				displayData:         fwpmDisplayData0{name: name},
				providerKey:         &provider,
				layerKey:            layerALEAuthConnectV4,
				subLayerKey:         sublayer,
				weight:              fwpValue0{valType: fwpUint8, value: uintptr(weight)},
				numFilterConditions: 1,
				filterCondition:     &cond,
				action:              fwpmAction0{actionType: fwpActionPermit},
			}
			err := addFilter(engine, &filter)
			runtime.KeepAlive(&v4Mask)
			if err != nil {
				return err
			}
		} else if ip16 := ipNet.IP.To16(); ip16 != nil {
			ones, _ := ipNet.Mask.Size()
			var v6Mask fwpV6AddrAndMask
			copy(v6Mask.addr[:], ip16)
			v6Mask.prefixLength = uint8(ones)
			cond := fwpmFilterCondition0{
				fieldKey:  condRemoteAddress,
				matchType: fwpMatchEqual,
				conditionValue: fwpConditionValue0{
					valType: fwpV6AddrMask,
					value:   uintptr(unsafe.Pointer(&v6Mask)),
				},
			}
			filter := fwpmFilter0{
				displayData:         fwpmDisplayData0{name: name},
				providerKey:         &provider,
				layerKey:            layerALEAuthConnectV6,
				subLayerKey:         sublayer,
				weight:              fwpValue0{valType: fwpUint8, value: uintptr(weight)},
				numFilterConditions: 1,
				filterCondition:     &cond,
				action:              fwpmAction0{actionType: fwpActionPermit},
			}
			err := addFilter(engine, &filter)
			runtime.KeepAlive(&v6Mask)
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func addPermitAppFilter(engine uintptr, provider, sublayer windows.GUID, weight uint8, exePath string) error {
	if err := procFwpmGetAppIdFromFileName0.Find(); err != nil {
		return fmt.Errorf("FwpmGetAppIdFromFileName0 unavailable: %w", err)
	}
	path16, err := windows.UTF16PtrFromString(exePath)
	if err != nil {
		return err
	}
	var appBlob *fwpByteBlob
	r1, _, err := procFwpmGetAppIdFromFileName0.Call(uintptr(unsafe.Pointer(path16)), uintptr(unsafe.Pointer(&appBlob)))
	if r1 != 0 || appBlob == nil {
		return fmt.Errorf("FwpmGetAppIdFromFileName0 failed: %w (code 0x%x)", err, r1)
	}
	defer func() {
		if procFwpmFreeMemory0.Find() == nil {
			_, _, _ = procFwpmFreeMemory0.Call(uintptr(unsafe.Pointer(&appBlob)))
		}
	}()

	cond := fwpmFilterCondition0{
		fieldKey:  condALEAppID,
		matchType: fwpMatchEqual,
		conditionValue: fwpConditionValue0{
			valType: fwpByteBlobType,
			value:   uintptr(unsafe.Pointer(appBlob)),
		},
	}

	name, _ := windows.UTF16PtrFromString("Permit NeoBox App")
	layers := []windows.GUID{layerALEAuthConnectV4, layerALEAuthConnectV6}
	for _, layer := range layers {
		filter := fwpmFilter0{
			displayData:         fwpmDisplayData0{name: name},
			providerKey:         &provider,
			layerKey:            layer,
			subLayerKey:         sublayer,
			weight:              fwpValue0{valType: fwpUint8, value: uintptr(weight)},
			numFilterConditions: 1,
			filterCondition:     &cond,
			action:              fwpmAction0{actionType: fwpActionPermit},
		}
		var filterID uint64
		r1, _, err := procFwpmFilterAdd0.Call(engine, uintptr(unsafe.Pointer(&filter)), 0, uintptr(unsafe.Pointer(&filterID)))
		runtime.KeepAlive(appBlob)
		if r1 != 0 {
			return fmt.Errorf("FwpmFilterAdd0 app filter failed: %w (code 0x%x)", err, r1)
		}
	}
	return nil
}

func addPermitServerIP4Filter(engine uintptr, provider, sublayer windows.GUID, weight uint8, ip4 net.IP) error {
	hostOrderIP := binary.BigEndian.Uint32(ip4)
	cond := fwpmFilterCondition0{
		fieldKey:  condRemoteAddress,
		matchType: fwpMatchEqual,
		conditionValue: fwpConditionValue0{
			valType: fwpUint32,
			value:   uintptr(hostOrderIP),
		},
	}

	name, _ := windows.UTF16PtrFromString("Permit VPN Server IPv4")
	filter := fwpmFilter0{
		displayData:         fwpmDisplayData0{name: name},
		providerKey:         &provider,
		layerKey:            layerALEAuthConnectV4,
		subLayerKey:         sublayer,
		weight:              fwpValue0{valType: fwpUint8, value: uintptr(weight)},
		numFilterConditions: 1,
		filterCondition:     &cond,
		action:              fwpmAction0{actionType: fwpActionPermit},
	}
	var filterID uint64
	r1, _, err := procFwpmFilterAdd0.Call(engine, uintptr(unsafe.Pointer(&filter)), 0, uintptr(unsafe.Pointer(&filterID)))
	if r1 != 0 {
		return fmt.Errorf("FwpmFilterAdd0 IPv4 failed: %w (code 0x%x)", err, r1)
	}
	return nil
}

func addPermitServerIP6Filter(engine uintptr, provider, sublayer windows.GUID, weight uint8, ip16 net.IP) error {
	return addPermitServerIP6FilterWith(func(eng uintptr, f *fwpmFilter0) error {
		var filterID uint64
		r1, _, err := procFwpmFilterAdd0.Call(eng, uintptr(unsafe.Pointer(f)), 0, uintptr(unsafe.Pointer(&filterID)))
		if r1 != 0 {
			return fmt.Errorf("FwpmFilterAdd0 IPv6 failed: %w (code 0x%x)", err, r1)
		}
		return nil
	}, engine, provider, sublayer, weight, ip16)
}

func addPermitServerIP6FilterWith(addFilter func(uintptr, *fwpmFilter0) error, engine uintptr, provider, sublayer windows.GUID, weight uint8, ip16 net.IP) error {
	v6 := ip16.To16()
	if v6 == nil || v6.To4() != nil {
		return fmt.Errorf("invalid IPv6 address: %v", ip16)
	}
	var addr16 [16]byte
	copy(addr16[:], v6)

	cond := fwpmFilterCondition0{
		fieldKey:  condRemoteAddress,
		matchType: fwpMatchEqual,
		conditionValue: fwpConditionValue0{
			valType: fwpByteArray16Type,
			value:   uintptr(unsafe.Pointer(&addr16)),
		},
	}

	name, _ := windows.UTF16PtrFromString("Permit VPN Server IPv6")
	filter := fwpmFilter0{
		displayData:         fwpmDisplayData0{name: name},
		providerKey:         &provider,
		layerKey:            layerALEAuthConnectV6,
		subLayerKey:         sublayer,
		weight:              fwpValue0{valType: fwpUint8, value: uintptr(weight)},
		numFilterConditions: 1,
		filterCondition:     &cond,
		action:              fwpmAction0{actionType: fwpActionPermit},
	}
	err := addFilter(engine, &filter)
	runtime.KeepAlive(&addr16)
	return err
}

func addPermitTunFilterWith(addFilter func(uintptr, *fwpmFilter0) error, engine uintptr, provider, sublayer windows.GUID, weight uint8, luid uint64) error {
	cond := fwpmFilterCondition0{
		fieldKey:  condLocalInterface,
		matchType: fwpMatchEqual,
		conditionValue: fwpConditionValue0{
			valType: fwpUint64,
			value:   uintptr(unsafe.Pointer(&luid)),
		},
	}

	name, _ := windows.UTF16PtrFromString("Permit TUN Interface")
	layers := []windows.GUID{layerALEAuthConnectV4, layerALEAuthConnectV6, layerALEAuthRecvV4, layerALEAuthRecvV6}
	for _, layer := range layers {
		filter := fwpmFilter0{
			displayData:         fwpmDisplayData0{name: name},
			providerKey:         &provider,
			layerKey:            layer,
			subLayerKey:         sublayer,
			weight:              fwpValue0{valType: fwpUint8, value: uintptr(weight)},
			numFilterConditions: 1,
			filterCondition:     &cond,
			action:              fwpmAction0{actionType: fwpActionPermit},
		}
		if err := addFilter(engine, &filter); err != nil {
			runtime.KeepAlive(&luid)
			return err
		}
	}
	runtime.KeepAlive(&luid)
	return nil
}

func addBlockAllFilterWith(addFilter func(uintptr, *fwpmFilter0) error, engine uintptr, provider, sublayer windows.GUID) error {
	name, _ := windows.UTF16PtrFromString("Block Non-Tunnel Outbound")
	layers := []windows.GUID{layerALEAuthConnectV4, layerALEAuthConnectV6}
	for _, layer := range layers {
		filter := fwpmFilter0{
			displayData:         fwpmDisplayData0{name: name},
			providerKey:         &provider,
			layerKey:            layer,
			subLayerKey:         sublayer,
			weight:              fwpValue0{valType: fwpUint8, value: 0}, // Lowest weight (fallback drop)
			numFilterConditions: 0,
			action:              fwpmAction0{actionType: fwpActionBlock},
		}
		if err := addFilter(engine, &filter); err != nil {
			return err
		}
	}
	return nil
}
