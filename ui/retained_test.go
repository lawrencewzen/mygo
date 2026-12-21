package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
)

// TestAnimationPointerMovePreservesRepaintParts verifies that a no-op
// PointerMove during a 30fps AnimationFrameRate pulse animation keeps the
// frame on repaintParts (0 rebuilds), while changing hover/modifiers/press
// triggers a rebuild as needed.
func TestAnimationPointerMovePreservesRepaintParts(t *testing.T) {
	draws := 0
	tt := newRepaintTester(func(c *context) {
		coreColumn(c).Fill().Children(func() {
			coreBox(c).Size(60, 20).Draw(func(p *Painter, r Rect) {
				draws++
				p.AnimationFrameRate(30)
				p.Fill(r, RGB(40, 120, 240), 4)
			})
			b := coreBox(c).Size(60, 20).Cursor(CursorPointer)
			if b.Hovered() {
				b.Background(RGB(200, 200, 200))
			}
		})
	})
	tt.h.hz = 60
	tt.rt.changed()
	tt.frame(0)
	// First pointer move into empty space (150, 50) establishes pointerIn with
	// no hover/cursor/pressed change.
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: 150, Y: 50})
	if built, _ := tt.frame(34 * time.Millisecond); built {
		t.Fatal("no-op PointerMove broke repaintParts during 30fps animation")
	}
	// Second no-op pointer move in empty space stays on repaintParts.
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: 160, Y: 60})
	if built, _ := tt.frame(34 * time.Millisecond); built {
		t.Fatal("repeated no-op PointerMove broke repaintParts during 30fps animation")
	}
	// Moving onto the hover-reading button with CursorPointer DOES trigger a rebuild.
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: 30, Y: 30})
	if built, _ := tt.frame(34 * time.Millisecond); !built {
		t.Fatal("PointerMove changing hover/cursor did not rebuild")
	}
	if draws == 0 {
		t.Fatal("expected pulse animation Draw to execute")
	}
}

// TestTryScrollRepaintWithNonIntersectingWebViewAndOverlay verifies that an
// active WebView or Overlay on the right side does NOT block tryScrollRepaint
// for a List scrolling on the left side, while an overlapping WebView or
// Overlay properly falls back to full runFrame.
func TestTryScrollRepaintWithNonIntersectingWebViewAndOverlay(t *testing.T) {
	items := make([]string, 200)
	for i := range items {
		items[i] = fmt.Sprintf("row-%d", i)
	}
	var ls ListState
	ls.Overscan = 8
	showWeb := false
	webOverlap := false
	showOverlay := false
	overlayOverlap := false
	dummyWeb := &testWebView{name: "browser"}

	tt := newRepaintTester(func(c *context) {
		coreRow(c).Size(400, 200).Children(func() {
			// Left pane: scrollable List at [0, 0, 200, 200]
			coreList(c, &ls, len(items), func(i int) {
				coreBox(c).Height(24).Width(200).Children(func() {
					coreText(c, items[i])
				})
			}).Width(200).Height(200).Clip()
			// Right pane: optional WebView at [200, 0, 200, 200]
			if showWeb && !webOverlap {
				coreWebView(c, dummyWeb).Width(200).Height(200)
			}
		})
		if showWeb && webOverlap {
			coreWebView(c, dummyWeb).Absolute().Left(50).Top(20).Width(80).Height(80)
		}
		if showOverlay {
			ov := c.overlayRoot()
			left := float32(260)
			if overlayOverlap {
				left = 50
			}
			ov.Children(func() {
				coreBox(c).Absolute().Left(left).Top(20).Width(80).Height(60).Background(RGB(255, 255, 255))
			})
		}
	})
	tt.h.w, tt.h.h = 400, 200
	tt.Frame()

	scrollCheck := func(label string, wantZeroRebuild bool) {
		t.Helper()
		buildsBefore := tt.builds
		tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: 100, Y: 100})
		tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 100, Y: 100, DY: 24, Precise: true})
		if !tt.rt.scrollOnly {
			t.Fatalf("%s: expected scrollOnly to be scheduled", label)
		}
		tt.frame(16 * time.Millisecond)
		rebuilt := tt.builds > buildsBefore
		if wantZeroRebuild && rebuilt {
			t.Errorf("%s: expected tryScrollRepaint (0 rebuilds), got %d rebuilds", label, tt.builds-buildsBefore)
		}
		if !wantZeroRebuild && !rebuilt {
			t.Errorf("%s: expected fallback to runFrame (>=1 rebuild), got 0 rebuilds", label)
		}
	}

	// Non-intersecting WebView on the right -> fast path!
	showWeb, webOverlap = true, false
	tt.Frame()
	scrollCheck("non-intersecting WebView", true)

	// Overlapping WebView on the left -> fallback!
	showWeb, webOverlap = true, true
	tt.Frame()
	scrollCheck("overlapping WebView", false)

	// Non-intersecting Overlay on the right -> fast path!
	showWeb, showOverlay, overlayOverlap = false, true, false
	tt.Frame()
	scrollCheck("non-intersecting Overlay", true)

	// Overlapping Overlay on the left -> fallback!
	showOverlay, overlayOverlap = true, true
	tt.Frame()
	scrollCheck("overlapping Overlay", false)
}

