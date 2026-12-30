package android

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// TestAudioDeviceKindsMatchJava checks that the kinds Audio.java reports for the devices it lists are the driver's.
func TestAudioDeviceKindsMatchJava(t *testing.T) {
	testhost.RequireSource(t)
	java, err := os.ReadFile(filepath.Join("java", "dev", "oneo", "nsgo", "Audio.java"))
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]int{}
	for _, m := range regexp.MustCompile(`\bKIND_(\w+) = (\d+)`).FindAllStringSubmatch(string(java), -1) {
		values[m[1]], _ = strconv.Atoi(m[2])
	}
	for name, want := range map[string]driver.AudioDeviceKind{
		"UNKNOWN":   driver.AudioDeviceUnknown,
		"BUILTIN":   driver.AudioDeviceBuiltIn,
		"EARPIECE":  driver.AudioDeviceEarpiece,
		"WIRED":     driver.AudioDeviceWired,
		"USB":       driver.AudioDeviceUSB,
		"BLUETOOTH": driver.AudioDeviceBluetooth,
		"DISPLAY":   driver.AudioDeviceDisplay,
	} {
		if got, ok := values[name]; !ok || got != int(want) {
			t.Errorf("Audio.java's KIND_%s is %d (found %v), the driver's %d", name, got, ok, want)
		}
	}
}
