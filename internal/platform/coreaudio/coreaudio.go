// Package coreaudio lists macOS's Core Audio HAL devices for microphone, audio and voice, as one list: what each sees as an input or an output, and what sort of device it is.
package coreaudio

import (
	"slices"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// The HAL's kAudioDeviceTransportType values that say what sort of device one is.
const (
	transportBuiltIn       uint32 = 0x626c746e // 'bltn'
	transportAggregate     uint32 = 0x67727570 // 'grup'
	transportAutoAggregate uint32 = 0x66677270 // 'fgrp'
	transportVirtual       uint32 = 0x76697274 // 'virt'
	transportUSB           uint32 = 0x75736220 // 'usb '
	transportBluetooth     uint32 = 0x626c7565 // 'blue'
	transportBluetoothLE   uint32 = 0x626c6561 // 'blea'
	transportHDMI          uint32 = 0x68646d69 // 'hdmi'
	transportDisplayPort   uint32 = 0x64707274 // 'dprt'
)

func kindOf(transport uint32) driver.AudioDeviceKind {
	switch transport {
	case transportBuiltIn:
		return driver.AudioDeviceBuiltIn
	case transportAggregate, transportAutoAggregate, transportVirtual:
		return driver.AudioDeviceVirtual
	case transportUSB:
		return driver.AudioDeviceUSB
	case transportBluetooth, transportBluetoothLE:
		return driver.AudioDeviceBluetooth
	case transportHDMI, transportDisplayPort:
		return driver.AudioDeviceDisplay
	}
	return driver.AudioDeviceUnknown
}

// ownStreams returns those of a device's input streams that the device made itself. While a voice processing unit runs, the HAL gives every output device an input stream that taps its output, so a speaker would list as a microphone. No property of the stream tells it apart: its terminal type is often unknown, but so is a real input's, such as an iPhone's microphone over Continuity or some USB interfaces' (Firefox bug 1890186). Its object ID does: a device's own streams' IDs come after the device's and before the next device's, and a tap's after voice processing's aggregate device's. Firefox lists inputs by the same rule (cubeb-coreaudio-rs, get_device_streams).
func ownStreams(device uint32, streams, devices []uint32) []uint32 {
	sorted := slices.Sorted(slices.Values(devices))
	next := uint32(0)
	if i, ok := slices.BinarySearch(sorted, device); ok && i+1 < len(sorted) {
		next = sorted[i+1]
	}
	var own []uint32
	for _, s := range streams {
		if s > device && (next == 0 || s < next) {
			own = append(own, s)
		}
	}
	return own
}
