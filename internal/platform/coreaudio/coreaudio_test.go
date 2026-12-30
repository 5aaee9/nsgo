package coreaudio

import (
	"slices"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
)

// TestOwnStreamsDropsVoiceProcessingTaps lays out object IDs as macOS 15 gave them with a voice processing unit running: the speaker (86) holds its output stream and a tap made after the aggregate device (98), which must not make it an input.
func TestOwnStreamsDropsVoiceProcessingTaps(t *testing.T) {
	devices := []uint32{93, 45, 86, 98}
	if got := ownStreams(86, []uint32{99}, devices); len(got) != 0 {
		t.Errorf("speaker's tap kept: %v", got)
	}
	if got := ownStreams(93, []uint32{94}, devices); !slices.Equal(got, []uint32{94}) {
		t.Errorf("microphone's own stream = %v, want [94]", got)
	}
	if got := ownStreams(98, []uint32{100, 101}, devices); !slices.Equal(got, []uint32{100, 101}) {
		t.Errorf("last device's streams = %v, want [100 101]", got)
	}
}

func TestKindOfTransport(t *testing.T) {
	for transport, want := range map[uint32]driver.AudioDeviceKind{
		transportBuiltIn:     driver.AudioDeviceBuiltIn,
		transportVirtual:     driver.AudioDeviceVirtual,
		transportAggregate:   driver.AudioDeviceVirtual,
		transportUSB:         driver.AudioDeviceUSB,
		transportBluetoothLE: driver.AudioDeviceBluetooth,
		transportDisplayPort: driver.AudioDeviceDisplay,
		0x61697270:           driver.AudioDeviceUnknown, // 'airp', AirPlay
	} {
		if got := kindOf(transport); got != want {
			t.Errorf("kindOf(%#x) = %v, want %v", transport, got, want)
		}
	}
}
