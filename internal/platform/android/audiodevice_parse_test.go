//go:build android || nsgoandroidhost

package android

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

func TestParseAndroidOutputDevices(t *testing.T) {
	got := parseAndroidOutputDevices("1\t\t0\t2\n2\t\t0\t1\n7:AA:BB\tPixel Buds\t1\t5\n")
	want := []driver.AudioOutputDevice{
		{ID: "1", Kind: driver.AudioDeviceEarpiece},
		{ID: "2", Kind: driver.AudioDeviceBuiltIn},
		{ID: "7:AA:BB", Name: "Pixel Buds", Kind: driver.AudioDeviceBluetooth, Default: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("parseAndroidOutputDevices = %+v, want %+v", got, want)
	}
}
