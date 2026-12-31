package ui

import (
	"math"
	"testing"
	"time"
)

func TestDesktopOverscrollBounceHoldAndZeroLatencyRelease(t *testing.T) {
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		Scroll(c).Size(300, 200).TrackScroll(&scroll).Overscroll(OverscrollBounce).Children(func() {
			Box(c).Size(300, 800)
		})
	}, 400, 300)
	tt.Frame()

	// Jump to bottom first.
	scroll.Y = scroll.MaxY
	tt.Frame()
	if scroll.MaxY < 500 || scroll.Y < scroll.MaxY-0.5 {
		t.Fatalf("expected at bottom, got Y=%.2f MaxY=%.2f", scroll.Y, scroll.MaxY)
	}

	// Pull past bottom with trackpad Began -> Changed.
	tt.HostScrollPhase(100, 100, 0, 40, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	tt.HostScrollPhase(100, 100, 0, 60, ScrollPhaseChanged, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	tt.HostScrollPhase(100, 100, 0, 60, ScrollPhaseChanged, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)

	heldOver := scroll.OverY
	if heldOver <= 15 || heldOver >= desktopOverscrollMaxStretch {
		t.Fatalf("expected taut rubber-band pull in (15, %.0f), got %.2f", desktopOverscrollMaxStretch, heldOver)
	}

	// Hold fingers stationary for 500ms (with stationary 0-delta events): must NOT release early!
	for range 25 {
		tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseChanged, ScrollPhaseNone)
		tt.Advance(20 * time.Millisecond)
	}
	if math.Abs(float64(scroll.OverY-heldOver)) > 0.01 {
		t.Fatalf("overscroll released while fingers were still held: held=%.2f now=%.2f", heldOver, scroll.OverY)
	}

	// Release fingers: must spring back monotonically to 0 with zero reversals.
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)
	prev := scroll.OverY
	for i := range 35 {
		tt.Advance(16 * time.Millisecond)
		cur := scroll.OverY
		if cur > prev+0.05 {
			t.Fatalf("step %d: spring-back reversed upward %.3f -> %.3f", i, prev, cur)
		}
		if cur < -0.05 {
			t.Fatalf("step %d: spring-back overshot negative %.3f", i, cur)
		}
		prev = cur
	}
	if scroll.OverY != 0 {
		t.Fatalf("expected spring-back settled to 0, got %.3f", scroll.OverY)
	}

	// Now test pulling past top edge.
	scroll.Y = 0
	tt.Frame()
	tt.HostScrollPhase(100, 100, 0, -80, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	tt.HostScrollPhase(100, 100, 0, -80, ScrollPhaseChanged, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY >= -15 || scroll.OverY <= -desktopOverscrollMaxStretch {
		t.Fatalf("expected negative top pull, got %.2f", scroll.OverY)
	}
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)
	for range 35 {
		tt.Advance(16 * time.Millisecond)
	}
	if scroll.OverY != 0 {
		t.Fatalf("expected top spring-back settled to 0, got %.3f", scroll.OverY)
	}
}

func TestDesktopOverscrollBounceCatchMidReturnAndDriftRelease(t *testing.T) {
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		Scroll(c).Size(300, 200).TrackScroll(&scroll).Overscroll(OverscrollBounce).Children(func() {
			Box(c).Size(300, 800)
		})
	}, 400, 300)
	tt.Frame()

	scroll.Y = scroll.MaxY
	tt.Frame()

	// Pull past bottom and release.
	tt.HostScrollPhase(100, 100, 0, 160, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)

	// Step mid-way through spring-back.
	tt.Advance(48 * time.Millisecond)
	mid := scroll.OverY
	if mid <= 1 {
		t.Fatalf("expected mid-return OverY > 1, got %.2f", mid)
	}

	// Fingers lightly touch trackpad (MayBegin): catches without jumping.
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseMayBegin, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if math.Abs(float64(scroll.OverY-mid)) > 0.1 {
		t.Fatalf("MayBegin jumped from %.2f to %.2f", mid, scroll.OverY)
	}
	// Hold 200ms while caught.
	tt.Advance(200 * time.Millisecond)
	if math.Abs(float64(scroll.OverY-mid)) > 0.1 {
		t.Fatalf("caught bounce drifted from %.2f to %.2f", mid, scroll.OverY)
	}

	// Pointer drifts outside scroll container before Cancelled arrives: must still spring back!
	tt.HostScrollPhase(380, 280, 0, 0, ScrollPhaseCancelled, ScrollPhaseNone)
	tt.Advance(450 * time.Millisecond)
	if scroll.OverY != 0 {
		t.Fatalf("expected release after pointer drift to settle at 0, got %.3f", scroll.OverY)
	}
}

