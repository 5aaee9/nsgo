//go:build windows

package microphone

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/nsgo-dev/nsgo/internal/platform/audiokind"
)

const (
	mmDeviceStateActive = 0x00000001
	stgmRead            = 0
	vtLPWSTR            = 31
	vtUI4               = 19
	sOK                 = 0
	eNoInterface        = 0x80004002
)

var (
	propVariantClear = ole32DLL.NewProc("PropVariantClear")

	iidIUnknown            = parseCOMGUID("00000000-0000-0000-C000-000000000046")
	iidIMMNotificationCli  = parseCOMGUID("7991EEC9-7E89-4D85-8390-6C703CEC60C0")
	pkeyDeviceFriendlyName = comPropertyKey{fmtid: parseCOMGUID("A45C254E-DF1C-4EFD-8020-67D146A850E0"), pid: 14}
	pkeyDeviceEnumerator   = comPropertyKey{fmtid: parseCOMGUID("A45C254E-DF1C-4EFD-8020-67D146A850E0"), pid: 24}
	pkeyEndpointFormFactor = comPropertyKey{fmtid: parseCOMGUID("1DA5D803-D492-4EDD-8C23-E0C0FFEE7F0E"), pid: 0}
)

type comPropertyKey struct {
	fmtid comGUID
	pid   uint32
}

// comPropVariant matches Windows PROPVARIANT for VT_LPWSTR: vt is at offset 0
// and the pwszVal pointer is at offset 8 on both 32-bit and 64-bit Windows.
type comPropVariant struct {
	vt  uint16
	r1  uint16
	r2  uint16
	r3  uint16
	val unsafe.Pointer
	pad uintptr
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	const maxLen = 1 << 16
	slice := unsafe.Slice(p, maxLen)
	for i, c := range slice {
		if c == 0 {
			return syscall.UTF16ToString(slice[:i])
		}
	}
	return ""
}

func readWASAPIDeviceID(dev *wasapiObj) string {
	if dev == nil {
		return ""
	}
	var idPtr *uint16
	if hr := dev.call(5 /*GetId*/, uintptr(unsafe.Pointer(&idPtr))); failedHR(hr) || idPtr == nil {
		return ""
	}
	defer coTaskMemFree.Call(uintptr(unsafe.Pointer(idPtr)))
	return utf16PtrToString(idPtr)
}

// readWASAPIDeviceInfo reads an endpoint's friendly name and what sort of device it is.
func readWASAPIDeviceInfo(dev *wasapiObj) (name string, kind DeviceKind) {
	if dev == nil {
		return "", kind
	}
	var store *wasapiObj
	if hr := dev.call(4 /*OpenPropertyStore*/, stgmRead, uintptr(unsafe.Pointer(&store))); failedHR(hr) || store == nil {
		return "", kind
	}
	defer store.release()
	get := func(key *comPropertyKey, read func(pv *comPropVariant)) {
		var pv comPropVariant
		if hr := store.call(5 /*GetValue*/, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&pv))); failedHR(hr) {
			return
		}
		defer propVariantClear.Call(uintptr(unsafe.Pointer(&pv)))
		read(&pv)
	}
	text := func(pv *comPropVariant) string {
		if pv.vt != vtLPWSTR || pv.val == nil {
			return ""
		}
		return utf16PtrToString((*uint16)(pv.val))
	}
	var enumerator string
	var form uint32
	hasForm := false
	get(&pkeyDeviceFriendlyName, func(pv *comPropVariant) { name = text(pv) })
	get(&pkeyDeviceEnumerator, func(pv *comPropVariant) { enumerator = text(pv) })
	get(&pkeyEndpointFormFactor, func(pv *comPropVariant) {
		if pv.vt == vtUI4 {
			form, hasForm = *(*uint32)(unsafe.Pointer(&pv.val)), true
		}
	})
	return name, audiokind.Windows(form, hasForm, enumerator)
}

