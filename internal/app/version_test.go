package app

import (
	"runtime/debug"
	"testing"
)

func TestVersionFrom(t *testing.T) {
	withMain := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: v}}
	}
	tests := []struct {
		name    string
		stamped string
		info    *debug.BuildInfo
		ok      bool
		want    string
	}{
		{"stamped wins over module version", "v0.2.0", withMain("v0.1.0"), true, "v0.2.0"},
		{"go install uses module version", "dev", withMain("v0.1.0"), true, "v0.1.0"},
		{"(devel) stays dev", "dev", withMain("(devel)"), true, "dev"},
		{"no build info stays dev", "dev", nil, false, "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := versionFrom(tt.stamped, tt.info, tt.ok); got != tt.want {
				t.Errorf("versionFrom(%q) = %q, want %q", tt.stamped, got, tt.want)
			}
		})
	}
}
