package scene

import (
	"image"
	"testing"
)

func makeEightPaneScene(w, h int, pane1Extra, pane8Extra int, pane1Color, pane8Color Color) *Scene {
	s := &Scene{Width: w, Height: h}
	paneW := w / 4
	paneH := h / 2
	// Background gap op before regions.
	s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{W: float32(w), H: float32(h)}, Color: Color{R: 20, G: 20, B: 20, A: 255}})
	for p := range 8 {
		col := p % 4
		row := p / 4
		x := float32(col * paneW)
		y := float32(row * paneH)
		rev := uint64(1)
		if p == 0 {
			rev = uint64(1 + pane1Extra)
		} else if p == 7 {
			rev = uint64(1 + pane8Extra)
		}
		s.BeginRegion(uint64(p+1), rev)
		s.Ops = append(s.Ops, Op{Kind: OpPushClip, Rect: Rect{X: x, Y: y, W: float32(paneW), H: float32(paneH)}})
		bg := Color{R: 40, G: 40, B: 40, A: 255}
		if p == 0 {
			bg = pane1Color
		} else if p == 7 {
			bg = pane8Color
		}
		s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: x + 4, Y: y + 4, W: float32(paneW - 8), H: float32(paneH - 8)}, Color: bg})
		// Base row fills inside each pane.
		for r := range 4 {
			s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: x + 10, Y: y + 20 + float32(r*24), W: float32(paneW - 20), H: 16}, Color: Color{R: 80, G: 90, B: 100, A: 255}})
		}
		if p == 0 {
			for r := range pane1Extra {
				s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: x + 10, Y: y + 120 + float32(r*24), W: 60, H: 16}, Color: Color{R: 255, A: 255}})
			}
		}
		if p == 7 {
			for r := range pane8Extra {
				s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: x + 10, Y: y + 120 + float32(r*24), W: 60, H: 16}, Color: Color{G: 255, A: 255}})
			}
		}
		s.Ops = append(s.Ops, Op{Kind: OpPopClip})
		s.EndRegion()
	}
	return s
}

// TestDifferRegionsIsolateNonAdjacentChanges verifies that simultaneous
// streaming mutations (including op insertions/deletions) in Pane 1 and Pane 8
// never swallow unchanged Panes 2-7 into the damage region, and that Match
// accurately maps shifted ops in Panes 2-7 back to the previous scene.
func TestDifferRegionsIsolateNonAdjacentChanges(t *testing.T) {
	const W, H = 1600, 800
	paneW, paneH := W/4, H/2
	s1 := makeEightPaneScene(W, H, 1, 2, Color{R: 40, A: 255}, Color{B: 40, A: 255})
	s2 := makeEightPaneScene(W, H, 3, 1, Color{R: 90, A: 255}, Color{B: 90, A: 255})

	d := Differ{Reach: 2}
	d.Diff(s1)
	d.Remember(s1)

	dmg, ok := d.Diff(s2)
	if !ok {
		t.Fatal("expected partial damage, got full redraw")
	}
	if len(dmg) != 2 {
		t.Fatalf("expected 2 disjoint damage rects (Pane 1 & Pane 8), got %d: %v", len(dmg), dmg)
	}
	pane1 := image.Rect(0, 0, paneW, paneH)
	pane8 := image.Rect(3*paneW, paneH, W, H)
	for _, r := range dmg {
		if !r.In(pane1) && !r.In(pane8) {
			t.Errorf("damage rect %v escaped Pane 1 and Pane 8", r)
		}
	}
	for p := 1; p <= 6; p++ {
		col, row := p%4, p/4
		pr := image.Rect(col*paneW, row*paneH, (col+1)*paneW, (row+1)*paneH)
		for _, r := range dmg {
			if r.Overlaps(pr) {
				t.Errorf("unchanged Pane %d (%v) was swallowed by damage rect %v", p+1, pr, r)
			}
		}
	}
	// Verify Match tracks shifted ops inside unchanged Pane 2.
	p2Begin := -1
	for j, op := range s2.Ops {
		if op.Kind == OpBeginRegion && op.RegionID == 2 {
			p2Begin = j
			break
		}
	}
	if p2Begin < 0 {
		t.Fatal("Pane 2 marker not found in s2")
	}
	prevIdx, matched := d.Match(p2Begin + 2)
	if !matched {
		t.Fatalf("expected shifted op in Pane 2 (j=%d) to match previous scene", p2Begin+2)
	}
	if s1.Ops[prevIdx] != s2.Ops[p2Begin+2] {
		t.Errorf("Match(%d) = %d (%+v), want identical to %+v", p2Begin+2, prevIdx, s1.Ops[prevIdx], s2.Ops[p2Begin+2])
	}
}

