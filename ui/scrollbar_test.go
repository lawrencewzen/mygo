package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

// A style's zero fields follow the theme: the thumb's color and width,
// a bar six DIPs wider than the thumb, half its width as the corner, and
// 24 DIPs as the shortest thumb. A thumb wider than its bar is cut to it.
func TestScrollbarStyleResolve(t *testing.T) {
	th := *DarkTheme()
	th.Scrollbar, th.ScrollbarWidth = RGB(10, 20, 30), 8
	s := ScrollbarStyle{}.Resolve(&th)
	if s.TrackWidth != 14 || s.ThumbWidth != 8 || s.Radius != 4 || s.MinLength != 24 {
		t.Errorf("the defaults are %+v, want a 14 DIP bar with an 8 DIP thumb, radius 4, at least 24 long", s)
	}
	if s.Thumb != th.Scrollbar || s.Hover != th.Scrollbar || s.Active != th.Scrollbar || s.Track != Transparent {
		t.Errorf("the default colors are %+v, want the theme's thumb and no track", s)
	}
	track, hover := RGB(1, 2, 3), RGB(4, 5, 6)
	s = ScrollbarStyle{TrackWidth: 8, ThumbWidth: 20, Radius: 1, MinLength: 5, Track: track, Hover: hover}.Resolve(&th)
	if s.ThumbWidth != 8 {
		t.Errorf("a thumb %v wide in an 8 DIP bar stays %v wide", 20, s.ThumbWidth)
	}
	if s.Radius != 1 || s.MinLength != 5 || s.Track != track || s.Hover != hover || s.Active != th.Scrollbar {
		t.Errorf("the style is %+v, want its own radius, length, track and hover, and the theme's active", s)
	}
	if s := (ScrollbarStyle{Square: true}).Resolve(&th); s.Radius != 0 || !s.Square {
		t.Errorf("a square style has radius %v and square %v, want 0 and true", s.Radius, s.Square)
	}
	if s := (ScrollbarStyle{Square: true, Radius: 2}).Resolve(&th); s.Radius != 2 || s.Square {
		t.Errorf("a radius with square has radius %v and square %v, want 2 and false", s.Radius, s.Square)
	}
	if s := (ScrollbarStyle{Flush: true}).Resolve(&th); !s.Flush {
		t.Error("a flush style is not flush")
	}
}

// Flush leaves the thumb at the ends of its track, as VS Code's scroll
// bar, and OffsetAt undoes Thumb there.
func TestScrollbarStyleFlush(t *testing.T) {
	style := ScrollbarStyle{TrackWidth: 14, ThumbWidth: 14, Square: true, Flush: true, MinLength: 20}
	s := Scrollbar{Box: Rect{0, 0, 100, 100}, View: 100, Content: 1000, Style: style}
	if start, length := s.Thumb(); start != 0 || length != 20 {
		t.Fatalf("at the top the thumb is %v long at %v, want 20 at 0", length, start)
	}
	s.Offset = 900
	if start, _ := s.Thumb(); start != 80 {
		t.Errorf("at the end the thumb starts at %v, want 80", start)
	}
	if got := s.OffsetAt(80); got != 900 {
		t.Errorf("OffsetAt(80) = %v, want 900", got)
	}
	s.Style.Flush, s.Offset = false, 0
	if start, _ := s.Thumb(); start != 2 {
		t.Errorf("with a gap the thumb starts at %v, want 2", start)
	}
	s.Offset = 900
	if start, _ := s.Thumb(); start != 78 {
		t.Errorf("with a gap at the end the thumb starts at %v, want 78", start)
	}
}

