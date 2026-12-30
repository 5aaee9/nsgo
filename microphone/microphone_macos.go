//go:build darwin && !ios

package microphone

import (
	"fmt"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/platform/coreaudio"
	"github.com/nsgo-dev/nsgo/internal/platform/privacy"
)

// enterSession does nothing on macOS, whose recordings need no session
// and end only when stopped.
func enterSession(func(bool)) (leave func(), err error) { return func() {}, nil }

// checkUsageDescription stands in front of the permission prompt: macOS asks on behalf of the responsible process, which an app started from another app is not, and aborts this one when that process declares no usage description. Where the system cannot name that process, it lets the prompt go ahead.
func checkUsageDescription() error {
	if executable, ok := privacy.ResponsibleExecutable(); ok && !privacy.DeclaresUsage("NSMicrophoneUsageDescription") {
		return fmt.Errorf("%w: %s", ErrNoUsageDescription, executable)
	}
	return nil
}

const (
	kAudioObjectSystemObject                 = 1
	kAudioHardwarePropertyDevices            = 0x64657623 // 'dev#'
	kAudioHardwarePropertyDefaultInputDevice = 0x64496E20 // 'dIn '
	kAudioObjectPropertyScopeGlobal          = 0x676C6F62 // 'glob'
	kAudioQueuePropertyCurrentDevice         = 0x61716364 // 'aqcd'
	kCFStringEncodingUTF8                    = 0x08000100
)

// propertyAddress is AudioObjectPropertyAddress.
type propertyAddress struct {
	_        structs.HostLayout
	selector uint32
	scope    uint32
	element  uint32
}

// coreAudio is the HAL, which tells when the inputs change, the input queue's choice of device, and the CoreFoundation strings its UIDs are.
var coreAudio struct {
	once         sync.Once
	err          error
	addListener  func(object uint32, address *propertyAddress, listener, client uintptr) int32
	setQueue     func(queue uintptr, property uint32, data unsafe.Pointer, size uint32) int32
	newString    func(allocator uintptr, text *byte, encoding uint32) uintptr
	stringLength func(text uintptr) int
	stringMax    func(length int, encoding uint32) int
	copyString   func(text uintptr, buffer *byte, size int, encoding uint32) bool
	release      func(object uintptr)
}

func loadCoreAudio() error {
	coreAudio.once.Do(func() {
		hal, err := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_NOW)
		if err != nil {
			coreAudio.err = err
			return
		}
		toolbox, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_NOW)
		if err != nil {
			coreAudio.err = err
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW)
		if err != nil {
			coreAudio.err = err
			return
		}
		purego.RegisterLibFunc(&coreAudio.addListener, hal, "AudioObjectAddPropertyListener")
		purego.RegisterLibFunc(&coreAudio.setQueue, toolbox, "AudioQueueSetProperty")
		purego.RegisterLibFunc(&coreAudio.newString, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&coreAudio.stringLength, cf, "CFStringGetLength")
		purego.RegisterLibFunc(&coreAudio.stringMax, cf, "CFStringGetMaximumSizeForEncoding")
		purego.RegisterLibFunc(&coreAudio.copyString, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&coreAudio.release, cf, "CFRelease")
	})
	return coreAudio.err
}

// systemDevices lists the HAL's inputs.
func systemDevices() []Device {
	var devices []Device
	for _, d := range coreaudio.Devices(true) {
		devices = append(devices, Device{ID: d.UID, Name: d.Name, Kind: d.Kind, Default: d.Default})
	}
	return devices
}

// useDevice points an input queue that has not started at the device whose UID is uid.
func useDevice(queue uintptr, uid string) error {
	if err := loadCoreAudio(); err != nil {
		return fmt.Errorf("microphone: %w", err)
	}
	text := coreAudio.newString(0, &append([]byte(uid), 0)[0], kCFStringEncodingUTF8)
	if text == 0 {
		return ErrNoDevice
	}
	defer coreAudio.release(text)
	if status := coreAudio.setQueue(queue, kAudioQueuePropertyCurrentDevice, unsafe.Pointer(&text), uint32(unsafe.Sizeof(text))); status != 0 {
		return fmt.Errorf("%w: AudioQueueSetProperty: %d", ErrNoDevice, status)
	}
	return nil
}

// watchSystemDevices has the HAL tell devicesChanged when its devices or its default input change, unless nsgotest's fake microphone is connected, for the life of the process, as a callback is never freed.
func watchSystemDevices() {
	if loadCoreAudio() != nil {
		return
	}
	listener := purego.NewCallback(func(_, _, _, _ uintptr) uintptr {
		// While nsgotest's fake microphone is connected, Devices lists the fake's inputs, so only the fake tells watchers of a change.
		if !reachable() {
			devicesChanged()
		}
		return 0
	})
	for _, selector := range []uint32{kAudioHardwarePropertyDevices, kAudioHardwarePropertyDefaultInputDevice} {
		coreAudio.addListener(kAudioObjectSystemObject, &propertyAddress{selector: selector, scope: kAudioObjectPropertyScopeGlobal}, listener, 0)
	}
}
