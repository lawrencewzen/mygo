package ui

import "testing"

func TestPruneSkipsFullSweepOnSteadyRetainedFrames(t *testing.T) {
	showList := true
	showExtra := true
	var s ListState
	s.Retain = 5

	tt := NewTester(func(c *Context) {
		Column(c).Height(200).Children(func() {
			if showExtra {
				Text(c.Key("extra"), "extra-panel")
			}
			if showList {
				List(c.Key("prune-list"), &s, 50).Grow(1).Rows(func(row ListRow) {
					Box(row.Context).Height(40).Children(func() {
						Textf(row.Context, "Row %d", row.Index)
					})
				})
			}
		})
	}, 200, 200)

	// Scroll down so rows 0..2 are retained off-screen (nbuilt < len(states)).
	tt.Scroll(100, 100, 0, 200)
	tt.Frame()
	if len(tt.rt.kept) == 0 || tt.rt.nbuilt >= len(tt.rt.states) {
		t.Fatalf("expected retained states: len(kept)=%d nbuilt=%d len(states)=%d",
			len(tt.rt.kept), tt.rt.nbuilt, len(tt.rt.states))
	}
	retainedCount := len(tt.rt.states)

	// Steady frames with unchanged kept set keep all retained states.
	for range 5 {
		tt.Frame()
		if len(tt.rt.states) != retainedCount {
			t.Fatalf("steady frame state count = %d, want %d", len(tt.rt.states), retainedCount)
		}
	}

	// Unmounting a sibling outside the list still prunes it immediately on steady fast path.
	showExtra = false
	tt.Frame()
	if len(tt.rt.states) >= retainedCount {
		t.Fatalf("unmounting extra sibling did not prune its state: got %d, was %d", len(tt.rt.states), retainedCount)
	}

	// Unmounting the list clears rt.kept and triggers full sweep cleanup with zero leaks.
	showList = false
	tt.Frame()
	if len(tt.rt.kept) != 0 {
		t.Fatalf("expected empty rt.kept after unmounting list, got %d", len(tt.rt.kept))
	}
	if len(tt.rt.states) != tt.rt.nbuilt {
		t.Fatalf("leaked unmounted retained states: len(states)=%d, nbuilt=%d", len(tt.rt.states), tt.rt.nbuilt)
	}
}
