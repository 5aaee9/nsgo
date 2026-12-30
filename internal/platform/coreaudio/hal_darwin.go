//go:build darwin && !ios

package coreaudio

import (
	"bytes"
	"structs"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

const (
	systemObject                = 1
	propDevices          uint32 = 0x64657623 // 'dev#'
	propDefaultInput     uint32 = 0x64496e20 // 'dIn '
	propDefaultOutput    uint32 = 0x644f7574 // 'dOut'
	propStreams          uint32 = 0x73746d23 // 'stm#'
	propDeviceUID        uint32 = 0x75696420 // 'uid '
	propName             uint32 = 0x6c6e616d // 'lnam'
	propTransportType    uint32 = 0x7472616e // 'tran'
	propComposition      uint32 = 0x61636f6d // 'acom'
	propActiveSubDevices uint32 = 0x61677270 // 'agrp'
	scopeGlobal          uint32 = 0x676c6f62 // 'glob'
	scopeInput           uint32 = 0x696e7074 // 'inpt'
	scopeOutput          uint32 = 0x6f757470 // 'outp'
	utf8Encoding         uint32 = 0x08000100
	cfNumberSInt32       int    = 3
)

// address is AudioObjectPropertyAddress.
type address struct {
	_        structs.HostLayout
	selector uint32
	scope    uint32
	element  uint32
}

var hal struct {
	once         sync.Once
	ok           bool
	size         func(object uint32, addr *address, qualifierSize uint32, qualifier unsafe.Pointer, size *uint32) int32
	get          func(object uint32, addr *address, qualifierSize uint32, qualifier unsafe.Pointer, size *uint32, data unsafe.Pointer) int32
	newString    func(allocator uintptr, text *byte, encoding uint32) uintptr
	stringLength func(text uintptr) int
	stringMax    func(length int, encoding uint32) int
	copyString   func(text uintptr, buffer *byte, size int, encoding uint32) bool
	dictValue    func(dict, key uintptr) uintptr
	typeID       func(object uintptr) uintptr
	booleanType  func() uintptr
	booleanValue func(boolean uintptr) bool
	numberType   func() uintptr
	numberValue  func(number uintptr, kind int, value unsafe.Pointer) bool
	release      func(object uintptr)
	// privateKey is kAudioAggregateDeviceIsPrivateKey, which an aggregate device's composition holds.
	privateKey uintptr
}

func load() bool {
	hal.once.Do(func() {
		ca, err := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_NOW)
		if err != nil {
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&hal.size, ca, "AudioObjectGetPropertyDataSize")
		purego.RegisterLibFunc(&hal.get, ca, "AudioObjectGetPropertyData")
		purego.RegisterLibFunc(&hal.newString, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&hal.stringLength, cf, "CFStringGetLength")
		purego.RegisterLibFunc(&hal.stringMax, cf, "CFStringGetMaximumSizeForEncoding")
		purego.RegisterLibFunc(&hal.copyString, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&hal.dictValue, cf, "CFDictionaryGetValue")
		purego.RegisterLibFunc(&hal.typeID, cf, "CFGetTypeID")
		purego.RegisterLibFunc(&hal.booleanType, cf, "CFBooleanGetTypeID")
		purego.RegisterLibFunc(&hal.booleanValue, cf, "CFBooleanGetValue")
		purego.RegisterLibFunc(&hal.numberType, cf, "CFNumberGetTypeID")
		purego.RegisterLibFunc(&hal.numberValue, cf, "CFNumberGetValue")
		purego.RegisterLibFunc(&hal.release, cf, "CFRelease")
		key := []byte("private\x00")
		hal.privateKey = hal.newString(0, &key[0], utf8Encoding)
		hal.ok = hal.privateKey != 0
	})
	return hal.ok
}

// Device is a HAL device the app can record from or play to.
type Device struct {
	// ID is the device's AudioObjectID, which lasts until it disconnects.
	ID uint32
	// UID is its kAudioDevicePropertyDeviceUID, which stays the same across connections and restarts.
	UID     string
	Name    string
	Kind    driver.AudioDeviceKind
	Default bool
}