// A Scrollbar paints the thumb a scroll container shows for the same
// view, content and offset, pixel for pixel, dragged or not; and OffsetAt
// undoes Thumb.
func TestScrollbarLikeContainer(t *testing.T) {
	const content = 600
	var offset float64
	var dragging bool
	tt := coreNewTester(func(c *context) {
		coreRow(c).Size(200, 200).Children(func() {
			sc := coreScroll(c).Size(100, 200).Children(func() { coreBox(c).Size(100, content) })
			sc.st.scrollY = offset
			coreBox(c).Size(100, 200).Draw(func(p *Painter, r Rect) {
				p.Scrollbar(Scrollbar{Box: r, View: r.H, Content: content, Offset: float32(offset)}, ScrollbarState{Dragging: dragging})
			})
		})
	}, 200, 200)
	same := func(what string) {
		t.Helper()
		img := tt.Image()
		s := img.Bounds().Dx() / 200
		painted := false
		for y := 0; y < 200*s; y++ {
			for x := 80 * s; x < 100*s; x++ {
				a, b := img.RGBAAt(x, y), img.RGBAAt(x+100*s, y)
				if a != b {
					t.Fatalf("%s: at (%d, %d) the container's bar is %v, the Scrollbar's %v", what, x, y, a, b)
				}
				painted = painted || a != img.RGBAAt(10*s, 10*s)
			}
		}
		if !painted {
			t.Fatalf("%s: no thumb painted", what)
		}
	}
	tt.Move(50, 100)
	tt.Frame()
	same("at the top")
	offset = 250
	tt.Frame()
	same("scrolled")
	// The container's thumb held: both widen.
	g := Scrollbar{Box: Rect{0, 0, 100, 200}, View: 200, Content: content, Offset: 250}
	start, n := g.Thumb()
	dragging = true
	tt.Press(95, start+n/2)
	tt.Frame()
	same("dragged")
	tt.Release(95, start+n/2)
	for _, off := range []float32{0, 100, 250, 400} {
		g.Offset = off
		start, _ := g.Thumb()
		if got := g.OffsetAt(start); got < off-0.01 || got > off+0.01 {
			t.Errorf("OffsetAt(Thumb()) at %v = %v", off, got)
		}
	}
	if got := g.OffsetAt(-100); got != 0 {
		t.Errorf("OffsetAt above the track = %v, want 0", got)
	}
	if got := g.OffsetAt(500); got != content-200 {
		t.Errorf("OffsetAt below the track = %v, want %v", got, content-200)
	}
}

func TestScrollbarStylePlanAResolve(t *testing.T) {
	th := *DarkTheme()
	th.ScrollbarStyle = ScrollbarStyle{
		TrackWidth:      12,
		ThumbWidth:      2,
		EdgeInset:       2,
		HoverThumbWidth: 6,
		LengthScale:     0.5,
		MaxLength:       120,
		MaxLengthRatio:  0.4,
		ScrollOnly:      true,
	}
	r := ScrollbarStyle{}.Resolve(&th)
	if r.EdgeInset != 2 || r.HoverThumbWidth != 6 || r.LengthScale != 0.5 || r.MaxLength != 120 || r.MaxLengthRatio != 0.4 || !r.ScrollOnly {
		t.Fatalf("theme inheritance failed: %+v", r)
	}
	if r.FadeIn != 120*time.Millisecond || r.Hold != 700*time.Millisecond || r.FadeOut != 350*time.Millisecond {
		t.Fatalf("default ScrollOnly timings = (%v, %v, %v), want (120ms, 700ms, 350ms)", r.FadeIn, r.Hold, r.FadeOut)
	}
	over := ScrollbarStyle{
		EdgeInset:       3,
		HoverThumbWidth: 20, // clamped to TrackWidth - EdgeInset (9)
		LengthScale:     0.25,
		MaxLength:       80,
		MaxLengthRatio:  0.2,
		FadeIn:          50 * time.Millisecond,
		Hold:            200 * time.Millisecond,
		FadeOut:         100 * time.Millisecond,
	}.Resolve(&th)
	if over.EdgeInset != 3 || over.HoverThumbWidth != 9 || over.LengthScale != 0.25 || over.MaxLength != 80 || over.MaxLengthRatio != 0.2 {
		t.Fatalf("override failed: %+v", over)
	}
	if !over.ScrollOnly || over.FadeIn != 50*time.Millisecond || over.Hold != 200*time.Millisecond || over.FadeOut != 100*time.Millisecond {
		t.Fatalf("timing override failed: %+v", over)
	}
}

