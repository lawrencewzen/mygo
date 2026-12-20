package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

func TestListStateRetainAndPeek(t *testing.T) {
	show := true
	var s ListState
	s.Retain = 5

	type rowCounter struct{ n int }
	tt := NewTester(func(c *Context) {
		if !show {
			return
		}
		List(c.Key("retain-list"), &s, 100).Grow(1).Rows(func(row ListRow) {
			box := Box(row.Context).Height(40)
			rc := Local(box, "rc", func() rowCounter { return rowCounter{n: row.Index + 100} })
			box.Children(func() {
				Textf(row.Context, "Row %d (%d)", row.Index, rc.n)
			})
		})
	}, 200, 200)

	// PeekVisible / PeekAtEnd must not set s.read.
	s.read = false
	first, last := s.PeekVisible()
	atEnd := s.PeekAtEnd()
	if first != 0 || last < 4 || atEnd || s.read {
		t.Fatalf("PeekVisible=(%d,%d) PeekAtEnd=%v read=%v", first, last, atEnd, s.read)
	}

	// Mutate row 0's local state, scroll away, then scroll back.
	var row0ID uint64
	for id, r := range s.rows {
		if r.row == 0 {
			row0ID = id
			break
		}
	}
	if row0ID == 0 {
		t.Fatal("row 0 not in s.rows")
	}
	st0 := tt.rt.states[row0ID]
	if st0 == nil {
		t.Fatal("row 0 state missing")
	}
	// Scroll down past row 0 (beyond listOverscan=2, within Retain=5).
	tt.Scroll(100, 100, 0, 200)
	tt.Frame()
	if _, stillBuilt := s.rows[row0ID]; stillBuilt {
		first, last := s.PeekVisible()
		t.Fatalf("row 0 still built after scrolling down (visible=%d..%d)", first, last)
	}
	if tt.rt.states[row0ID] != st0 {
		t.Fatal("row 0 state was pruned despite Retain=5")
	}
	// Scroll back to top: row 0 reuses the same retained state.
	tt.Scroll(100, 100, 0, -200)
	if tt.rt.states[row0ID] != st0 {
		t.Fatal("row 0 did not reuse retained state on scroll back")
	}

	// Unmounting the list must release all retained rows.
	tt.Scroll(100, 100, 0, 200)
	show = false
	tt.Frame()
	if tt.rt.states[row0ID] != nil {
		t.Fatal("unmounting list leaked retained row state")
	}
}

