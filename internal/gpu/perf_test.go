package gpu

import (
	"image"
	"math"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func makeMultiPaneGlyphScene(w, h, panes, rowsPerPane, glyphsPerRow int) *scene.Scene {
	atlas := &scene.Atlas{W: 256, H: 256}
	s := &scene.Scene{Width: w, Height: h, MaskAtlas: atlas, ColorAtlas: atlas}
	cols := 4
	rows := (panes + cols - 1) / cols
	paneW := w / cols
	paneH := h / rows
	for p := range panes {
		col := p % cols
		row := p / cols
		x0 := float32(col * paneW)
		y0 := float32(row * paneH)
		s.BeginRegion(uint64(p+1), 1)
		s.Ops = append(s.Ops, scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{X: x0, Y: y0, W: float32(paneW), H: float32(paneH)}})
		s.Ops = append(s.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: x0 + 2, Y: y0 + 2, W: float32(paneW - 4), H: float32(paneH - 4)}, Color: scene.Color{R: 30, G: 30, B: 30, A: 255}})
		for r := range rowsPerPane {
			ry := y0 + 16 + float32(r*20)
			if ry+16 > y0+float32(paneH) {
				break
			}
			start := int32(len(s.Glyphs))
			for g := range glyphsPerRow {
				gx := x0 + 10 + float32(g*7)
				if gx+6 > x0+float32(paneW)-6 {
					break
				}
				s.Glyphs = append(s.Glyphs, scene.Glyph{
					X: gx, Y: ry, W: 6, H: 12,
					U: 1, V: 1, UW: 6, VH: 12,
					Color: scene.Color{R: 220, G: 220, B: 220, A: 255},
				})
			}
			end := int32(len(s.Glyphs))
			if end > start {
				s.Ops = append(s.Ops, scene.Op{Kind: scene.OpGlyphs, Start: start, End: end})
			}
		}
		s.Ops = append(s.Ops, scene.Op{Kind: scene.OpPopClip})
		s.EndRegion()
	}
	return s
}

// TestBuildDamagedPreCulling verifies that passing a single-pane dirty rect to
// BuildDamaged skips encoding instances outside that rect while preserving all
// instances overlapping the dirty rect and keeping OpStart aligned with s.Ops.
func TestBuildDamagedPreCulling(t *testing.T) {
	s := makeMultiPaneGlyphScene(1600, 800, 8, 16, 40)
	imgFn := func(*scene.Image) uintptr { return 1 }

	full := Builder{Classes: true, ClipSkip: true}
	full.Build(s, imgFn)
	if len(full.Instances) < 2000 {
		t.Fatalf("expected large scene, got %d instances", len(full.Instances))
	}

	dirty := []Scissor{{Left: 0, Top: 0, Right: 400, Bottom: 400}}
	part := Builder{Classes: true, ClipSkip: true}
	part.BuildDamaged(s, imgFn, dirty)

	if len(part.OpStart) != len(s.Ops)+1 {
		t.Fatalf("OpStart len = %d, want %d", len(part.OpStart), len(s.Ops)+1)
	}
	if part.Pruned == 0 {
		t.Fatal("expected BuildDamaged to prune ops outside dirty rect")
	}
	if len(part.Instances)*5 >= len(full.Instances) {
		t.Fatalf("expected >5x instance reduction: partial=%d full=%d", len(part.Instances), len(full.Instances))
	}
	// Every emitted instance must overlap the dirty rect.
	for i, in := range part.Instances {
		if in.Rect[0] >= float32(dirty[0].Right) || in.Rect[1] >= float32(dirty[0].Bottom) {
			t.Errorf("instance %d at (%v,%v) escaped dirty rect %v", i, in.Rect[0], in.Rect[1], dirty[0])
		}
	}

	// Single-line dirty rect inside a glyph run must skip individual off-rect glyphs too.
	lineDirty := []Scissor{{Left: 10, Top: 16, Right: 50, Bottom: 28}}
	line := Builder{Classes: true, ClipSkip: true}
	line.BuildDamaged(s, imgFn, lineDirty)
	if len(line.Instances) >= 20 {
		t.Fatalf("expected per-glyph pre-culling for line dirty rect, got %d instances", len(line.Instances))
	}
}