func TestScrollbarLengthAndOffsetAtRoundTrip(t *testing.T) {
	style := ScrollbarStyle{
		TrackWidth:     10,
		ThumbWidth:     2,
		Flush:          true,
		MinLength:      20,
		LengthScale:    0.5,
		MaxLength:      100,
		MaxLengthRatio: 0.3,
	}.Resolve(nil)
	// track=200, inner=200, view=200, content=250 -> linear=160, scaled=80, ratio cap=60, abs cap=100 -> 60
	s := Scrollbar{Box: Rect{0, 0, 100, 200}, View: 200, Content: 250, Style: style}
	_, length := s.Thumb()
	if length < 59.99 || length > 60.01 {
		t.Fatalf("thumb length = %v, want 60", length)
	}
	for _, off := range []float32{0, 10, 25, 50} {
		s.Offset = off
		start, _ := s.Thumb()
		if got := s.OffsetAt(start); got < off-0.01 || got > off+0.01 {
			t.Errorf("vertical OffsetAt(Thumb()) at %v = %v", off, got)
		}
	}
	// Horizontal with absolute MaxLength cap smaller than ratio cap.
	style.MaxLength = 40
	sh := Scrollbar{Box: Rect{0, 0, 300, 100}, Horizontal: true, View: 300, Content: 400, Style: style}
	_, hlen := sh.Thumb()
	if hlen != 40 {
		t.Fatalf("horizontal thumb length = %v, want 40", hlen)
	}
	for _, off := range []float32{0, 25, 50, 100} {
		sh.Offset = off
		start, _ := sh.Thumb()
		if got := sh.OffsetAt(start); got < off-0.01 || got > off+0.01 {
			t.Errorf("horizontal OffsetAt(Thumb()) at %v = %v", off, got)
		}
	}
	// Tiny cap below MinLength stays clamped to MinLength.
	style.MaxLength = 5
	s.Style = style
	if _, l := s.Thumb(); l != 20 {
		t.Fatalf("cap below minLength gave %v, want 20", l)
	}
}