// TestDifferRegionsNested checks recursive isolation inside nested regions.
func TestDifferRegionsNested(t *testing.T) {
	build := func(composerColor Color) *Scene {
		s := &Scene{Width: 400, Height: 400}
		s.BeginRegion(1, 1)
		s.BeginRegion(101, 1)
		s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: 0, Y: 0, W: 400, H: 40}, Color: Color{R: 30, A: 255}})
		s.EndRegion()
		s.BeginRegion(102, 1)
		s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: 0, Y: 40, W: 400, H: 280}, Color: Color{G: 30, A: 255}})
		s.EndRegion()
		s.BeginRegion(103, 2)
		s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: 0, Y: 320, W: 400, H: 80}, Color: composerColor})
		s.EndRegion()
		s.EndRegion()
		return s
	}
	s1 := build(Color{B: 50, A: 255})
	s2 := build(Color{B: 120, A: 255})
	d := Differ{Reach: 1}
	d.Diff(s1)
	d.Remember(s1)
	dmg, ok := d.Diff(s2)
	if !ok || len(dmg) != 1 {
		t.Fatalf("got dmg=%v ok=%v, want 1 rect", dmg, ok)
	}
	want := image.Rect(0, 319, 400, 400) // composer y=320..400 outset by Reach=1
	if dmg[0] != want {
		t.Errorf("damage = %v, want %v", dmg[0], want)
	}
}

// TestDifferRegionsAddRemoveAndUnbalanced verifies region additions/removals
// and fallback when markers are unbalanced.
func TestDifferRegionsAddRemoveAndUnbalanced(t *testing.T) {
	s1 := &Scene{Width: 400, Height: 200}
	s1.BeginRegion(1, 1)
	s1.Ops = append(s1.Ops, Op{Kind: OpFill, Rect: Rect{X: 0, Y: 0, W: 50, H: 50}, Color: Color{R: 255, A: 255}})
	s1.EndRegion()
	s1.BeginRegion(2, 1)
	s1.Ops = append(s1.Ops, Op{Kind: OpFill, Rect: Rect{X: 100, Y: 0, W: 50, H: 50}, Color: Color{G: 255, A: 255}})
	s1.EndRegion()

	s2 := &Scene{Width: 400, Height: 200}
	s2.BeginRegion(2, 1)
	s2.Ops = append(s2.Ops, Op{Kind: OpFill, Rect: Rect{X: 100, Y: 0, W: 50, H: 50}, Color: Color{G: 255, A: 255}})
	s2.EndRegion()
	s2.BeginRegion(3, 1)
	s2.Ops = append(s2.Ops, Op{Kind: OpFill, Rect: Rect{X: 300, Y: 0, W: 50, H: 50}, Color: Color{B: 255, A: 255}})
	s2.EndRegion()

	d := Differ{Reach: 1}
	d.Diff(s1)
	d.Remember(s1)
	dmg, ok := d.Diff(s2)
	if !ok {
		t.Fatal("expected partial damage")
	}
	if len(dmg) != 2 {
		t.Fatalf("expected 2 rects (removed region 1 & added region 3), got %v", dmg)
	}
	for _, r := range dmg {
		if r.Overlaps(image.Rect(100, 0, 150, 50)) {
			t.Errorf("unchanged region 2 damaged: %v", dmg)
		}
	}

	// Unbalanced region marker must fall back cleanly without panicking.
	bad := &Scene{Width: 400, Height: 200, Ops: []Op{
		BeginRegionOp(1, 1),
		{Kind: OpFill, Rect: Rect{X: 10, Y: 10, W: 20, H: 20}, Color: Color{R: 255, A: 255}},
	}}
	d.Remember(s2)
	if _, ok := d.Diff(bad); !ok {
		t.Fatal("expected fallback diff to succeed")
	}
}

// TestDifferMaxRects32 verifies that up to 32 disjoint damage rectangles are
// preserved and merging past 32 merges the least-growth pair instead of
// collapsing everything into one full-screen box.
func TestDifferMaxRects32(t *testing.T) {
	if maxRects != 32 {
		t.Fatalf("maxRects = %d, want 32", maxRects)
	}
	var rects []image.Rectangle
	for i := range 20 {
		x := i * 40
		rects = addRect(rects, image.Rect(x, 0, x+10, 10))
	}
	if len(rects) != 20 {
		t.Fatalf("got %d rects, want 20 disjoint rects", len(rects))
	}
	for i := 20; i < 40; i++ {
		x := i * 40
		rects = addRect(rects, image.Rect(x, 0, x+10, 10))
	}
	if len(rects) != 32 {
		t.Fatalf("got %d rects after 40 inserts, want 32", len(rects))
	}
	// Verify pairwise disjointness and that total area stayed far below the
	// full bounding box.
	total := 0
	var union image.Rectangle
	for i, r := range rects {
		total += r.Dx() * r.Dy()
		union = union.Union(r)
		for _, o := range rects[i+1:] {
			if r.Overlaps(o) {
				t.Errorf("damage rects overlap: %v and %v", r, o)
			}
		}
	}
	if total >= union.Dx()*union.Dy() {
		t.Errorf("expected least-growth merge, got total=%d >= union=%d", total, union.Dx()*union.Dy())
	}
}