// TestLayoutCacheInlineTextReuse verifies that paragraphs containing inline
// elements (e.g. links) reuse their layout when unchanged instead of poisoning
// the entire ancestor chain, and invalidate properly when inline content changes.
func TestLayoutCacheInlineTextReuse(t *testing.T) {
	linkText := "click here"
	linkWeight := 400
	var paraNode *node
	var wrapNode *node
	tt := coreNewTester(func(c *context) {
		wrapNode = coreColumn(c).Width(240).Height(80).Children(func() {
			paraNode = coreText(c, "See ").Children(func() {
				coreText(c, linkText).FontWeight(linkWeight).TextColor(RGB(0, 100, 220))
				coreText(c, " for details.")
			})
		})
	}, 300, 120)
	tt.Frame()
	tt.Frame()
	if paraNode.lay&layReuse == 0 {
		t.Fatal("expected paragraph with inline children to achieve layReuse on steady frame")
	}
	if wrapNode.lay&layReuse == 0 {
		t.Fatal("expected parent container of inline-text paragraph to achieve layReuse")
	}
	// Changing inline text invalidates layout.
	linkText = "visit this much longer link label"
	tt.Frame()
	if paraNode.lay&layReuse != 0 {
		t.Fatal("expected paragraph to invalidate layReuse when inline text changes")
	}
	tt.Frame()
	if paraNode.lay&layReuse == 0 {
		t.Fatal("expected paragraph to regain layReuse once inline text stabilizes")
	}
	// Changing inline font weight invalidates layout.
	linkWeight = 800
	tt.Frame()
	if paraNode.lay&layReuse != 0 {
		t.Fatal("expected paragraph to invalidate layReuse when inline weight changes")
	}
}

// TestRelayoutBoundaryContainsVolatility verifies that fixed-size containers
// marked with RelayoutBoundary prevent inner List / Input volatility from
// bubbling up and poisoning the root or sibling panes.
func TestRelayoutBoundaryContainsVolatility(t *testing.T) {
	const panes = 4
	lists := make([]ListState, panes)
	inputs := make([]string, panes)
	var rootRow *node
	var paneNodes [panes]*node
	tt := coreNewTester(func(c *context) {
		rootRow = coreRow(c).Width(800).Height(200).Children(func() {
			for i := range panes {
				p := i
				paneNodes[p] = coreColumn(c).Width(200).Height(200).RelayoutBoundary().Clip().Children(func() {
					coreTextInputBase(c, &inputs[p]).Width(180).Height(28)
					coreList(c, &lists[p], 20, func(row int) {
						coreText(c, fmt.Sprintf("p%d-r%d", p, row)).Height(20)
					}).Width(180).Height(150).Clip()
				})
			}
		})
	}, 800, 200)
	tt.Frame()
	tt.Frame()
	if rootRow.lay&layReuse == 0 {
		t.Fatal("expected rootRow to achieve layReuse when child panes are strict RelayoutBoundaries")
	}
	// Even with volatile List + Input inside every pane, rootRow still reuses layout.
	inputs[0] = "typing"
	tt.Frame()
	if rootRow.lay&layReuse == 0 {
		t.Fatal("expected rootRow to stay layReuse when pane 0 input changes inside RelayoutBoundary")
	}
}