func TestDesktopOverscrollEdgeImpactOnlyNoManualPull(t *testing.T) {
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		Scroll(c).Size(300, 200).TrackScroll(&scroll).Overscroll(OverscrollEdge).Children(func() {
			Box(c).Size(300, 800)
		})
	}, 400, 300)
	tt.Frame()

	// 1. Already at bottom: manual over-pull AND momentum must stay strictly 0.
	scroll.Y = scroll.MaxY
	tt.Frame()
	tt.HostScrollPhase(100, 100, 0, 60, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	tt.HostScrollPhase(100, 100, 0, 60, ScrollPhaseChanged, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY != 0 {
		t.Fatalf("OverscrollEdge allowed manual pull at bottom: OverY=%.2f", scroll.OverY)
	}
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)
	tt.HostScrollPhase(100, 100, 0, 40, ScrollPhaseNone, ScrollPhaseBegan)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY != 0 {
		t.Fatalf("OverscrollEdge bounced when already resting at bottom: OverY=%.2f", scroll.OverY)
	}
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseNone, ScrollPhaseEnded)

	// 2. Scroll rapidly from mid-list into bottom: must rebound ONCE (<= desktopEdgeMaxPx) and settle.
	scroll.Y = scroll.MaxY - 80
	tt.Frame()
	tt.HostScrollPhase(100, 100, 0, 40, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)
	// Momentum slams through remaining 40px into bottom.
	tt.HostScrollPhase(100, 100, 0, 60, ScrollPhaseNone, ScrollPhaseBegan)
	tt.Advance(16 * time.Millisecond)

	var peak float32
	reversals := 0
	descending := false
	prev := scroll.OverY
	for i := range 35 {
		// Keep sending trailing momentum ticks: one-way latch must ignore them (0 jitter!).
		if i < 10 {
			tt.HostScrollPhase(100, 100, 0, float32(20-i*2), ScrollPhaseNone, ScrollPhaseChanged)
		}
		tt.Advance(16 * time.Millisecond)
		cur := scroll.OverY
		if cur > peak {
			peak = cur
		}
		if cur < prev-0.05 {
			descending = true
		} else if descending && cur > prev+0.05 {
			reversals++
		}
		prev = cur
	}
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseNone, ScrollPhaseEnded)
	if peak <= 2 || peak > desktopEdgeMaxPx+0.5 {
		t.Fatalf("OverscrollEdge impact peak = %.2f, want in (2, %.1f]", peak, desktopEdgeMaxPx)
	}
	if reversals != 0 {
		t.Fatalf("OverscrollEdge rebound reversed %d times (jitter)", reversals)
	}
	if scroll.OverY != 0 {
		t.Fatalf("OverscrollEdge did not settle to 0, got %.3f", scroll.OverY)
	}
}

func TestDesktopOverscrollShortContentDisallowed(t *testing.T) {
	for _, mode := range []OverscrollMode{OverscrollBounce, OverscrollEdge} {
		var scroll ScrollState
		tt := NewTester(func(c *Context) {
			Scroll(c).Size(300, 300).TrackScroll(&scroll).Overscroll(mode).Children(func() {
				Box(c).Size(300, 120)
			})
		}, 400, 400)
		tt.Frame()
		if scroll.MaxY != 0 {
			t.Fatalf("mode %d: expected MaxY==0, got %.2f", mode, scroll.MaxY)
		}
		tt.HostScrollPhase(100, 100, 0, 80, ScrollPhaseBegan, ScrollPhaseNone)
		tt.Advance(16 * time.Millisecond)
		tt.HostScrollPhase(100, 100, 0, 80, ScrollPhaseChanged, ScrollPhaseNone)
		tt.Advance(16 * time.Millisecond)
		if scroll.OverY != 0 {
			t.Fatalf("mode %d: short content must not overscroll, got OverY=%.2f", mode, scroll.OverY)
		}
		tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)
		tt.HostScrollPhase(100, 100, 0, 60, ScrollPhaseNone, ScrollPhaseBegan)
		tt.Advance(16 * time.Millisecond)
		if scroll.OverY != 0 {
			t.Fatalf("mode %d: short content must not momentum-bounce, got OverY=%.2f", mode, scroll.OverY)
		}
	}
}

