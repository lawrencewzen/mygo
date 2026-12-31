//go:build darwin

package darwin

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestDarwinScrollPhaseMapping(t *testing.T) {
	cases := []struct {
		raw  int
		want platform.ScrollPhase
	}{
		{0, platform.ScrollPhaseNone},
		{1 << 5, platform.ScrollPhaseMayBegin},
		{1 << 0, platform.ScrollPhaseBegan},
		{1 << 1, platform.ScrollPhaseChanged}, // NSEventPhaseStationary
		{1 << 2, platform.ScrollPhaseChanged}, // NSEventPhaseChanged
		{1 << 3, platform.ScrollPhaseEnded},
		{1 << 4, platform.ScrollPhaseCancelled},
	}
	for _, tc := range cases {
		if got := darwinScrollPhase(tc.raw); got != tc.want {
			t.Errorf("darwinScrollPhase(%d) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}