// Devices lists the HAL's inputs, or its outputs, in the HAL's order, nil when it does not answer. It leaves out private aggregate devices, which only the process that made them sees, such as the one a voice processing unit makes, and the input streams such a unit adds to output devices.
func Devices(input bool) []Device {
	if !load() {
		return nil
	}
	ids := uint32s(systemObject, propDevices, scopeGlobal)
	if len(ids) == 0 {
		return nil
	}
	scope, defaultProp := scopeOutput, propDefaultOutput
	if input {
		scope, defaultProp = scopeInput, propDefaultInput
	}
	defaultID := uint32Value(systemObject, defaultProp)
	var devices []Device
	for _, id := range ids {
		transport := uint32Value(id, propTransportType)
		if transport == transportAggregate && isPrivateAggregate(id) {
			continue
		}
		if input && inputStreams(id, ids, true) == 0 || !input && len(uint32s(id, propStreams, scope)) == 0 {
			continue
		}
		uid := stringValue(id, propDeviceUID)
		if uid == "" {
			continue
		}
		name := stringValue(id, propName)
		if name == "" {
			name = uid
		}
		devices = append(devices, Device{ID: id, UID: uid, Name: name, Kind: kindOf(transport), Default: id == defaultID})
	}
	return devices
}

// Find returns the ID of the input, or output, that Devices lists with uid.
func Find(uid string, input bool) (uint32, bool) {
	for _, d := range Devices(input) {
		if d.UID == uid {
			return d.ID, true
		}
	}
	return 0, false
}

// inputStreams counts a device's own input streams; an aggregate device's are its sub-devices', as voice processing reuses its stream IDs.
func inputStreams(id uint32, devices []uint32, top bool) int {
	if top {
		if subs := uint32s(id, propActiveSubDevices, scopeGlobal); len(subs) > 0 {
			n := 0
			for _, sub := range subs {
				if sub != 0 {
					n += inputStreams(sub, devices, false)
				}
			}
			return n
		}
	}
	return len(ownStreams(id, uint32s(id, propStreams, scopeInput), devices))
}

func isPrivateAggregate(id uint32) bool {
	var dict uintptr
	size := uint32(unsafe.Sizeof(dict))
	if hal.get(id, &address{selector: propComposition, scope: scopeGlobal}, 0, nil, &size, unsafe.Pointer(&dict)) != 0 || dict == 0 {
		return false
	}
	defer hal.release(dict)
	v := hal.dictValue(dict, hal.privateKey)
	if v == 0 {
		return false
	}
	switch hal.typeID(v) {
	case hal.booleanType():
		return hal.booleanValue(v)
	case hal.numberType():
		var n int32
		return hal.numberValue(v, cfNumberSInt32, unsafe.Pointer(&n)) && n != 0
	}
	return false
}

func uint32s(object, selector, scope uint32) []uint32 {
	addr := &address{selector: selector, scope: scope}
	var size uint32
	if hal.size(object, addr, 0, nil, &size) != 0 || size < 4 {
		return nil
	}
	ids := make([]uint32, size/4)
	if hal.get(object, addr, 0, nil, &size, unsafe.Pointer(&ids[0])) != 0 {
		return nil
	}
	return ids[:size/4]
}

func uint32Value(object, selector uint32) uint32 {
	var v uint32
	size := uint32(4)
	if hal.get(object, &address{selector: selector, scope: scopeGlobal}, 0, nil, &size, unsafe.Pointer(&v)) != 0 {
		return 0
	}
	return v
}

func stringValue(object, selector uint32) string {
	var text uintptr
	size := uint32(unsafe.Sizeof(text))
	if hal.get(object, &address{selector: selector, scope: scopeGlobal}, 0, nil, &size, unsafe.Pointer(&text)) != 0 || text == 0 {
		return ""
	}
	defer hal.release(text)
	buf := make([]byte, hal.stringMax(hal.stringLength(text), utf8Encoding)+1)
	if !hal.copyString(text, &buf[0], len(buf), utf8Encoding) {
		return ""
	}
	if before, _, ok := bytes.Cut(buf, []byte{0}); ok {
		return string(before)
	}
	return string(buf)
}
