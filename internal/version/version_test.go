package version_test

import (
	"testing"

	"github.com/VictorArsjad/tardis/internal/testkit"
	"github.com/VictorArsjad/tardis/internal/version"
)

func TestCONN10_VersionLogoGolden(t *testing.T) {
	got := version.Text("1.2.3", map[string]string{"TERM": "xterm-256color", "LANG": "en_US.UTF-8"})
	testkit.Golden(t, "testdata/version_logo.golden", got)
}

func TestCONN10_VersionASCIIGolden(t *testing.T) {
	got := version.Text("1.2.3", map[string]string{"TERM": "dumb", "LANG": "en_US.UTF-8"})
	testkit.Golden(t, "testdata/version_ascii.golden", got)
}

func TestCONN10_ASCIIOnlyDetection(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"utf8 xterm", map[string]string{"TERM": "xterm", "LANG": "en_US.UTF-8"}, false},
		{"TERM unset, utf8", map[string]string{"LANG": "C.UTF-8"}, false},
		{"dumb", map[string]string{"TERM": "dumb", "LANG": "en_US.UTF-8"}, true},
		{"C locale", map[string]string{"TERM": "xterm", "LANG": "C"}, true},
		{"POSIX via LC_ALL", map[string]string{"TERM": "xterm", "LC_ALL": "POSIX", "LANG": "en_US.UTF-8"}, true},
		{"LC_ALL beats LANG", map[string]string{"LC_ALL": "en_US.UTF-8", "LANG": "C"}, false},
		{"LC_CTYPE beats LANG", map[string]string{"LC_CTYPE": "en_US.utf8", "LANG": "C"}, false},
		{"latin1", map[string]string{"LANG": "en_US.ISO-8859-1"}, true},
		{"no locale at all", map[string]string{"TERM": "xterm"}, true},
		{"lowercase utf-8", map[string]string{"LANG": "de_DE.utf-8"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := version.ASCIIOnly(tt.env); got != tt.want {
				t.Errorf("ASCIIOnly(%v) = %v, want %v", tt.env, got, tt.want)
			}
		})
	}
}

func TestCONN10_DefaultVersionIsDev(t *testing.T) {
	if version.Version != "dev" {
		t.Errorf("default Version = %q, want dev (overridden with -ldflags -X)", version.Version)
	}
}