// systemDevices lists active Windows capture endpoints through WASAPI IMMDeviceEnumerator.
func systemDevices() []Device {
	if ole32DLL.Load() != nil {
		return nil
	}
	result := make(chan []Device, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hr, _, _ := coInitializeEx.Call(0, coinitMultithreaded)
		comInit := !failedHR(hr)
		if !comInit && uint32(hr) != rpcEChangedMode {
			result <- nil
			return
		}
		if comInit {
			defer coUninitialize.Call()
		}

		var enumerator *wasapiObj
		hr, _, _ = coCreateInst.Call(
			uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
			0,
			clsctxAll,
			uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
			uintptr(unsafe.Pointer(&enumerator)),
		)
		if failedHR(hr) || enumerator == nil {
			result <- nil
			return
		}
		defer enumerator.release()

		var defaultID string
		var defDev *wasapiObj
		if hr := enumerator.call(4 /*GetDefaultAudioEndpoint*/, eCapture, eConsole, uintptr(unsafe.Pointer(&defDev))); !failedHR(hr) && defDev != nil {
			defaultID = readWASAPIDeviceID(defDev)
			defDev.release()
		}

		var coll *wasapiObj
		if hr := enumerator.call(3 /*EnumAudioEndpoints*/, eCapture, mmDeviceStateActive, uintptr(unsafe.Pointer(&coll))); failedHR(hr) || coll == nil {
			result <- nil
			return
		}
		defer coll.release()

		var count uint32
		if hr := coll.call(3 /*GetCount*/, uintptr(unsafe.Pointer(&count))); failedHR(hr) || count == 0 {
			result <- nil
			return
		}

		devices := make([]Device, 0, count)
		for i := range count {
			var dev *wasapiObj
			if hr := coll.call(4 /*Item*/, uintptr(i), uintptr(unsafe.Pointer(&dev))); failedHR(hr) || dev == nil {
				continue
			}
			id := readWASAPIDeviceID(dev)
			name, kind := readWASAPIDeviceInfo(dev)
			dev.release()
			if id == "" {
				continue
			}
			if name == "" {
				name = id
			}
			devices = append(devices, Device{ID: id, Name: name, Kind: kind, Default: id == defaultID})
		}
		result <- devices
	}()
	return <-result
}

type micDeviceNotifier struct {
	vtbl *[8]uintptr
	refs atomic.Int32
}

var (
	micNotifierVtblOnce sync.Once
	micNotifierVtbl     [8]uintptr
	micNotifierPinned   *micDeviceNotifier
)

func initMicNotifierVtbl() {
	micNotifierVtblOnce.Do(func() {
		micNotifierVtbl = [8]uintptr{
			// 0: QueryInterface
			syscall.NewCallback(func(this *micDeviceNotifier, riid *comGUID, ppv *uintptr) uintptr {
				if ppv == nil {
					return eNoInterface
				}
				if riid != nil && (*riid == iidIUnknown || *riid == iidIMMNotificationCli) {
					this.refs.Add(1)
					*ppv = uintptr(unsafe.Pointer(this))
					return sOK
				}
				*ppv = 0
				return eNoInterface
			}),
			// 1: AddRef
			syscall.NewCallback(func(this *micDeviceNotifier) uintptr {
				return uintptr(this.refs.Add(1))
			}),
			// 2: Release
			syscall.NewCallback(func(this *micDeviceNotifier) uintptr {
				return uintptr(this.refs.Add(-1))
			}),
			// 3: OnDeviceStateChanged
			syscall.NewCallback(func(_ *micDeviceNotifier, _ uintptr, _ uint32) uintptr {
				if !reachable() {
					devicesChanged()
				}
				return sOK
			}),
			// 4: OnDeviceAdded
			syscall.NewCallback(func(_ *micDeviceNotifier, _ uintptr) uintptr {
				if !reachable() {
					devicesChanged()
				}
				return sOK
			}),
			// 5: OnDeviceRemoved
			syscall.NewCallback(func(_ *micDeviceNotifier, _ uintptr) uintptr {
				if !reachable() {
					devicesChanged()
				}
				return sOK
			}),
			// 6: OnDefaultDeviceChanged
			syscall.NewCallback(func(_ *micDeviceNotifier, flow, role uint32, _ uintptr) uintptr {
				if flow == eCapture && role == eConsole && !reachable() {
					devicesChanged()
				}
				return sOK
			}),
			// 7: OnPropertyValueChanged
			micNotifyPropertyChangedSlot(),
		}
	})
}

// watchSystemDevices registers a process-lifetime IMMNotificationClient on WASAPI
// so WatchDevices hears capture endpoint connect/disconnect and default changes.
func watchSystemDevices() {
	if ole32DLL.Load() != nil {
		return
	}
	initMicNotifierVtbl()
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hr, _, _ := coInitializeEx.Call(0, coinitMultithreaded)
		comInit := !failedHR(hr)
		if !comInit && uint32(hr) != rpcEChangedMode {
			return
		}
		if comInit {
			defer coUninitialize.Call()
		}

		var enumerator *wasapiObj
		hr, _, _ = coCreateInst.Call(
			uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
			0,
			clsctxAll,
			uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
			uintptr(unsafe.Pointer(&enumerator)),
		)
		if failedHR(hr) || enumerator == nil {
			return
		}
		defer enumerator.release()

		n := &micDeviceNotifier{vtbl: &micNotifierVtbl}
		n.refs.Store(1)
		micNotifierPinned = n
		if hr := enumerator.call(6 /*RegisterEndpointNotificationCallback*/, uintptr(unsafe.Pointer(n))); failedHR(hr) {
			return
		}
		// Keep the COM apartment and enumerator alive for the life of the process.
		select {}
	}()
}