func TestScrollbarEdgeInsetAndHoverWidth(t *testing.T) {
	style := ScrollbarStyle{
		TrackWidth:      12,
		ThumbWidth:      2,
		EdgeInset:       2,
		HoverThumbWidth: 6,
		Flush:           true,
		MinLength:       20,
		Thumb:           RGB(200, 50, 50),
		Hover:           RGB(50, 200, 50),
	}.Resolve(nil)
	// Verify LTR/RTL/horizontal geometry helper directly.
	gLTR := scrollBars(Rect{0, 0, 100, 100}, [4]float32{}, 400, 400, 0, 0, flagScrollX|flagScrollY, style, false)
	if gLTR.v.X != 96 || gLTR.v.W != 2 {
		t.Fatalf("LTR v thumb = %+v, want X=96 W=2", gLTR.v)
	}
	if gLTR.h.Y != 96 || gLTR.h.H != 2 {
		t.Fatalf("LTR h thumb = %+v, want Y=96 H=2", gLTR.h)
	}
	gRTL := scrollBars(Rect{0, 0, 100, 100}, [4]float32{}, 400, 400, 0, 0, flagScrollX|flagScrollY, style, true)
	if gRTL.v.X != 2 || gRTL.v.W != 2 {
		t.Fatalf("RTL v thumb = %+v, want X=2 W=2", gRTL.v)
	}
	// Verify inward expansion keeps outer edge rock-steady and updates pill radius.
	extra, radius := scrollThumbExtra(style, true, false)
	if extra != 4 || radius != 3 {
		t.Fatalf("hover extra=%v radius=%v, want 4, 3", extra, radius)
	}
	// Verify rendered pixels on a scroll container.
	tt := coreNewTester(func(c *context) {
		coreScroll(c).Size(100, 100).ScrollbarStyle(style).KeepScrollbars(true).Children(func() {
			coreBox(c).Size(100, 400)
		})
	}, 100, 100)
	tt.SetScale(1)
	tt.Move(50, 50)
	tt.Frame()
	img := tt.Image()
	bg := img.RGBAAt(10, 10)
	// Resting: x=96..97 painted, x=94..95 background, x=98..99 background.
	if img.RGBAAt(97, 10) == bg || img.RGBAAt(94, 10) != bg || img.RGBAAt(99, 10) != bg {
		t.Fatalf("resting inset thumb pixels unexpected: 94=%v 97=%v 99=%v bg=%v", img.RGBAAt(94, 10), img.RGBAAt(97, 10), img.RGBAAt(99, 10), bg)
	}
	// Hover over bar: expands inward to x=92..97, outer edge at x=98..99 still clear!
	tt.Move(95, 50)
	tt.Frame()
	img = tt.Image()
	if img.RGBAAt(97, 10) == bg || img.RGBAAt(93, 10) == bg || img.RGBAAt(99, 10) != bg {
		t.Fatalf("hovered inset thumb pixels unexpected: 93=%v 97=%v 99=%v bg=%v", img.RGBAAt(93, 10), img.RGBAAt(97, 10), img.RGBAAt(99, 10), bg)
	}
}

func TestScrollbarFadeLifecycle(t *testing.T) {
	style := ScrollbarStyle{ScrollOnly: true}.Resolve(nil)
	var f ScrollbarFade
	// Zero-clock safety.
	if a, anim, wait := f.Advance(time.Time{}, false, style); a != 0 || anim || wait != 0 || f.Visible() {
		t.Fatalf("unwoken advance = (%v, %v, %v, vis=%v)", a, anim, wait, f.Visible())
	}
	f.Wake(time.Time{})
	if a, anim, wait := f.Advance(time.Time{}, false, style); a != 1 || anim || wait != 0 || !f.Visible() {
		t.Fatalf("zero-clock wake advance = (%v, %v, %v, vis=%v)", a, anim, wait, f.Visible())
	}
	f.Reset()
	if f.Visible() || f.Alpha() != 0 {
		t.Fatalf("after Reset: vis=%v alpha=%v", f.Visible(), f.Alpha())
	}
	t0 := time.Unix(1000, 0)
	f.Wake(t0)
	a, anim, wait := f.Advance(t0, false, style)
	if a != 0.05 || !anim || wait != 0 || !f.Visible() {
		t.Fatalf("initial wake = (%v, %v, %v, vis=%v)", a, anim, wait, f.Visible())
	}
	// Halfway through fade-in (60ms of 120ms).
	a, anim, _ = f.Advance(t0.Add(60*time.Millisecond), false, style)
	if a < 0.5 || a >= 1 || !anim {
		t.Fatalf("mid fade-in = (%v, %v)", a, anim)
	}
	// Complete fade-in (120ms): should wait for remainder of 700ms hold with animate=false.
	a, anim, wait = f.Advance(t0.Add(120*time.Millisecond), false, style)
	if a != 1 || anim || wait != 580*time.Millisecond {
		t.Fatalf("at hold start = (%v, %v, %v), want (1, false, 580ms)", a, anim, wait)
	}
	// Timer fires exactly at end of hold (700ms): must NOT snap to 0.
	a, anim, wait = f.Advance(t0.Add(700*time.Millisecond), false, style)
	if a != 1 || !anim || wait != 0 {
		t.Fatalf("at hold end = (%v, %v, %v), want (1, true, 0)", a, anim, wait)
	}
	// Mid fade-out (700 + 175ms).
	a, anim, _ = f.Advance(t0.Add(875*time.Millisecond), false, style)
	if a < 0.45 || a > 0.55 || !anim {
		t.Fatalf("mid fade-out = (%v, %v)", a, anim)
	}
	// Wake again mid fade-out reverses smoothly from current alpha.
	mid := a
	f.Wake(t0.Add(875 * time.Millisecond))
	a, anim, _ = f.Advance(t0.Add(900*time.Millisecond), false, style)
	if a <= mid || !anim {
		t.Fatalf("reverse wake = (%v, %v), want > %v", a, anim, mid)
	}
	// Complete fade-in and hold with keepAlive: no idle animation or timer.
	f.Advance(t0.Add(1100*time.Millisecond), true, style)
	a, anim, wait = f.Advance(t0.Add(2000*time.Millisecond), true, style)
	if a != 1 || anim || wait != 0 {
		t.Fatalf("keepAlive hold = (%v, %v, %v), want (1, false, 0)", a, anim, wait)
	}
	// Release keepAlive: starts a fresh hold (700ms) + fade-out (350ms).
	a, anim, wait = f.Advance(t0.Add(2700*time.Millisecond), false, style)
	if a != 1 || anim || wait != style.Hold {
		t.Fatalf("release keepAlive = (%v, %v, %v), want (1, false, %v)", a, anim, wait, style.Hold)
	}
	f.Advance(t0.Add(3400*time.Millisecond), false, style)
	a, anim, wait = f.Advance(t0.Add(3800*time.Millisecond), false, style)
	if a != 0 || anim || wait != 0 || f.Visible() {
		t.Fatalf("after full fade-out = (%v, %v, %v, vis=%v)", a, anim, wait, f.Visible())
	}
}