func TestDesktopOverscrollListPaintOnlyFastPathAndAtEndInvariant(t *testing.T) {
	var list ListState
	scroll := ScrollState{PaintOnly: true}
	builds := 0
	tt := NewTester(func(c *Context) {
		builds++
		List(c, &list, 40, func(i int) {
			Box(c.Key(i)).FillWidth().Height(30)
		}).Size(300, 200).TrackScroll(&scroll).Overscroll(OverscrollBounce)
	}, 400, 300)

	list.ScrollToEnd()
	tt.Frame()
	tt.Frame()
	tt.Move(100, 100)
	if !list.PeekAtEnd() {
		t.Fatal("expected list at end before overscroll")
	}
	buildsBefore := builds

	// Pull past bottom and release while PaintOnly == true.
	tt.HostScrollPhase(100, 100, 0, 60, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	tt.HostScrollPhase(100, 100, 0, 80, ScrollPhaseChanged, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)

	if scroll.OverY <= 15 {
		t.Fatalf("expected PaintOnly list to overscroll, got OverY=%.2f", scroll.OverY)
	}
	if !list.PeekAtEnd() {
		t.Fatal("bottom overscroll must keep list.PeekAtEnd() == true")
	}

	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)
	for range 35 {
		tt.Advance(16 * time.Millisecond)
		if !list.PeekAtEnd() {
			t.Fatal("spring-back lost list.PeekAtEnd() == true")
		}
	}
	if scroll.OverY != 0 {
		t.Fatalf("expected list OverY settled to 0, got %.3f", scroll.OverY)
	}
	if builds != buildsBefore {
		t.Fatalf("expected zero full rebuilds on PaintOnly list overscroll+bounce, got %d extra builds", builds-buildsBefore)
	}
}

func TestDesktopOverscrollDriveScroll(t *testing.T) {
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		el := Scroll(c).Size(300, 200).TrackScroll(&scroll).Overscroll(OverscrollBounce).Children(func() {
			Box(c).Size(300, 800)
		})
		el.HandleInput(func(ev InputEvent) bool {
			if ev.Kind == InputScroll {
				return scroll.DriveScroll(ev)
			}
			return false
		})
	}, 400, 300)
	tt.Frame()

	scroll.Y = scroll.MaxY
	tt.Frame()

	tt.HostScrollPhase(100, 100, 0, 100, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY <= 15 {
		t.Fatalf("DriveScroll did not drive overscroll: OverY=%.2f", scroll.OverY)
	}
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)
	tt.Advance(450 * time.Millisecond)
	if scroll.OverY != 0 {
		t.Fatalf("DriveScroll did not spring back to 0: OverY=%.3f", scroll.OverY)
	}
}

func TestDesktopOverscrollReverseFlickReleaseNeverCrossesZero(t *testing.T) {
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		Scroll(c).Size(300, 200).TrackScroll(&scroll).Overscroll(OverscrollBounce).Children(func() {
			Box(c).Size(300, 800)
		})
	}, 400, 300)
	tt.Frame()

	// Arrive at bottom with a slight over-pull (+4 DIP), then flick sharply in
	// the reverse direction right before releasing.
	scroll.Y = scroll.MaxY - 40
	tt.Frame()
	tt.HostScrollPhase(100, 100, 0, 52, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY <= 0 || scroll.OverY >= 6 {
		t.Fatalf("expected slight positive bottom overscroll in (0, 6), got %.2f", scroll.OverY)
	}
	// Sharp reverse flick (pulls back slightly but remains positive, giving huge negative velY).
	tt.HostScrollPhase(100, 100, 0, -4, ScrollPhaseChanged, ScrollPhaseNone)
	tt.HostScrollPhase(100, 100, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)

	for i := range 35 {
		tt.Advance(16 * time.Millisecond)
		if scroll.OverY < 0 {
			t.Fatalf("step %d: reverse flick release crossed zero into negative OverY=%.3f", i, scroll.OverY)
		}
	}
	if scroll.OverY != 0 {
		t.Fatalf("expected settled at 0, got %.3f", scroll.OverY)
	}
}

