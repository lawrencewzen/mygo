package d3d11

import (
	"image"
	"testing"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/scene"
)

func TestPlanCanvasScroll(t *testing.T) {
	bounds := image.Rect(0, 0, 400, 300)
	// Sub-rect (e.g. thread viewport leaving header 0..40 and composer 240..300 fixed).
	view := image.Rect(0, 40, 400, 240)

	// Scroll down (content shifts up by 30px).
	src, dst, exp, ok := planCanvasScroll(bounds, view, 30)
	if !ok {
		t.Fatal("expected valid scroll down plan")
	}
	if src != image.Rect(0, 70, 400, 240) || dst != image.Rect(0, 40, 400, 210) || exp != image.Rect(0, 210, 400, 240) {
		t.Fatalf("dy=+30: got src=%v dst=%v exp=%v", src, dst, exp)
	}

	// Scroll up (content shifts down by 25px).
	src, dst, exp, ok = planCanvasScroll(bounds, view, -25)
	if !ok {
		t.Fatal("expected valid scroll up plan")
	}
	if src != image.Rect(0, 40, 400, 215) || dst != image.Rect(0, 65, 400, 240) || exp != image.Rect(0, 40, 400, 65) {
		t.Fatalf("dy=-25: got src=%v dst=%v exp=%v", src, dst, exp)
	}

	// Degenerate deltas return ok=false.
	for _, dy := range []int{0, 200, -200, 500} {
		if _, _, _, ok := planCanvasScroll(bounds, view, dy); ok {
			t.Errorf("expected ok=false for dy=%d", dy)
		}
	}
	if _, _, _, ok := planCanvasScroll(bounds, image.Rectangle{}, 10); ok {
		t.Error("expected ok=false for empty rect")
	}
}

func TestCanvasDirtyStatePlan(t *testing.T) {
	var st canvasDirtyState
	st.init()
	makeScene := func(color scene.Color, extra *scene.Op) *scene.Scene {
		s := &scene.Scene{Width: 400, Height: 400, Ops: []scene.Op{
			{Kind: scene.OpFill, Rect: scene.Rect{X: 10, Y: 10, W: 20, H: 20}, Color: color},
			{Kind: scene.OpFill, Rect: scene.Rect{X: 300, Y: 300, W: 30, H: 30}, Color: scene.Color{G: 200, A: 255}},
		}}
		if extra != nil {
			s.Ops = append(s.Ops, *extra)
		}
		return s
	}

	// Frame 1: not held yet -> full redraw.
	s1 := makeScene(scene.Color{R: 10, A: 255}, nil)
	part, _, known, skip := st.plan(s1, true)
	if part != nil || known || skip {
		t.Fatalf("first frame: part=%v known=%v skip=%v, want nil,false,false", part, known, skip)
	}
	st.remember(s1)

	// Frame 2: identical scene -> skip redraw.
	part, _, known, skip = st.plan(s1, true)
	if !skip || !known || part != nil {
		t.Fatalf("unchanged frame: part=%v known=%v skip=%v, want nil,true,true", part, known, skip)
	}

	// Frame 3: tiny change -> partial redraw covering only the changed rect.
	s2 := makeScene(scene.Color{R: 250, A: 255}, nil)
	part, _, known, skip = st.plan(s2, true)
	if skip || !known || part == nil || len(part.Rects) != 1 {
		t.Fatalf("small change: part=%v known=%v skip=%v, want 1 partial rect", part, known, skip)
	}
	sc := part.Rects[0]
	if sc.Right > 50 || sc.Bottom > 50 {
		t.Fatalf("partial rect too large: %v", sc)
	}
	st.remember(s2)

	// Frame 4: chained same-rect scroll shifts shift previously exposed pixels
	// forward so both strips are covered by one partial redraw (P0-3b).
	scrollView := image.Rect(0, 0, 400, 400)
	st.recordScroll(scrollView, 20, image.Rect(0, 380, 400, 400))
	st.recordScroll(scrollView, 20, image.Rect(0, 380, 400, 400))
	part, _, known, skip = st.plan(s2, true)
	if skip || !known || part == nil || len(part.Rects) != 1 {
		t.Fatalf("scroll strip: part=%v known=%v skip=%v, want 1 partial rect", part, known, skip)
	}
	if part.Rects[0] != (gpu.Scissor{Left: 0, Top: 360, Right: 400, Bottom: 400}) {
		t.Fatalf("scroll strip rect = %v, want {0 360 400 400}", part.Rects[0])
	}
	st.remember(s2)

	// Frame 4b: scroll inside sub-rect PLUS change outside sub-rect must merge
	// both exposed strip and outside damage (P0-3a).
	sub := image.Rect(0, 100, 400, 400)
	s2b := makeScene(scene.Color{R: 123, A: 255}, nil)
	st.recordScroll(sub, 20, image.Rect(0, 380, 400, 400))
	part, _, known, skip = st.plan(s2b, true)
	if skip || !known || part == nil || len(part.Rects) != 2 {
		t.Fatalf("scroll+outside damage: part=%v known=%v skip=%v, want 2 rects", part, known, skip)
	}
	st.remember(s2b)

	// Frame 4c: scroll followed by Clear change (known==false) falls back whole (P0-3a).
	sClear := makeScene(scene.Color{R: 123, A: 255}, nil)
	sClear.Clear = scene.Color{R: 10, G: 10, B: 10, A: 255}
	st.recordScroll(sub, 20, image.Rect(0, 380, 400, 400))
	part, _, known, skip = st.plan(sClear, true)
	if part != nil || known || skip {
		t.Fatalf("scroll+clear change should redraw whole: part=%v known=%v skip=%v", part, known, skip)
	}
	st.remember(sClear)

	// Frame 4d: mismatched scrollRect resets safely.
	st.recordScroll(sub, 20, image.Rect(0, 380, 400, 400))
	st.recordScroll(image.Rect(0, 0, 400, 400), 20, image.Rect(0, 380, 400, 400))
	if st.hasScroll || st.held {
		t.Fatalf("expected mismatched scrollRect to reset state: hasScroll=%v held=%v", st.hasScroll, st.held)
	}
	st.plan(sClear, true)
	st.remember(sClear)

	// Frame 5: >50% area changed -> full redraw fallback.
	big := scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 0, Y: 0, W: 400, H: 300}, Color: scene.Color{B: 255, A: 255}}
	s3 := makeScene(scene.Color{R: 123, A: 255}, &big)
	s3.Clear = sClear.Clear
	part, _, _, skip = st.plan(s3, true)
	if part != nil || skip {
		t.Fatalf("large change should redraw whole: part=%v skip=%v", part, skip)
	}

	st.release()
}

func TestRectsCoveredBy(t *testing.T) {
	scissors := []gpu.Scissor{{Left: 0, Top: 0, Right: 100, Bottom: 100}}
	if !rectsCoveredBy([]image.Rectangle{image.Rect(10, 10, 50, 50), image.Rect(-10, -10, 20, 20)}, scissors, 200, 200) {
		t.Error("expected clamped rects to be covered")
	}
	if rectsCoveredBy([]image.Rectangle{image.Rect(50, 50, 120, 80)}, scissors, 200, 200) {
		t.Error("expected overhanging rect not to be covered")
	}
}
