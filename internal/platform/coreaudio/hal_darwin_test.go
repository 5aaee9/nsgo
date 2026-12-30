//go:build darwin && !ios

package coreaudio

import (
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
)

// TestDevicesLeaveOutPrivateAggregates makes a private aggregate of the first output, as a voice processing unit makes one, and checks that Devices lists neither it nor anything else that is not the HAL's, while the HAL lists it.
func TestDevicesLeaveOutPrivateAggregates(t *testing.T) {
	outputs := Devices(false)
	if len(outputs) == 0 {
		t.Skip("no output device")
	}
	ca, _ := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_NOW)
	cf, _ := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW)
	var (
		create      func(description uintptr, device *uint32) int32
		destroy     func(device uint32) int32
		newNumber   func(allocator uintptr, kind int, value unsafe.Pointer) uintptr
		newDict     func(allocator uintptr, keys, values *uintptr, count int, keyCallbacks, valueCallbacks uintptr) uintptr
		newArray    func(allocator uintptr, values *uintptr, count int, callbacks uintptr) uintptr
		keyCalls, _ = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks")
		valCalls, _ = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks")
		arrCalls, _ = purego.Dlsym(cf, "kCFTypeArrayCallBacks")
	)
	purego.RegisterLibFunc(&create, ca, "AudioHardwareCreateAggregateDevice")
	purego.RegisterLibFunc(&destroy, ca, "AudioHardwareDestroyAggregateDevice")
	purego.RegisterLibFunc(&newNumber, cf, "CFNumberCreate")
	purego.RegisterLibFunc(&newDict, cf, "CFDictionaryCreate")
	purego.RegisterLibFunc(&newArray, cf, "CFArrayCreate")
	text := func(s string) uintptr { return hal.newString(0, &append([]byte(s), 0)[0], utf8Encoding) }
	dict := func(keys, values []uintptr) uintptr {
		d := newDict(0, &keys[0], &values[0], len(keys), keyCalls, valCalls)
		for _, v := range append(keys, values...) {
			hal.release(v)
		}
		return d
	}
	sub := dict([]uintptr{text("uid")}, []uintptr{text(outputs[0].UID)})
	subs := newArray(0, &sub, 1, arrCalls)
	hal.release(sub)
	one := int32(1)
	description := dict(
		[]uintptr{text("uid"), text("name"), text("private"), text("subdevices")},
		[]uintptr{text("dev.nsgo.coreaudio-test"), text("NSGo Core Audio test"), newNumber(0, cfNumberSInt32, unsafe.Pointer(&one)), subs},
	)
	defer hal.release(description)
	var aggregate uint32
	if status := create(description, &aggregate); status != 0 {
		t.Skipf("AudioHardwareCreateAggregateDevice: %d", status)
	}
	defer destroy(aggregate)
	if !isPrivateAggregate(aggregate) {
		t.Errorf("isPrivateAggregate(%d) = false", aggregate)
	}
	for _, input := range []bool{false, true} {
		for _, d := range Devices(input) {
			if d.ID == aggregate {
				t.Errorf("Devices(%v) lists the private aggregate %+v", input, d)
			}
		}
	}
}