func TestDesktopOverscrollNestedEdgeDoesNotClobberOuterBounce(t *testing.T) {
	var outerScroll, innerScroll ScrollState
	tt := NewTester(func(c *Context) {
		Scroll(c).Size(300, 200).TrackScroll(&outerScroll).Overscroll(OverscrollBounce).Children(func() {
			Column(c).FillWidth().Children(func() {
				Box(c).Size(300, 500)
				Scroll(c).Size(300, 120).TrackScroll(&innerScroll).Overscroll(OverscrollEdge).Children(func() {
					Box(c).Size(300, 400)
				})
			})
		})
	}, 400, 300)
	tt.Frame()

	outerScroll.Y = outerScroll.MaxY
	innerScroll.Y = innerScroll.MaxY
	tt.Frame()

	// Pull past bottom while pointer is over the inner OverscrollEdge container (already at bottom).
	tt.HostScrollPhase(100, 150, 0, 60, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	tt.HostScrollPhase(100, 150, 0, 60, ScrollPhaseChanged, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)

	held := outerScroll.OverY
	if held <= 15 {
		t.Fatalf("expected outer OverscrollBounce to pull past bottom, got %.2f", held)
	}
	if innerScroll.OverY != 0 {
		t.Fatalf("inner OverscrollEdge must not pull manually, got %.2f", innerScroll.OverY)
	}

	// Continue sending Changed events while holding: inner must NOT release outer prematurely!
	for range 10 {
		tt.HostScrollPhase(100, 150, 0, 0, ScrollPhaseChanged, ScrollPhaseNone)
		tt.Advance(20 * time.Millisecond)
	}
	if math.Abs(float64(outerScroll.OverY-held)) > 0.05 {
		t.Fatalf("nested OverscrollEdge prematurely released outer bounce: held=%.2f now=%.2f", held, outerScroll.OverY)
	}

	tt.HostScrollPhase(100, 150, 0, 0, ScrollPhaseEnded, ScrollPhaseNone)
	tt.Advance(450 * time.Millisecond)
	if outerScroll.OverY != 0 {
		t.Fatalf("expected outer settled to 0, got %.3f", outerScroll.OverY)
	}
}

func TestDesktopOverscrollClearedByProgrammaticListJumpAndWheel(t *testing.T) {
	var list ListState
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		List(c, &list, 40, func(i int) {
			Box(c.Key(i)).FillWidth().Height(30)
		}).Size(300, 200).TrackScroll(&scroll).Overscroll(OverscrollBounce)
	}, 400, 300)
	list.ScrollToEnd()
	tt.Frame()
	tt.Frame()

	// Pull past bottom.
	tt.HostScrollPhase(100, 100, 0, 100, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY <= 15 {
		t.Fatalf("expected overscroll before jump, got %.2f", scroll.OverY)
	}

	// Programmatic ListState.ScrollTo(0, Start) must clear overscroll cleanly.
	list.ScrollTo(0, Start)
	tt.Frame()
	if scroll.OverY != 0 {
		t.Fatalf("ListState.ScrollTo did not clear OverY: got %.2f", scroll.OverY)
	}

	// Pull past top, then use a non-precise mouse wheel: must clear overscroll cleanly.
	tt.HostScrollPhase(100, 100, 0, -100, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY >= -15 {
		t.Fatalf("expected negative top overscroll, got %.2f", scroll.OverY)
	}
	tt.Wheel(100, 100, 0, 80)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY != 0 {
		t.Fatalf("mouse wheel did not clear OverY: got %.2f", scroll.OverY)
	}
}

func TestDesktopOverscrollScrollBothHorizontalWhenVerticallyFitting(t *testing.T) {
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		ScrollBoth(c).Size(200, 200).TrackScroll(&scroll).Overscroll(OverscrollEdge).Children(func() {
			Box(c).Size(600, 120)
		})
	}, 300, 300)
	tt.Frame()
	if scroll.MaxY != 0 || scroll.MaxX < 300 {
		t.Fatalf("unexpected bounds MaxX=%.1f MaxY=%.1f", scroll.MaxX, scroll.MaxY)
	}

	tt.HostScrollPhase(100, 100, 80, 0, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if scroll.X < 79 {
		t.Fatalf("horizontal trackpad scroll blocked on ScrollBoth when MaxY==0: got X=%.2f", scroll.X)
	}
	if scroll.OverY != 0 {
		t.Fatalf("expected OverY==0, got %.2f", scroll.OverY)
	}
}

func TestDesktopOverscrollReduceMotionDisablesManualPull(t *testing.T) {
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		Scroll(c).Size(300, 200).TrackScroll(&scroll).Overscroll(OverscrollBounce).Children(func() {
			Box(c).Size(300, 800)
		})
	}, 400, 300)
	tt.SetPreferences(Preferences{ReduceMotion: true})
	tt.Frame()

	scroll.Y = scroll.MaxY
	tt.Frame()
	tt.HostScrollPhase(100, 100, 0, 120, ScrollPhaseBegan, ScrollPhaseNone)
	tt.Advance(16 * time.Millisecond)
	if scroll.OverY != 0 {
		t.Fatalf("ReduceMotion must disable manual overscroll pull, got OverY=%.2f", scroll.OverY)
	}
}