func TestScrollOnlyContainer(t *testing.T) {
	style := ScrollbarStyle{
		TrackWidth:      12,
		ThumbWidth:      2,
		EdgeInset:       2,
		HoverThumbWidth: 6,
		ScrollOnly:      true,
		FadeIn:          100 * time.Millisecond,
		Hold:            500 * time.Millisecond,
		FadeOut:         200 * time.Millisecond,
		Thumb:           RGB(220, 60, 60),
		Hover:           RGB(60, 220, 60),
	}
	var st *state
	clicked := 0
	tt := coreNewTester(func(c *context) {
		sc := coreScroll(c).Size(100, 100).ScrollbarStyle(style).Children(func() {
			b := coreBox(c).Size(100, 400)
			if b.Clicked() {
				clicked++
			}
		})
		st = sc.st
	}, 100, 100)
	tt.SetScale(1)
	// Hovering over the container or right edge does NOT show the bar.
	tt.Move(50, 50)
	tt.Frame()
	if st.barsShown || tt.rt.overScrollbar(st.id) {
		t.Fatalf("ScrollOnly bar shown on ordinary hover: shown=%v over=%v", st.barsShown, tt.rt.overScrollbar(st.id))
	}
	// Clicking near the right edge when hidden passes through to content.
	tt.Move(96, 15)
	tt.Frame()
	tt.Press(96, 15)
	tt.Release(96, 15)
	tt.Frame()
	if clicked != 1 {
		t.Fatalf("click near hidden ScrollOnly bar got clicked=%d, want 1", clicked)
	}
	// Scrolling wakes the bar.
	tt.Scroll(50, 50, 0, 40)
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	if !st.barsShown || st.barFade.Alpha() < 0.99 {
		t.Fatalf("after scroll wake + fadeIn: shown=%v alpha=%v", st.barsShown, st.barFade.Alpha())
	}
	// Moving onto the visible bar keeps it alive past hold.
	tt.Move(96, 15)
	tt.Frame()
	tt.Advance(1000 * time.Millisecond)
	if !st.barsShown || !st.barHovered {
		t.Fatalf("hovering visible ScrollOnly bar did not keep it alive: shown=%v barHovered=%v", st.barsShown, st.barHovered)
	}
	// Moving off the bar lets it fade out after hold + fadeOut.
	tt.Move(50, 50)
	tt.Frame()
	tt.Advance(900 * time.Millisecond)
	if st.barsShown || st.barFade.Visible() {
		t.Fatalf("ScrollOnly bar did not fade out: shown=%v visible=%v alpha=%v", st.barsShown, st.barFade.Visible(), st.barFade.Alpha())
	}
}