// TestRetainedLayerSkipsBuildLayoutPaint verifies that unchanged RetainedLayers
// skip buildFn, layout, and paint, emit a single OpImage referencing their
// offscreen canvas, and match uncached rendering.
func TestRetainedLayerSkipsBuildLayoutPaint(t *testing.T) {
	const nPanes = 8
	var revs [nPanes]uint64
	var builds [nPanes]int
	for i := range revs {
		revs[i] = 1
	}
	bg := RGB(248, 249, 250)
	view := func(useRetain bool) func(c *context) {
		return func(c *context) {
			ctx := makeContext(c)
			coreRow(c).Width(800).Height(400).Wrap().Children(func() {
				for i := range nPanes {
					idx := i
					if useRetain {
						RetainLayer(ctx, idx, LayerSpec{
							Rev:      revs[idx],
							W:        200,
							H:        200,
							OpaqueBG: bg,
						}, func(c *Context) {
							builds[idx]++
							Column(c).Fill().Background(bg).Padding(8).Children(func() {
								Text(c, fmt.Sprintf("Pane %d rev %d", idx, revs[idx])).FontSize(14)
							})
						})
					} else {
						coreColumn(c).Width(200).Height(200).Background(bg).Padding(8).Children(func() {
							coreText(c, fmt.Sprintf("Pane %d rev %d", idx, revs[idx])).FontSize(14)
						})
					}
				}
			})
		}
	}

	rt := coreNewTester(view(true), 800, 400)
	plain := coreNewTester(view(false), 800, 400)

	// Record baseline build count after tester initialization.
	baseBuilds := builds
	// Steady frame: 0 rebuilds on all 8 panes.
	rt.Frame()
	for i := range nPanes {
		if builds[i] != baseBuilds[i] {
			t.Fatalf("pane %d rebuilt on steady frame: got %d want %d", i, builds[i], baseBuilds[i])
		}
	}

	// Count OpImage ops in main scene: exactly 8 (one per retained layer).
	imgOps := 0
	for i := range rt.rt.scene.Ops {
		if rt.rt.scene.Ops[i].Kind == scene.OpImage {
			imgOps++
		}
	}
	if imgOps != nPanes {
		t.Fatalf("expected %d OpImage quads in compositor scene, got %d", nPanes, imgOps)
	}

	// Verify OpaqueBG preserved on offscreen canvas (ClearType-safe opaque target).
	for id, entry := range rt.rt.retainedLayers {
		if entry.canvas == nil || entry.canvas.img.Scene.Background.A != 255 || entry.canvas.img.Scene.Clear.A != 255 {
			t.Errorf("layer %d canvas not cleared opaque: bg=%+v clear=%+v", id, entry.canvas.img.Scene.Background, entry.canvas.img.Scene.Clear)
		}
	}

	// Bump ONLY pane 3: only pane 3 rebuilds; panes 0,1,2,4,5,6,7 stay unchanged.
	revs[3]++
	rt.Frame()
	plain.Frame()
	for i := range nPanes {
		want := baseBuilds[i]
		if i == 3 {
			want = baseBuilds[i] + 1
		}
		if builds[i] != want {
			t.Errorf("after bumping pane 3, pane %d builds=%d want=%d", i, builds[i], want)
		}
	}

	if d := sameImage(rt.Image(), plain.Image()); d != "" {
		t.Fatalf("retained layer output differs from plain render: %s", d)
	}
}

// TestRetainedLayerTwoLevelHitTestAndInteraction verifies that after buildFn is
// skipped on cache hit, clicking a button, label queries, and focus still work.
func TestRetainedLayerTwoLevelHitTestAndInteraction(t *testing.T) {
	clicked := 0
	rev := uint64(1)
	builds := 0
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		coreRow(c).Width(400).Height(120).Children(func() {
			RetainLayer(ctx, "left", LayerSpec{Rev: rev, W: 200, H: 120, OpaqueBG: RGB(255, 255, 255)}, func(c *Context) {
				builds++
				Column(c).Fill().Padding(10).Children(func() {
					if Button(c, "Action").Clicked() {
						clicked++
					}
					Text(c, "Static Pane")
				})
			})
			RetainLayer(ctx, "right", LayerSpec{Rev: 1, W: 200, H: 120, OpaqueBG: RGB(255, 255, 255)}, func(c *Context) {
				Column(c).Fill().Padding(10).Children(func() {
					Text(c, "Other Pane")
				})
			})
		})
	}, 400, 120)
	// Warm up cache so buildFn is skipped on steady frame.
	tt.Frame()
	if builds != 1 {
		t.Fatalf("initial builds=%d want 1", builds)
	}
	tt.Frame()
	if builds != 1 {
		t.Fatalf("steady frame should skip buildFn: builds=%d want 1", builds)
	}
	if !tt.HasText("Static Pane") {
		t.Fatal("retained labels should remain visible when buildFn is skipped")
	}
	// Click the button inside the retained layer via two-level hit test.
	if err := tt.Click("Action"); err != nil {
		t.Fatalf("Click failed on retained layer button: %v", err)
	}
	if clicked != 1 {
		t.Fatalf("clicked=%d want 1", clicked)
	}
}

