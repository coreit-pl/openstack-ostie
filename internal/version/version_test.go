// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 coreIT.pl

package version

import (
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	bi := &debug.BuildInfo{
		Main: debug.Module{Version: "v1.2.3"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "0123456789abcdef"},
			{Key: "vcs.time", Value: "2026-12-17T10:00:00Z"},
		},
	}
	devel := &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}

	tests := []struct {
		name                  string
		version, commit, date string
		bi                    *debug.BuildInfo
		want                  string
	}{
		{"ldflags win", "1.0.0", "abc1234", "2026-01-01", bi, "1.0.0 (abc1234, 2026-01-01)"},
		{"build info", "", "", "", bi, "v1.2.3 (0123456, 2026-12-17T10:00:00Z)"},
		{"devel build", "", "", "", devel, "dev"},
		{"no build info", "", "", "", nil, "dev"},
		{"commit only", "1.0.0", "abc1234", "", nil, "1.0.0 (abc1234)"},
		{"date only", "1.0.0", "", "2026-01-01", nil, "1.0.0 (2026-01-01)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolve(tt.version, tt.commit, tt.date, tt.bi).String(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestGet(t *testing.T) {
	if Get().Version == "" {
		t.Error("empty version")
	}
}
