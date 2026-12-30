//go:build darwin && !ios

package apple

import (
	"errors"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/audiosession"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/coreaudio"
)

type pcmHardwareProperty struct {
	selector, scope, element uint32
}

const (
	macAudioSystemObject              = 1
	macPropDevices             uint32 = 0x64657623 // 'dev#'
	macPropDefaultOutputDevice uint32 = 0x644f7574 // 'dOut'
	macPropScopeGlobal         uint32 = 0x676c6f62 // 'glob'
	macPropDeviceIsAlive       uint32 = 0x6c69766e // 'livn'
)

var (
	pcmDefaultDevice = pcmHardwareProperty{macPropDefaultOutputDevice, macPropScopeGlobal, 0}
	pcmAllDevices    = pcmHardwareProperty{macPropDevices, macPropScopeGlobal, 0}
	pcmDeviceAlive   = pcmHardwareProperty{macPropDeviceIsAlive, macPropScopeGlobal, 0}
)

var pcmDevice struct {
	add, remove func(uint32, *pcmHardwareProperty, uintptr, uintptr) int32
	get         func(uint32, *pcmHardwareProperty, uint32, unsafe.Pointer, *uint32, unsafe.Pointer) int32
	changed     uintptr
}

var loadPCMDeviceOnce sync.Once

func loadPCMDevice() {
	loadPCMDeviceOnce.Do(func() {
		lib := load("/System/Library/Frameworks/CoreAudio.framework/CoreAudio")
		purego.RegisterLibFunc(&pcmDevice.add, lib, "AudioObjectAddPropertyListener")
		purego.RegisterLibFunc(&pcmDevice.remove, lib, "AudioObjectRemovePropertyListener")
		purego.RegisterLibFunc(&pcmDevice.get, lib, "AudioObjectGetPropertyData")
		pcmDevice.changed = purego.NewCallback(func(_, _ uint32, _ *pcmHardwareProperty, id uintptr) int32 {
			if o := pcmStreams.lookup(id); o != nil {
				go o.interrupt(errPCMRoute)
			}
			return 0
		})
	})
}

// OutputDevices lists the HAL's outputs.
func OutputDevices() []driver.AudioOutputDevice {
	var devices []driver.AudioOutputDevice
	for _, d := range coreaudio.Devices(false) {
		devices = append(devices, driver.AudioOutputDevice{ID: d.UID, Name: d.Name, Kind: d.Kind, Default: d.Default})
	}
	return devices
}

func selectOutputDevice(uid string) (uint32, error) {
	if uid == "" {
		return 0, nil
	}
	id, ok := coreaudio.Find(uid, false)
	if !ok {
		return 0, driver.ErrAudioNoDevice
	}
	return id, nil
}

// SetOutputRoute returns ErrAudioRouteUnsupported on macOS.
func SetOutputRoute(driver.AudioOutputRoute) error { return driver.ErrAudioRouteUnsupported }

var errPCMRoute = errors.New("nsgo: audio: the output device changed")

func (o *audioOutput) watchRoute() func() {
	loadPCMDevice()
	if o.deviceID != 0 {
		devID := o.deviceID
		if pcmDevice.add(devID, &pcmDeviceAlive, pcmDevice.changed, o.id) != 0 {
			return nil
		}
		return func() { pcmDevice.remove(devID, &pcmDeviceAlive, pcmDevice.changed, o.id) }
	}
	if pcmDevice.add(macAudioSystemObject, &pcmDefaultDevice, pcmDevice.changed, o.id) != 0 {
		return nil
	}
	return func() { pcmDevice.remove(macAudioSystemObject, &pcmDefaultDevice, pcmDevice.changed, o.id) }
}

func (o *audioOutput) holdSession() (func(), error) {
	// The HAL buffer size is a device-wide setting. Use what this device is using.
	return audiosession.Hold(audiosession.Ambient)
}