// TestCull32Occluders verifies that 12 simultaneous opaque panels (8 panes +
// sidebar + inspector + 2 nested panels) all stay active in the occluder set
// and cull ops behind every panel without evicting the smallest panels.
func TestCull32Occluders(t *testing.T) {
	if cullOccluders != 32 {
		t.Fatalf("cullOccluders = %d, want 32", cullOccluders)
	}
	s := &scene.Scene{Width: 1600, Height: 900}
	// Add 12 hidden small fills (one behind each of 12 opaque panels of
	// decreasing sizes so panel #12 would have been evicted under the old limit of 8).
	type panel struct{ x, y, w, h float32 }
	panels := make([]panel, 12)
	for i := range 12 {
		w := float32(220 - i*10) // 220..110 px wide, strictly decreasing
		h := float32(200)
		x := float32((i % 6) * 250)
		y := float32((i / 6) * 300)
		panels[i] = panel{x, y, w, h}
		s.Ops = append(s.Ops, scene.Op{
			Kind:  scene.OpFill,
			Rect:  scene.Rect{X: x + 20, Y: y + 20, W: 30, H: 30},
			Color: scene.Color{R: 255, A: 255},
		})
	}
	// Draw the 12 opaque panels in largest-to-smallest order so in the backward
	// pass panels #12..#9 are seen FIRST and would be replaced if cap < 12;
	// reverse so largest 8 are seen LAST (in the backward pass largest are seen first!).
	for i := range 12 {
		p := panels[i]
		s.Ops = append(s.Ops, scene.Op{
			Kind:  scene.OpFill,
			Rect:  scene.Rect{X: p.x, Y: p.y, W: p.w, H: p.h},
			Color: scene.Color{R: 40, G: 40, B: 40, A: 255},
		})
	}
	b := Builder{Classes: true}
	b.Build(s, func(*scene.Image) uintptr { return 1 })
	if b.Culled != 12 {
		t.Fatalf("Culled = %d, want 12 (all 12 hidden fills behind 12 opaque panels)", b.Culled)
	}
}

// TestJoinNonOverlappingSameClassBatches verifies that adjacent same-class
// batches from non-overlapping clipped sibling panes merge into a single batch
// when their instances fit inside their scissors, while partially clipped
// instances stay separate.
func TestJoinNonOverlappingSameClassBatches(t *testing.T) {
	red := scene.Color{R: 255, A: 255}
	s := &scene.Scene{Width: 1600, Height: 400}
	for p := range 8 {
		x := float32(p * 200)
		s.Ops = append(s.Ops,
			scene.Op{Kind: scene.OpPushClip, Rect: scene.Rect{X: x, Y: 0, W: 200, H: 400}},
			scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: x + 10, Y: 10, W: 100, H: 100}, Color: red},
			scene.Op{Kind: scene.OpPopClip},
		)
	}
	b := Builder{Classes: true}
	b.Build(s, func(*scene.Image) uintptr { return 1 })
	if len(b.Batches) != 1 {
		t.Fatalf("expected 8 non-overlapping same-class pane batches to merge into 1, got %d: %+v", len(b.Batches), b.Batches)
	}
	if b.Batches[0].Count != 8 || b.Batches[0].Class != ClassPlain {
		t.Fatalf("unexpected merged batch: %+v", b.Batches[0])
	}
	if b.Batches[0].Scissor != (Scissor{0, 0, 1600, 400}) {
		t.Fatalf("merged scissor = %v, want {0 0 1600 400}", b.Batches[0].Scissor)
	}

	// If an instance extends past its pane scissor (clipped by the edge), it
	// must NOT merge with its neighbor.
	clipped := &scene.Scene{Width: 400, Height: 200, Ops: []scene.Op{
		{Kind: scene.OpPushClip, Rect: scene.Rect{X: 0, Y: 0, W: 200, H: 200}},
		{Kind: scene.OpFill, Rect: scene.Rect{X: 150, Y: 10, W: 100, H: 40}, Color: red},
		{Kind: scene.OpPopClip},
		{Kind: scene.OpPushClip, Rect: scene.Rect{X: 200, Y: 0, W: 200, H: 200}},
		{Kind: scene.OpFill, Rect: scene.Rect{X: 220, Y: 10, W: 60, H: 40}, Color: red},
		{Kind: scene.OpPopClip},
	}}
	b.Build(clipped, func(*scene.Image) uintptr { return 1 })
	if len(b.Batches) != 2 {
		t.Fatalf("expected clipped instance to stay separate (2 batches), got %d: %+v", len(b.Batches), b.Batches)
	}
}