// TestDifferSteadyRegionScene verifies identical region scenes take the steady
// zero-damage fast path.
func TestDifferSteadyRegionScene(t *testing.T) {
	s := makeEightPaneScene(800, 400, 1, 1, Color{R: 40, A: 255}, Color{B: 40, A: 255})
	d := Differ{Reach: 2}
	d.Diff(s)
	d.Remember(s)
	dmg, ok := d.Diff(s)
	if !ok || len(dmg) != 0 {
		t.Fatalf("steady region scene: dmg=%v ok=%v, want empty,true", dmg, ok)
	}
	if d.pre != len(s.Ops) {
		t.Fatalf("expected steady pre=%d, got %d", len(s.Ops), d.pre)
	}
}

// TestDifferRegionsReorderedDamagesOverlap verifies that swapping two
// overlapping regions (Z-order inversion) with unchanged interiors still
// produces damage covering their overlap (P0-2a).
func TestDifferRegionsReorderedDamagesOverlap(t *testing.T) {
	make := func(firstID, secondID uint64, firstColor, secondColor Color) *Scene {
		s := &Scene{Width: 300, Height: 300}
		s.BeginRegion(firstID, 1)
		s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: 20, Y: 20, W: 100, H: 100}, Color: firstColor})
		s.EndRegion()
		s.BeginRegion(secondID, 1)
		s.Ops = append(s.Ops, Op{Kind: OpFill, Rect: Rect{X: 60, Y: 60, W: 100, H: 100}, Color: secondColor})
		s.EndRegion()
		return s
	}
	red, blue := Color{R: 255, A: 255}, Color{B: 255, A: 255}
	s1 := make(1, 2, red, blue)
	s2 := make(2, 1, blue, red)
	d := Differ{Reach: 1}
	d.Diff(s1)
	d.Remember(s1)
	dmg, ok := d.Diff(s2)
	if !ok {
		t.Fatal("expected partial damage, got full redraw")
	}
	overlap := image.Rect(60, 60, 120, 120)
	covered := false
	for _, r := range dmg {
		if overlap.In(r) {
			covered = true
			break
		}
	}
	if !covered {
		t.Fatalf("reordered overlapping regions missed overlap %v: dmg=%v", overlap, dmg)
	}
}

// TestDifferOuterClipAddedAroundRegion verifies that adding or removing an
// outer OpPushClip around an unchanged region damages the clipped/unclipped
// bounds inside that region (P0-2b).
func TestDifferOuterClipAddedAroundRegion(t *testing.T) {
	unclipped := &Scene{Width: 400, Height: 200}
	unclipped.BeginRegion(1, 1)
	unclipped.Ops = append(unclipped.Ops, Op{Kind: OpFill, Rect: Rect{X: 10, Y: 10, W: 200, H: 100}, Color: Color{R: 255, A: 255}})
	unclipped.EndRegion()

	clipped := &Scene{Width: 400, Height: 200}
	clipped.Ops = append(clipped.Ops, Op{Kind: OpPushClip, Rect: Rect{X: 0, Y: 0, W: 100, H: 200}})
	clipped.BeginRegion(1, 1)
	clipped.Ops = append(clipped.Ops, Op{Kind: OpFill, Rect: Rect{X: 10, Y: 10, W: 200, H: 100}, Color: Color{R: 255, A: 255}})
	clipped.EndRegion()
	clipped.Ops = append(clipped.Ops, Op{Kind: OpPopClip})

	lost := image.Rect(105, 10, 210, 110)
	for _, pair := range [][2]*Scene{{unclipped, clipped}, {clipped, unclipped}} {
		d := Differ{Reach: 1}
		d.Diff(pair[0])
		d.Remember(pair[0])
		dmg, ok := d.Diff(pair[1])
		if !ok {
			t.Fatal("expected partial damage")
		}
		covered := false
		for _, r := range dmg {
			if lost.In(r) {
				covered = true
				break
			}
		}
		if !covered {
			t.Errorf("clip change missed %v: dmg=%v", lost, dmg)
		}
	}
}