func TestScrollbarFadeContinuousWakeReachesOpaque(t *testing.T) {
	style := ScrollbarStyle{
		ScrollOnly: true,
		FadeIn:     120 * time.Millisecond,
		Hold:       700 * time.Millisecond,
		FadeOut:    350 * time.Millisecond,
	}.Resolve(nil)
	var f ScrollbarFade
	now := time.Unix(2000, 0)
	var lastAlpha float32
	var lastAnim bool
	for step := 0; step < 12; step++ {
		f.Wake(now)
		lastAlpha, lastAnim, _ = f.Advance(now, false, style)
		now = now.Add(16 * time.Millisecond)
	}
	if lastAlpha < 0.999 || lastAnim {
		t.Fatalf("continuous Wake stuck fade-in: alpha=%v anim=%v, want (1, false)", lastAlpha, lastAnim)
	}
}

func TestScrollOnlyFadeUsesRepaintParts(t *testing.T) {
	style := ScrollbarStyle{
		TrackWidth:      10,
		ThumbWidth:      3,
		HoverThumbWidth: 5,
		EdgeInset:       2,
		ScrollOnly:      true,
		FadeIn:          120 * time.Millisecond,
		Hold:            200 * time.Millisecond,
		FadeOut:         120 * time.Millisecond,
		Thumb:           RGBA(0, 0, 0, 0.25),
	}
	tt := coreNewTester(func(c *context) {
		coreScroll(c).Size(100, 100).ScrollbarStyle(style).Children(func() {
			coreBox(c).Size(100, 400)
		})
	}, 100, 100)
	tt.SetScale(1)
	tt.Frame()
	tt.Scroll(50, 50, 0, 40)
	tt.Frame()
	if tt.rt.untracked {
		t.Fatal("ScrollOnly scrollbar set rt.untracked = true (broke repaintParts)")
	}
	partsBefore := tt.rt.partPaints
	tt.Advance(60 * time.Millisecond)
	if tt.rt.untracked {
		t.Fatal("ScrollOnly fade-in frame set rt.untracked = true")
	}
	if tt.rt.partPaints <= partsBefore {
		t.Fatalf("expected repaintParts during fade-in: before=%d after=%d", partsBefore, tt.rt.partPaints)
	}
}

