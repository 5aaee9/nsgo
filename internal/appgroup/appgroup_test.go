package appgroup

import "testing"

func TestResolve(t *testing.T) {
	for _, tc := range []struct {
		configured  string
		provisioned []string
		want        string
	}{
		{"group.dev.example.app", nil, "group.dev.example.app"},
		{"group.dev.example.app", []string{"group.dev.example.app.ABCDE12345"}, "group.dev.example.app.ABCDE12345"},
		{"group.dev.example.app", []string{"group.dev.example.app"}, "group.dev.example.app"},
		// Another app's group, or one under the configured group's name, is not this one.
		{"group.dev.example.app", []string{"group.dev.example.other.ABCDE12345", "group.dev.example.app.share.ABCDE12345"}, "group.dev.example.app"},
		{"group.dev.example.app", []string{"group.dev.example.other.ABCDE12345", "group.dev.example.app.ABCDE12345"}, "group.dev.example.app.ABCDE12345"},
	} {
		if got := Resolve(tc.configured, tc.provisioned); got != tc.want {
			t.Errorf("Resolve(%q, %q) = %q, want %q", tc.configured, tc.provisioned, got, tc.want)
		}
	}
}
