//go:build darwin && !ios && !nsgotui && !nsgoandroidhost

package voice

import (
	"fmt"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/coreaudio"
	"github.com/nsgo-dev/nsgo/internal/platform/privacy"
)

type macHALProp struct {
	selector, scope, element uint32
}

const (
	macAudioSysObj             uint32 = 1
	macPropDefaultInputDevice  uint32 = 0x64496e20 // 'dIn '
	macPropDefaultOutputDevice uint32 = 0x644f7574 // 'dOut'
	macPropScopeGlobal         uint32 = 0x676c6f62 // 'glob'
	macPropDeviceIsAlive       uint32 = 0x6c69766e // 'livn'
)

var (
	macDefaultInProp    = macHALProp{macPropDefaultInputDevice, macPropScopeGlobal, 0}
	macDefaultOutProp   = macHALProp{macPropDefaultOutputDevice, macPropScopeGlobal, 0}
	macDeviceIsAliveKey = macHALProp{macPropDeviceIsAlive, macPropScopeGlobal, 0}
)

var macHAL struct {
	once    sync.Once
	ok      bool
	add     func(uint32, *macHALProp, uintptr, uintptr) int32
	remove  func(uint32, *macHALProp, uintptr, uintptr) int32
	routeCB uintptr
	aliveCB uintptr
}

func loadMacHAL() bool {
	macHAL.once.Do(func() {
		ca, err := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&macHAL.add, ca, "AudioObjectAddPropertyListener")
		purego.RegisterLibFunc(&macHAL.remove, ca, "AudioObjectRemovePropertyListener")
		macHAL.routeCB = purego.NewCallback(func(_, _ uint32, _ *macHALProp, id uintptr) int32 {
			if s := appleVoiceStreams.lookup(id); s != nil {
				go s.notifyRouteChange(driver.AudioRouteNewDevice)
			}
			return 0
		})
		macHAL.aliveCB = purego.NewCallback(func(_, _ uint32, _ *macHALProp, id uintptr) int32 {
			if s := appleVoiceStreams.lookup(id); s != nil {
				go func() {
					s.notifyRouteChange(driver.AudioRouteDeviceUnavailable)
					s.interrupt(ErrInterrupted)
				}()
			}
			return 0
		})
		macHAL.ok = true
	})
	return macHAL.ok
}

func isAppleVoiceUnsupported() bool { return false }

func checkAppleUsageDescription() error {
	if executable, ok := privacy.ResponsibleExecutable(); ok && !privacy.DeclaresUsage("NSMicrophoneUsageDescription") {
		return fmt.Errorf("%w: %s", ErrNoUsageDescription, executable)
	}
	return nil
}

func selectAppleDevices(unit uintptr, inputUID, outputUID string) error {
	if outputUID != "" {
		devID, ok := coreaudio.Find(outputUID, false)
		if !ok {
			return fmt.Errorf("%w: output %q", ErrNoDevice, outputUID)
		}
		if st := appleVoiceLib.set(unit, auPropCurrentDevice, auScopeGlobal, 0, unsafe.Pointer(&devID), 4); st != 0 {
			return fmt.Errorf("%w: select output device OSStatus %d", ErrNoDevice, st)
		}
	}
	if inputUID != "" {
		devID, ok := coreaudio.Find(inputUID, true)
		if !ok {
			return fmt.Errorf("%w: input %q", ErrNoDevice, inputUID)
		}
		// VoiceProcessingIO selects its input device via element 1 on macOS 10.15+.
		if st := appleVoiceLib.set(unit, auPropCurrentDevice, auScopeGlobal, 1, unsafe.Pointer(&devID), 4); st != 0 {
			return fmt.Errorf("%w: select input device OSStatus %d", ErrNoDevice, st)
		}
	}
	return nil
}

func watchAppleRoute(s *appleVoiceSession) func() {
	if !loadMacHAL() {
		return nil
	}
	var cleanups []func()
	add := func(obj uint32, prop *macHALProp, cb uintptr) {
		if macHAL.add(obj, prop, cb, s.id) == 0 {
			cleanups = append(cleanups, func() { macHAL.remove(obj, prop, cb, s.id) })
		}
	}
	if s.cfg.OutputDevice != "" {
		if devID, ok := coreaudio.Find(s.cfg.OutputDevice, false); ok {
			add(devID, &macDeviceIsAliveKey, macHAL.aliveCB)
		}
	} else {
		add(macAudioSysObj, &macDefaultOutProp, macHAL.routeCB)
	}
	if s.cfg.InputDevice != "" {
		if devID, ok := coreaudio.Find(s.cfg.InputDevice, true); ok {
			add(devID, &macDeviceIsAliveKey, macHAL.aliveCB)
		}
	} else {
		add(macAudioSysObj, &macDefaultInProp, macHAL.routeCB)
	}
	return func() {
		for _, fn := range cleanups {
			fn()
		}
	}
}

func holdAppleSession(time.Duration, OutputRoute) (func(), error) {
	return func() {}, nil
}

func setAppleOutputRoute(OutputRoute) error {
	return ErrRouteUnsupported
}