func TestScrollOnlyContainerHoverNoBuildAndPreservesStyleHover(t *testing.T) {
	style := ScrollbarStyle{
		ScrollOnly: true,
		FadeIn:     120 * time.Millisecond,
		Hold:       700 * time.Millisecond,
		FadeOut:    350 * time.Millisecond,
	}
	builds := 0
	var hiddenSt, styleHoverSt *state
	tt := coreNewTester(func(c *context) {
		builds++
		coreColumn(c).Children(func() {
			hidden := coreScroll(c).Size(100, 100).ScrollbarStyle(style).Children(func() {
				coreBox(c).Size(100, 400)
			})
			hiddenSt = hidden.st
			styled := coreScroll(c).Size(100, 100).ScrollbarStyle(style)
			styled.styleFn = func(e *node) {
				if e.Hovered() {
					e.Background(RGB(10, 20, 30))
				}
			}
			styled.Children(func() {
				coreBox(c).Size(100, 400)
			})
			styleHoverSt = styled.st
		})
	}, 200, 200)
	tt.Frame()
	if hiddenSt.barHoverLook {
		t.Fatal("hidden ScrollOnly container set barHoverLook=true")
	}
	if !styleHoverSt.hoverLook {
		t.Fatal("scrollbars() clobbered hoverLook set by styleFn")
	}
	if build, look := tt.rt.hoverNeeds(nil, []uint64{hiddenSt.id}); build || look {
		t.Fatalf("hovering hidden ScrollOnly container: build=%v look=%v, want (false, false)", build, look)
	}
	before := builds
	tt.h.requested.Store(false)
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: 50, Y: 50})
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: 150, Y: 150})
	if tt.h.requested.Load() || builds != before {
		t.Fatalf("hovering hidden ScrollOnly container requested=%v rebuilds=%d", tt.h.requested.Load(), builds-before)
	}
	// Non-overflowing ScrollOnly container also needs neither build nor look.
	var noOverflowSt *state
	tt2 := coreNewTester(func(c *context) {
		e := coreScroll(c).Size(100, 100).ScrollbarStyle(style).Children(func() {
			coreBox(c).Size(100, 50)
		})
		noOverflowSt = e.st
	}, 100, 100)
	tt2.Frame()
	if build, look := tt2.rt.hoverNeeds(nil, []uint64{noOverflowSt.id}); build || look {
		t.Fatalf("hovering non-overflowing ScrollOnly container: build=%v look=%v, want (false, false)", build, look)
	}
}

func TestScrollOnlyTouchDoesNotInterceptPressOrReportOver(t *testing.T) {
	style := ScrollbarStyle{
		TrackWidth: 16,
		ThumbWidth: 6,
		ScrollOnly: true,
		FadeIn:     100 * time.Millisecond,
		Hold:       500 * time.Millisecond,
		FadeOut:    200 * time.Millisecond,
	}
	var st *state
	clicked := 0
	tt := coreNewTester(func(c *context) {
		e := coreScroll(c).Size(100, 100).ScrollbarStyle(style).Children(func() {
			b := coreBox(c).Size(100, 400)
			if b.Clicked() {
				clicked++
			}
		})
		st = e.st
	}, 100, 100)
	tt.Frame()
	tt.Scroll(50, 50, 0, 40)
	tt.Frame()
	tt.Advance(150 * time.Millisecond)
	if !st.barsShown {
		t.Fatal("expected ScrollOnly bar to be shown")
	}
	tt.send(platform.SurfaceEvent{Kind: platform.PointerMove, X: 94, Y: 50, Touch: true})
	if tt.rt.overScrollbar(st.id) {
		t.Fatal("overScrollbar returned true for touch pointer")
	}
	tt.send(platform.SurfaceEvent{Kind: platform.PointerDown, X: 94, Y: 50, Clicks: 1, Touch: true})
	tt.send(platform.SurfaceEvent{Kind: platform.PointerUp, X: 94, Y: 50, Clicks: 1, Touch: true})
	tt.Frame()
	if tt.rt.scrollDrag.st != nil {
		t.Fatal("touch press started ScrollOnly scrollbar drag")
	}
	if clicked != 1 {
		t.Fatalf("touch tap under ScrollOnly bar got clicked=%d, want 1", clicked)
	}
}

