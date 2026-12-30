// Package audiokind tells what sort of device an audio input or output is from what a sound server or system says of it, for the backends that list devices on Linux and Windows.
package audiokind

import (
	"strings"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Pulse returns the kind of a PulseAudio or PipeWire sink or source from its property list, which prop reads, "" for a property it lacks.
func Pulse(prop func(key string) string) driver.AudioDeviceKind {
	switch prop("device.class") {
	case "abstract", "filter":
		return driver.AudioDeviceVirtual
	}
	if prop("node.virtual") == "true" {
		return driver.AudioDeviceVirtual
	}
	bus := prop("device.bus")
	switch bus {
	case "usb":
		return driver.AudioDeviceUSB
	case "bluetooth":
		return driver.AudioDeviceBluetooth
	}
	if strings.HasPrefix(prop("device.profile.name"), "hdmi") {
		return driver.AudioDeviceDisplay
	}
	switch prop("device.form_factor") {
	case "internal":
		return driver.AudioDeviceBuiltIn
	case "headset", "headphone", "hands-free", "handset":
		return driver.AudioDeviceWired
	}
	switch bus {
	case "pci", "platform", "isa":
		return driver.AudioDeviceBuiltIn
	}
	return driver.AudioDeviceUnknown
}

// The EndpointFormFactor values Windows gives PKEY_AudioEndpoint_FormFactor.
const (
	formLineLevel    = 2
	formHeadphones   = 3
	formHeadset      = 5
	formHandset      = 6
	formDisplayAudio = 9
)

// Windows returns the kind of an audio endpoint from its PKEY_AudioEndpoint_FormFactor, when it has one, and its adapter's PKEY_Device_EnumeratorName, the bus Windows found it on.
func Windows(formFactor uint32, hasFormFactor bool, enumerator string) driver.AudioDeviceKind {
	enumerator = strings.ToUpper(enumerator)
	switch {
	case enumerator == "USB":
		return driver.AudioDeviceUSB
	case strings.HasPrefix(enumerator, "BTH"):
		return driver.AudioDeviceBluetooth
	case enumerator == "ROOT":
		return driver.AudioDeviceVirtual
	}
	if hasFormFactor {
		switch formFactor {
		case formDisplayAudio:
			return driver.AudioDeviceDisplay
		case formHeadphones, formHeadset, formHandset, formLineLevel:
			return driver.AudioDeviceWired
		}
	}
	switch enumerator {
	case "HDAUDIO", "INTELAUDIO", "PCI", "ACPI":
		return driver.AudioDeviceBuiltIn
	}
	return driver.AudioDeviceUnknown
}