func BenchmarkBuildEightPanesFull(b *testing.B) {
	s := makeMultiPaneGlyphScene(1920, 1080, 8, 24, 60)
	bld := Builder{Classes: true, ClipSkip: true}
	imgFn := func(*scene.Image) uintptr { return 1 }
	for b.Loop() {
		bld.Build(s, imgFn)
	}
	b.ReportMetric(float64(len(bld.Instances)), "instances")
	b.ReportMetric(float64(len(bld.Batches)), "batches")
	b.ReportMetric(float64(len(bld.Instances)*InstanceSize), "vb_bytes")
}

func BenchmarkBuildEightPanesOneDirty(b *testing.B) {
	s := makeMultiPaneGlyphScene(1920, 1080, 8, 24, 60)
	bld := Builder{Classes: true, ClipSkip: true}
	imgFn := func(*scene.Image) uintptr { return 1 }
	dirty := []Scissor{{Left: 0, Top: 0, Right: 480, Bottom: 540}}
	for b.Loop() {
		bld.BuildDamaged(s, imgFn, dirty)
	}
	b.ReportMetric(float64(len(bld.Instances)), "instances")
	b.ReportMetric(float64(len(bld.Batches)), "batches")
	b.ReportMetric(float64(len(bld.Instances)*InstanceSize), "vb_bytes")
}

func BenchmarkBuildEightPanesOneLineDirty(b *testing.B) {
	s := makeMultiPaneGlyphScene(1920, 1080, 8, 24, 60)
	bld := Builder{Classes: true, ClipSkip: true}
	imgFn := func(*scene.Image) uintptr { return 1 }
	dirty := []Scissor{{Left: 0, Top: 16, Right: 480, Bottom: 36}}
	for b.Loop() {
		bld.BuildDamaged(s, imgFn, dirty)
	}
	b.ReportMetric(float64(len(bld.Instances)), "instances")
	b.ReportMetric(float64(len(bld.Batches)), "batches")
	b.ReportMetric(float64(len(bld.Instances)*InstanceSize), "vb_bytes")
}

// TestBuildDamagedGlyphRunAllSkippedMarksPruned checks that a glyph run whose
// bounding box touches damage in blank space between glyphs sets WasPruned(i)
// and does not trigger a false pipeline change in Pipelines.Damage (P1-4c).
func TestBuildDamagedGlyphRunAllSkippedMarksPruned(t *testing.T) {
	atlas := &scene.Atlas{W: 64, H: 64}
	s := &scene.Scene{
		Width: 400, Height: 100, MaskAtlas: atlas, ColorAtlas: atlas,
		Glyphs: []scene.Glyph{
			{X: 10, Y: 10, W: 8, H: 12, U: 1, V: 1, UW: 8, VH: 12, Color: scene.Color{A: 255}},
			{X: 100, Y: 10, W: 8, H: 12, U: 1, V: 1, UW: 8, VH: 12, Color: scene.Color{A: 255}},
		},
		Ops: []scene.Op{{Kind: scene.OpGlyphs, Start: 0, End: 2}},
	}
	var b Builder
	b.Classes = true
	var d scene.Differ
	d.Reach = 1
	d.Diff(s)
	b.Build(s, func(*scene.Image) uintptr { return 1 })
	var pipes Pipelines
	pipeFn := func(i int) uint64 { return uint64(b.Batches[i].Class) + 1 }
	pipes.Damage(&b, pipeFn, &d, nil, false)
	pipes.Remember()
	d.Remember(s)

	// Dirty rect sits strictly in the blank gap between glyphs x=18..100.
	d.Diff(s)
	b.BuildDamaged(s, func(*scene.Image) uintptr { return 1 }, []Scissor{{Left: 40, Top: 10, Right: 60, Bottom: 22}})
	if !b.WasPruned(0) {
		t.Fatal("expected op 0 to be marked pruned when all glyphs miss damage")
	}
	extra := pipes.Damage(&b, pipeFn, &d, nil, true)
	if len(extra) != 0 {
		t.Fatalf("expected no false pipeline change damage, got %v", extra)
	}
}