func TestScrollbarFadeKeepAliveReleaseStartsFreshHold(t *testing.T) {
	style := ScrollbarStyle{
		ScrollOnly: true,
		FadeIn:     100 * time.Millisecond,
		Hold:       700 * time.Millisecond,
		FadeOut:    350 * time.Millisecond,
	}.Resolve(nil)
	var f ScrollbarFade
	now := time.Unix(3000, 0)
	f.Wake(now)
	f.Advance(now, true, style)
	now = now.Add(150 * time.Millisecond)
	alpha, anim, _ := f.Advance(now, true, style)
	if alpha != 1 || anim {
		t.Fatalf("keepAlive full alpha: got (%v, %v), want (1, false)", alpha, anim)
	}
	// Rest past Hold+FadeOut while keepAlive=true.
	now = now.Add(2 * time.Second)
	// Moving off must start a fresh hold, NOT snap straight to 0.
	alpha, anim, wait := f.Advance(now, false, style)
	if alpha != 1 || anim || wait != style.Hold {
		t.Fatalf("release after long keepAlive: got (alpha=%v, anim=%v, wait=%v), want (1, false, %v)", alpha, anim, wait, style.Hold)
	}
	// Advance past Hold into FadeOut: should still be partially visible.
	now = now.Add(style.Hold + style.FadeOut/2)
	alpha, anim, _ = f.Advance(now, false, style)
	if alpha <= 0.1 || alpha >= 0.9 || !anim {
		t.Fatalf("mid fade-out after release: got (alpha=%v, anim=%v), want mid alpha animating", alpha, anim)
	}
	// Finish fade-out.
	now = now.Add(style.FadeOut)
	alpha, anim, _ = f.Advance(now, false, style)
	if alpha != 0 || anim || f.Visible() {
		t.Fatalf("end fade-out: got (alpha=%v, anim=%v, vis=%v)", alpha, anim, f.Visible())
	}
}

func TestScrollbarFadeSnapStopsFadeInLoop(t *testing.T) {
	style := ScrollbarStyle{
		ScrollOnly: true,
		FadeIn:     120 * time.Millisecond,
		Hold:       700 * time.Millisecond,
		FadeOut:    350 * time.Millisecond,
	}.Resolve(nil)
	var f ScrollbarFade
	now := time.Unix(4000, 0)
	f.Wake(now)
	f.Advance(now, false, style)
	// Drag grabbed mid-fade-in: Snap + Advance returns (1, false, 0) immediately.
	f.Snap()
	alpha, anim, wait := f.Advance(now.Add(16*time.Millisecond), true, style)
	if alpha != 1 || anim || wait != 0 {
		t.Fatalf("after Snap during drag: got (%v, %v, %v), want (1, false, 0)", alpha, anim, wait)
	}
}

func TestScrollbarEdgeInsetClampingAndCorner(t *testing.T) {
	style := ScrollbarStyle{
		TrackWidth:      10,
		ThumbWidth:      9,
		HoverThumbWidth: 10,
		EdgeInset:       3,
	}.Resolve(nil)
	if style.ThumbWidth > 7 {
		t.Fatalf("ThumbWidth=%v exceeds TrackWidth-EdgeInset (7)", style.ThumbWidth)
	}
	if style.HoverThumbWidth > 7 {
		t.Fatalf("HoverThumbWidth=%v exceeds TrackWidth-EdgeInset (7)", style.HoverThumbWidth)
	}
	// Larger ThumbWidth than HoverThumbWidth must not shrink thumb on hover.
	shrunk := ScrollbarStyle{
		TrackWidth:      12,
		ThumbWidth:      8,
		HoverThumbWidth: 5,
		EdgeInset:       2,
	}
	if extra, _ := scrollThumbExtra(shrunk, true, false); extra < 0 {
		t.Fatalf("scrollThumbExtra returned negative extra=%v", extra)
	}
	// Both bars with EdgeInset=2: track leaves TrackWidth-EdgeInset corner gap.
	g := scrollBars(Rect{0, 0, 200, 200}, [4]float32{}, 500, 500, 0, 0, flagScrollX|flagScrollY, style, false)
	wantTrack := float32(200 - (10 - 3))
	if g.vTrack.H != wantTrack || g.hTrack.W != wantTrack {
		t.Fatalf("corner gap with EdgeInset=3: vTrack.H=%v hTrack.W=%v, want %v", g.vTrack.H, g.hTrack.W, wantTrack)
	}
}