// TestRetainedLayerHolePassThrough verifies that Hole: true never bakes a
// WebView into an offscreen canvas.
func TestRetainedLayerHolePassThrough(t *testing.T) {
	dummyWeb := &testWebView{name: "browser"}
	builds := 0
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		RetainLayer(ctx, "browser-pane", LayerSpec{
			Rev:  1,
			W:    300,
			H:    200,
			Hole: true,
		}, func(c *Context) {
			builds++
			WebView(c, dummyWeb).Fill()
		})
	}, 300, 200)
	before := builds
	tt.Frame()
	tt.Frame()
	if builds != before+2 {
		t.Fatalf("Hole:true layer should not skip buildFn: builds=%d want %d", builds, before+2)
	}
	holeOps := 0
	for i := range tt.rt.scene.Ops {
		if tt.rt.scene.Ops[i].Kind == scene.OpHole {
			holeOps++
		}
	}
	if holeOps != 1 {
		t.Fatalf("expected 1 OpHole in main swapchain scene, got %d", holeOps)
	}
}

// BenchmarkRetainedLayer8Pane benchmarks an 8-pane layout (each pane with
// 40 styled message rows + header + button) comparing plain immediate-mode
// rendering against RetainLayer with SetNoPresent (isolating CPU UI/layout/
// paint/scene cost as on D3D11/Metal).
func BenchmarkRetainedLayer8Pane(b *testing.B) {
	const (
		nPanes     = 8
		rowsPerPan = 40
		versions   = 64
	)
	var staticRows [nPanes][rowsPerPan]string
	var tailRows [nPanes][versions]string
	for p := range nPanes {
		for r := range rowsPerPan {
			staticRows[p][r] = fmt.Sprintf("Pane %d msg %d: retained conversation content line for benchmark", p, r)
		}
		for v := range versions {
			tailRows[p][v] = fmt.Sprintf("Pane %d streaming tail update #%d: active token output", p, v)
		}
	}
	bg := RGB(248, 249, 250)
	cardBG := RGB(255, 255, 255)
	borderC := RGB(220, 224, 230)

	runBench := func(b *testing.B, retained bool, updateTail bool) {
		var revs [nPanes]uint64
		for i := range revs {
			revs[i] = 1
		}
		buildPaneBody := func(c *Context, idx int, rev uint64) {
			Column(c).Fill().Background(bg).Padding(8).Gap(4).Children(func() {
				for r := range rowsPerPan {
					txt := staticRows[idx][r]
					if r == rowsPerPan-1 {
						txt = tailRows[idx][rev%versions]
					}
					Row(c).FillWidth().Padding(4, 8).Radius(6).Background(cardBG).Border(1, borderC).Children(func() {
						Text(c, txt).FontSize(12)
					})
				}
			})
		}
		tt := coreNewTester(func(c *context) {
			ctx := makeContext(c)
			coreRow(c).Width(1600).Height(800).Wrap().Children(func() {
				for p := range nPanes {
					idx := p
					rev := revs[idx]
					if retained {
						RetainLayer(ctx, idx, LayerSpec{
							Rev:      rev,
							W:        400,
							H:        400,
							OpaqueBG: bg,
						}, func(c *Context) {
							buildPaneBody(c, idx, rev)
						})
					} else {
						Box(ctx).Width(400).Height(400).Children(func() {
							buildPaneBody(ctx, idx, rev)
						})
					}
				}
			})
		}, 1600, 800)
		tt.SetNoPresent()
		// Warm up caches and text shaping cache for all tail versions.
		if updateTail {
			for v := range uint64(versions) {
				revs[0] = v + 1
				tt.Frame()
			}
			for i := range revs {
				revs[i] = 1
			}
		}
		tt.Frame()
		tt.Frame()
		b.ReportAllocs()
		b.ResetTimer()
		for i := range b.N {
			if updateTail {
				revs[i%nPanes]++
			}
			tt.Frame()
		}
	}

	b.Run("Plain_1of8_TailUpdate", func(b *testing.B) { runBench(b, false, true) })
	b.Run("Retained_1of8_TailUpdate", func(b *testing.B) { runBench(b, true, true) })
	b.Run("Plain_Steady", func(b *testing.B) { runBench(b, false, false) })
	b.Run("Retained_Steady", func(b *testing.B) { runBench(b, true, false) })
}