// TestPipelinesCarry verifies that Carry remaps cached pipeline keys across
// shifted ops when a frame skips rebuilding (P1-4b).
func TestPipelinesCarry(t *testing.T) {
	s1 := &scene.Scene{Width: 100, Height: 100}
	s1.BeginRegion(1, 1)
	s1.Ops = append(s1.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: -50, Y: 0, W: 10, H: 10}, Color: scene.Color{R: 255, A: 255}})
	s1.EndRegion()
	s1.BeginRegion(2, 1)
	s1.Ops = append(s1.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 10, Y: 10, W: 20, H: 20}, Color: scene.Color{G: 255, A: 255}})
	s1.EndRegion()

	var b Builder
	b.Classes = true
	b.Build(s1, func(*scene.Image) uintptr { return 1 })
	var d scene.Differ
	d.Reach = 1
	d.Diff(s1)
	var p Pipelines
	pipeFn := func(i int) uint64 { return uint64(b.Batches[i].Class) + 10 }
	p.Damage(&b, pipeFn, &d, nil, false)
	p.Remember()
	d.Remember(s1)

	// Insert an offscreen op in region 1 so region 2 shifts by +1.
	s2 := &scene.Scene{Width: 100, Height: 100}
	s2.BeginRegion(1, 2)
	s2.Ops = append(s2.Ops,
		scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: -50, Y: 0, W: 10, H: 10}, Color: scene.Color{R: 255, A: 255}},
		scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: -40, Y: 0, W: 10, H: 10}, Color: scene.Color{B: 255, A: 255}},
	)
	s2.EndRegion()
	s2.BeginRegion(2, 1)
	s2.Ops = append(s2.Ops, scene.Op{Kind: scene.OpFill, Rect: scene.Rect{X: 10, Y: 10, W: 20, H: 20}, Color: scene.Color{G: 255, A: 255}})
	s2.EndRegion()

	d.Diff(s2)
	p.Carry(&d, len(s2.Ops))
	d.Remember(s2)
	if len(p.last) != len(s2.Ops) {
		t.Fatalf("Carry len = %d, want %d", len(p.last), len(s2.Ops))
	}
	if p.last[len(s2.Ops)-2] == 0 {
		t.Fatalf("expected shifted region 2 op key to be preserved, got %v", p.last)
	}
	_ = image.Rectangle{}
}

// TestJoinNonOverlappingRespectsContinuousAndNaN checks hardening in joinLast
// and batchContained against Continuous mismatch and NaN coordinates.
func TestJoinNonOverlappingRespectsContinuousAndNaN(t *testing.T) {
	red := scene.Color{R: 255, A: 255}
	s := &scene.Scene{Width: 400, Height: 200, Ops: []scene.Op{
		{Kind: scene.OpPushClip, Rect: scene.Rect{X: 0, Y: 0, W: 200, H: 200}},
		{Kind: scene.OpFill, Rect: scene.Rect{X: 10, Y: 10, W: 60, H: 40}, Radii: scene.Uniform(6), Continuous: false, Color: red},
		{Kind: scene.OpPopClip},
		{Kind: scene.OpPushClip, Rect: scene.Rect{X: 200, Y: 0, W: 200, H: 200}},
		{Kind: scene.OpFill, Rect: scene.Rect{X: 220, Y: 10, W: 60, H: 40}, Radii: scene.Uniform(6), Continuous: true, Color: red},
		{Kind: scene.OpPopClip},
	}}
	b := Builder{Classes: true}
	b.Build(s, func(*scene.Image) uintptr { return 1 })
	if len(b.Batches) != 2 {
		t.Fatalf("Continuous mismatch should stay 2 batches, got %d: %+v", len(b.Batches), b.Batches)
	}

	b.Instances = []Instance{{Rect: [4]float32{float32(math.NaN()), 10, 20, 20}}}
	bt := Batch{Start: 0, Count: 1, Scissor: Scissor{0, 0, 200, 200}}
	if b.batchContained(&bt) {
		t.Fatal("batchContained returned true for NaN rect")
	}
}