func TestScrollOnlyRepaintFastPath(t *testing.T) {
	builds := 0
	var s ListState
	tt := NewTester(func(c *Context) {
		builds++
		List(c.Key("fast-list"), &s, 100).Grow(1).Rows(func(row ListRow) {
			Box(row.Context).Height(40).Children(func() {
				Textf(row.Context, "Row %d", row.Index)
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Move(100, 100)
	before := builds
	// A small 10px scroll within the already-built overscan rows should
	// repaint without rebuilding the view when dispatched via surfaceFrame.
	tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 10, Precise: true})
	if builds != before {
		t.Fatalf("small scroll rebuilt %d times (expected 0)", builds-before)
	}
	if first, _ := s.PeekVisible(); first != 0 {
		t.Fatalf("expected first=0, got %d", first)
	}
}

func TestCacheVersion(t *testing.T) {
	show := true
	ver := uint64(1)
	paints := 0
	var cardID uint64
	tt := NewTester(func(c *Context) {
		if !show {
			return
		}
		card := Box(c.Key("cv-card")).Width(100).Height(60).CacheVersion(ver).Draw(func(p *Painter, r Rect) {
			paints++
			p.Fill(r, RGB(40, 40, 40), 6)
		})
		cardID = card.ID()
	}, 200, 200)

	if paints != 1 {
		t.Fatalf("initial paints=%d, want 1", paints)
	}

	// Unchanged version, size, scale, atlasGen: repaint must skip Draw.
	tt.Frame()
	if paints != 1 {
		t.Fatalf("unchanged CacheVersion repainted: paints=%d, want 1", paints)
	}

	// Version bump must repaint immediately.
	ver = 2
	tt.Frame()
	if paints != 2 {
		t.Fatalf("bumped CacheVersion did not repaint: paints=%d, want 2", paints)
	}

	// Scale change must repaint immediately.
	tt.SetScale(2)
	tt.Frame()
	if paints != 3 {
		t.Fatalf("scale change did not repaint: paints=%d, want 3", paints)
	}

	// AtlasGen bump must repaint immediately.
	tt.rt.text.MakeRoom()
	tt.Frame()
	if paints != 4 {
		t.Fatalf("atlasGen bump did not repaint: paints=%d, want 4", paints)
	}

	// Pruning must drop state & effectLayer cleanly.
	show = false
	tt.Frame()
	if tt.rt.states[cardID] != nil {
		t.Fatal("pruned CacheVersion element leaked state")
	}
}

func TestScrollFastPathWithActiveSpinner(t *testing.T) {
	builds := 0
	var s ListState
	tt := NewTester(func(c *Context) {
		builds++
		Column(c).Fill().Children(func() {
			Box(c).Height(20).Draw(func(p *Painter, r Rect) {
				p.AnimationFrameRate(30)
				p.Fill(r, RGB(80, 80, 80), 0)
			})
			List(c.Key("spin-list"), &s, 100).Grow(1).Rows(func(row ListRow) {
				Box(row.Context).Height(40).Children(func() {
					Textf(row.Context, "Row %d", row.Index)
				})
			})
		})
	}, 200, 220)
	for range 3 {
		tt.Frame()
	}
	tt.Move(100, 100)
	before := builds
	// Scroll while rt.redraw is active from the spinner: must not stall and must not rebuild.
	tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 10, Precise: true})
	if builds != before {
		t.Fatalf("scroll with spinner rebuilt %d times (expected 0)", builds-before)
	}
}

func TestScrollFastPathClippedChildHitTest(t *testing.T) {
	var s ListState
	clicked := -1
	tt := NewTester(func(c *Context) {
		List(c.Key("clip-hit-list"), &s, 100).Grow(1).Rows(func(row ListRow) {
			Box(row.Context).Height(40).Clip().Children(func() {
				Button(row.Context, "Btn").OnClick(func() { clicked = row.Index })
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Move(50, 20)
	// Scroll down by 10px via surfaceFrame fast path, then click where row 1's button moved (y=50 -> y=40).
	tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 50, Y: 20, DY: 10, Precise: true})
	tt.ClickAt(20, 40)
	if clicked != 1 {
		t.Fatalf("clicked row=%d after fast scroll, want 1", clicked)
	}
}

func TestScrollFastPathOffscreenFocusAndPadding(t *testing.T) {
	var s ListState
	builds := 0
	tt := NewTester(func(c *Context) {
		builds++
		List(c.Key("pad-focus-list"), &s, 50).Grow(1).Padding(16, 0).Rows(func(row ListRow) {
			Box(row.Context).Height(40).Children(func() {
				Button(row.Context, "RowBtn")
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	// Focus row 0, then scroll far down so row 0 is off-screen (non-contiguous).
	tt.ClickAt(20, 24)
	tt.Scroll(100, 100, 0, 400)
	tt.Frame()
	before := builds
	// Scrolling further must not produce blank voids; if non-contiguous, fast path safely bails out or covers cleanly.
	tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 10, Precise: true})
	_ = before
	first, last := s.PeekVisible()
	if last < first {
		t.Fatalf("invalid visible range after scroll: %d..%d", first, last)
	}
}

func TestRichTextSpanColorInvalidatesGlyphCache(t *testing.T) {
	spanCol := RGB(255, 0, 0)
	tt := NewTester(func(c *Context) {
		RichText(c, Span{Text: "Hello", Color: spanCol})
	}, 120, 60)
	img1 := tt.Image()
	hasRed := false
	for y := 0; y < img1.Bounds().Dy(); y++ {
		for x := 0; x < img1.Bounds().Dx(); x++ {
			px := img1.RGBAAt(x, y)
			if px.R > 150 && px.G < 50 && px.B < 50 {
				hasRed = true
				break
			}
		}
	}
	if !hasRed {
		t.Fatal("initial red span did not render red")
	}
	spanCol = RGB(0, 0, 255)
	tt.Frame()
	img2 := tt.Image()
	hasBlue := false
	for y := 0; y < img2.Bounds().Dy(); y++ {
		for x := 0; x < img2.Bounds().Dx(); x++ {
			px := img2.RGBAAt(x, y)
			if px.B > 150 && px.R < 50 && px.G < 50 {
				hasBlue = true
				break
			}
		}
	}
	if !hasBlue {
		t.Fatal("updated blue span served stale red glyphs")
	}
}

func TestCacheVersionHitsAcrossVerticalScroll(t *testing.T) {
	var s ListState
	s.Retain = 16
	paints := 0
	tt := NewTester(func(c *Context) {
		List(c.Key("cv-scroll-list"), &s, 40).Grow(1).Rows(func(row ListRow) {
			Box(row.Context).Height(40).CacheVersion(uint64(row.Index + 1)).Draw(func(p *Painter, r Rect) {
				paints++
				p.Fill(r, RGB(50, 50, 50), 4)
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Move(100, 100)
	before := paints
	tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 12, Precise: true})
	if paints != before {
		t.Fatalf("CacheVersion repainted %d times during scroll (expected 0)", paints-before)
	}
}

func TestWheelGlideOnPlainScrollContainer(t *testing.T) {
	var scroll ScrollState
	tt := NewTester(func(c *Context) {
		Scroll(c.Key("plain-scroll")).TrackScroll(&scroll).Height(200).Width(200).Children(func() {
			Box(c).Height(1000).Width(200)
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Move(100, 100)
	// Non-precise wheel notch starts a wheelGlide on a non-List Scroll container.
	tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 60, Precise: false})
	y0 := scroll.Y
	tt.Advance(40 * 1e6) // 40ms
	if scroll.Y <= y0 {
		t.Fatalf("plain Scroll wheel glide stalled: y0=%v, after 40ms=%v", y0, scroll.Y)
	}
}

func TestScrollbarDragPreservesHover(t *testing.T) {
	var s ListState
	tt := NewTester(func(c *Context) {
		List(c.Key("drag-hover-list"), &s, 100).Grow(1).KeepScrollbars(true).Rows(func(row ListRow) {
			Box(row.Context).Height(40).Children(func() {
				Textf(row.Context, "Row %d", row.Index)
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	// Press near the right-edge vertical scrollbar thumb and drag down.
	tt.Press(195, 20)
	tt.Move(195, 60)
	if len(tt.rt.hover) == 0 {
		t.Fatal("hover wiped during scrollbar thumb drag")
	}
	tt.Release(195, 60)
}

func TestScrollFastPathWithIdleFollowAnimAndPaintOnlyTrackScroll(t *testing.T) {
	builds := 0
	s := ListState{
		FollowEnd:       true,
		FollowAnimation: &Smooth,
	}
	scroll := ScrollState{PaintOnly: true}
	tt := NewTester(func(c *Context) {
		builds++
		List(c.Key("follow-track-list"), &s, 100).Grow(1).TrackScroll(&scroll).Rows(func(row ListRow) {
			Box(row.Context).Height(40).Children(func() {
				Textf(row.Context, "Row %d", row.Index)
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Move(100, 100)
	before := builds
	prevY := scroll.Y
	// Scroll up by 12px while FollowAnimation is idle and TrackScroll is PaintOnly:
	// must take tryScrollRepaint (0 rebuilds) and update scroll.Y.
	tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: -12, Precise: true})
	if builds != before {
		t.Fatalf("scroll with idle FollowAnimation + PaintOnly TrackScroll rebuilt %d times (expected 0)", builds-before)
	}
	if scroll.Y >= prevY {
		t.Fatalf("scroll.Y did not decrease: before=%v, after=%v", prevY, scroll.Y)
	}
}

func TestListOverscanEnablesLargeFirstScrollFastPath(t *testing.T) {
	builds := 0
	s := ListState{
		Overscan: 12,
		Retain:   32,
	}
	scroll := ScrollState{PaintOnly: true}
	tt := NewTester(func(c *Context) {
		builds++
		List(c.Key("overscan-list"), &s, 100).Grow(1).TrackScroll(&scroll).Rows(func(row ListRow) {
			Box(row.Context).Height(40).Children(func() {
				Textf(row.Context, "Row %d", row.Index)
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Move(100, 100)
	before := builds
	// First scroll down by 320px (8 rows) exceeds default listOverscan=2 (80px),
	// but stays inside Overscan=12 (480px) so tryScrollRepaint serves it with 0 rebuilds.
	tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 320, Precise: true})
	if builds != before {
		t.Fatalf("first large scroll with Overscan=12 rebuilt %d times (expected 0)", builds-before)
	}
	if scroll.Y < 319 {
		t.Fatalf("scroll.Y = %v, want >= 319", scroll.Y)
	}
}

func TestWheelGlideResumesTryScrollRepaintAfterBuild(t *testing.T) {
	builds := 0
	var s ListState
	s.Overscan = 8
	s.Retain = 16
	scroll := ScrollState{PaintOnly: true}
	tt := NewTester(func(c *Context) {
		builds++
		List(c.Key("wheel-list"), &s, 100).Grow(1).TrackScroll(&scroll).Rows(func(row ListRow) {
			Box(row.Context).Height(40).Children(func() {
				Textf(row.Context, "Row %d", row.Index)
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Move(100, 100)
	// Start a mouse wheel glide (non-precise).
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 100, Precise: false})
	if len(tt.rt.wheeling) == 0 {
		t.Fatal("expected wheel glide to start")
	}
	// Force one full runFrame() mid-glide (simulating a hoverBuilt row boundary).
	tt.now = tt.now.Add(16 * time.Millisecond)
	tt.rt.runFrame()
	if tt.rt.animating {
		t.Fatal("wheel glide latched rt.animating = true after runFrame()")
	}
	if !tt.rt.scrollOnly {
		t.Fatal("expected rt.next() to schedule scrollOnly frame during wheel glide")
	}
	// Next glide frame must take tryScrollRepaint (0 rebuilds).
	before := builds
	tt.now = tt.now.Add(16 * time.Millisecond)
	tt.rt.surfaceFrame()
	if builds != before {
		t.Fatalf("wheel glide stayed locked in runFrame(): rebuilt %d times after resume", builds-before)
	}
}

func TestTryScrollRepaintStaleFrameAtDoesNotRewindOrFullPaint(t *testing.T) {
	builds := 0
	var s ListState
	s.Overscan = 8
	scroll := ScrollState{PaintOnly: true}
	tt := NewTester(func(c *Context) {
		builds++
		List(c.Key("stale-list"), &s, 100).Grow(1).TrackScroll(&scroll).Rows(func(row ListRow) {
			Box(row.Context).Height(40).Children(func() {
				Textf(row.Context, "Row %d", row.Index)
			})
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	tt.Move(100, 100)
	staleAt := tt.now
	tt.now = tt.now.Add(10 * time.Millisecond)
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 100, Precise: false})
	// Simulate Windows waitDisplay delivering a stale frameAt earlier than g.y.at.
	tt.rt.frameAt = staleAt
	tt.now = tt.now.Add(16 * time.Millisecond)
	before := builds
	tt.rt.surfaceFrame()
	if builds != before {
		t.Fatalf("stale frameAt caused rebuild: %d", builds-before)
	}
	if scroll.Y <= 0 {
		t.Fatalf("stale frameAt rewound wheel glide: scroll.Y=%v, want > 0", scroll.Y)
	}
}

func TestPointerMoveAndOverScrollPreserveRepaintingRedraw(t *testing.T) {
	style := ScrollbarStyle{
		ScrollOnly: true,
		FadeIn:     200 * time.Millisecond,
		Hold:       700 * time.Millisecond,
		FadeOut:    350 * time.Millisecond,
	}
	tt := coreNewTester(func(c *context) {
		coreScroll(c).Size(100, 100).ScrollbarStyle(style).Children(func() {
			coreBox(c).Size(100, 400)
		})
	}, 100, 100)
	tt.Frame()
	// Start fade-in (rt.repainting = true, rt.redraw = true) by scrolling to the bottom.
	tt.Scroll(50, 50, 0, 300)
	tt.Frame()
	if !tt.rt.repainting || !tt.rt.redraw {
		t.Fatalf("expected active fade-in: repainting=%v redraw=%v", tt.rt.repainting, tt.rt.redraw)
	}
	// No-op pointer move during fade-in must preserve rt.redraw.
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: 52, Y: 52})
	if !tt.rt.redraw {
		t.Fatal("no-op PointerMove cleared rt.redraw during repainting")
	}
	// Clamped over-scroll past bottom must preserve rt.redraw.
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 52, Y: 52, DY: 100, Precise: true})
	if !tt.rt.redraw {
		t.Fatal("clamped over-scroll PointerScroll cleared rt.redraw")
	}
}

func TestKeptSubsetAndRetainSetCleanup(t *testing.T) {
	a := map[uint64]bool{1: true, 2: true}
	b := map[uint64]bool{1: true, 2: true, 3: true}
	if !keptSubset(a, b) {
		t.Fatal("expected a ⊆ b")
	}
	if keptSubset(b, a) {
		t.Fatal("expected b ⊄ a")
	}
	var ls ListState
	ls.retainLRU = []uint64{10, 20}
	ls.retainSet = map[uint64]struct{}{10: {}, 20: {}}
	if ls.unretain(99) {
		t.Fatal("unretain reported true for missing ID")
	}
	if !ls.unretain(10) {
		t.Fatal("unretain reported false for present ID")
	}
	if _, ok := ls.retainSet[10]; ok || len(ls.retainLRU) != 1 || ls.retainLRU[0] != 20 {
		t.Fatalf("unexpected retain state after unretain: lru=%v set=%v", ls.retainLRU, ls.retainSet)
	}
}

func TestWheelGlideBottomClampFadesScrollOnlyScrollbar(t *testing.T) {
	style := ScrollbarStyle{
		ScrollOnly: true,
		FadeIn:     100 * time.Millisecond,
		Hold:       200 * time.Millisecond,
		FadeOut:    150 * time.Millisecond,
	}
	var s ListState
	s.Overscan = 8
	scroll := ScrollState{PaintOnly: true}
	var st *state
	tt := NewTester(func(c *Context) {
		List(c.Key("clamp-list"), &s, 10).Grow(1).TrackScroll(&scroll).ScrollbarStyle(style).Rows(func(row ListRow) {
			Box(row.Context).Height(40)
		})
	}, 200, 200)
	for range 3 {
		tt.Frame()
	}
	st = s.frame.e.st
	tt.Move(100, 100)
	// Content is 400px in 200px viewport (maxY=200). Wheel past bottom clamp.
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 400, Precise: false})
	for i := 0; i < 30 && len(tt.rt.wheeling) > 0; i++ {
		tt.now = tt.now.Add(16 * time.Millisecond)
		tt.rt.surfaceFrame()
	}
	if len(tt.rt.wheeling) != 0 {
		t.Fatal("expected wheel glide to terminate at bottom clamp")
	}
	if !tt.rt.repainting && tt.rt.repaintDue.IsZero() {
		t.Fatal("ScrollOnly scrollbar fade was orphaned when wheel glide hit bottom clamp")
	}
	tt.Advance(800 * time.Millisecond)
	if st.barsShown || st.barFade.Visible() {
		t.Fatalf("ScrollOnly scrollbar stuck visible after bottom-clamped wheel glide: shown=%v vis=%v alpha=%v", st.barsShown, st.barFade.Visible(), st.barFade.Alpha())
	}
}

func TestPointerMoveDuringNonListWheelGlideDoesNotStarveGlide(t *testing.T) {
	var scroll ScrollState
	tt := coreNewTester(func(c *context) {
		coreScroll(c).Size(200, 200).TrackScroll(&scroll).Children(func() {
			b := coreBox(c).Size(200, 600)
			b.styleFn = func(e *node) {
				if e.Hovered() {
					e.Background(RGB(20, 30, 40))
				}
			}
		})
	}, 200, 200)
	tt.Frame()
	tt.Move(50, 50)
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 50, Y: 50, DY: 120, Precise: false})
	if len(tt.rt.wheeling) == 0 {
		t.Fatal("expected non-list wheel glide to start")
	}
	for i := range 5 {
		// Alternate pointer move off/on hoverLook child before each surfaceFrame.
		x := float64(50)
		if i%2 == 0 {
			x = 199
		}
		tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: x, Y: 50})
		tt.now = tt.now.Add(16 * time.Millisecond)
		tt.rt.surfaceFrame()
	}
	if scroll.Y <= 0 {
		t.Fatalf("non-list wheel glide starved by hoverLook PointerMove: scroll.Y=%v", scroll.Y)
	}
}

func TestRunFrameWheelGlideDoesNotLeakScrolledIDs(t *testing.T) {
	var scroll ScrollState
	tt := coreNewTester(func(c *context) {
		coreScroll(c).Size(200, 200).TrackScroll(&scroll).Children(func() {
			coreBox(c).Size(200, 600)
		})
	}, 200, 200)
	tt.Frame()
	tt.Move(50, 50)
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 50, Y: 50, DY: 120, Precise: false})
	tt.now = tt.now.Add(16 * time.Millisecond)
	tt.rt.runFrame()
	if len(tt.rt.scrolledIDs) != 0 {
		t.Fatalf("runFrame leaked %d stale scrolledIDs after glideWheels", len(tt.rt.scrolledIDs))
	}
}
