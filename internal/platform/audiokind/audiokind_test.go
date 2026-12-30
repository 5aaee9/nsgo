package audiokind

import (
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestPulse(t *testing.T) {
	for _, c := range []struct {
		props map[string]string
		want  driver.AudioDeviceKind
	}{
		{map[string]string{"device.bus": "pci", "device.form_factor": "internal"}, driver.AudioDeviceBuiltIn},
		{map[string]string{"device.bus": "pci"}, driver.AudioDeviceBuiltIn},
		{map[string]string{"device.bus": "pci", "device.profile.name": "hdmi-stereo"}, driver.AudioDeviceDisplay},
		{map[string]string{"device.bus": "pci", "device.form_factor": "headset"}, driver.AudioDeviceWired},
		{map[string]string{"device.bus": "usb", "device.form_factor": "headset"}, driver.AudioDeviceUSB},
		{map[string]string{"device.bus": "bluetooth", "device.form_factor": "headset"}, driver.AudioDeviceBluetooth},
		{map[string]string{"device.class": "abstract"}, driver.AudioDeviceVirtual},
		{map[string]string{"device.class": "filter", "device.bus": "pci"}, driver.AudioDeviceVirtual},
		{map[string]string{"node.virtual": "true"}, driver.AudioDeviceVirtual},
		{nil, driver.AudioDeviceUnknown},
	} {
		if got := Pulse(func(k string) string { return c.props[k] }); got != c.want {
			t.Errorf("Pulse(%v) = %v, want %v", c.props, got, c.want)
		}
	}
}

func TestWindows(t *testing.T) {
	for _, c := range []struct {
		form       uint32
		hasForm    bool
		enumerator string
		want       driver.AudioDeviceKind
	}{
		{1, true, "HDAUDIO", driver.AudioDeviceBuiltIn},
		{formHeadphones, true, "HDAUDIO", driver.AudioDeviceWired},
		{formDisplayAudio, true, "HDAUDIO", driver.AudioDeviceDisplay},
		{formHeadset, true, "USB", driver.AudioDeviceUSB},
		{formHeadset, true, "BTHHFENUM", driver.AudioDeviceBluetooth},
		{1, true, "BTHENUM", driver.AudioDeviceBluetooth},
		{1, true, "ROOT", driver.AudioDeviceVirtual},
		{0, false, "", driver.AudioDeviceUnknown},
	} {
		if got := Windows(c.form, c.hasForm, c.enumerator); got != c.want {
			t.Errorf("Windows(%d, %v, %q) = %v, want %v", c.form, c.hasForm, c.enumerator, got, c.want)
		}
	}
}
