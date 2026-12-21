package ui

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/text"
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

// P0-1: Shifting a HIT RetainedLayer (e.g. expanding a sidebar) must move both
// its composited OpImage texture (lastArea) and its two-level hit targets.
func TestRetainedLayerShiftMovesTextureAndHits(t *testing.T) {
	showSidebar := false
	builds := 0
	clicked := 0
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		coreRow(c).Size(400, 120).Background(RGB(255, 255, 255)).Children(func() {
			if showSidebar {
				coreBox(c).Width(100).Height(120).Background(RGB(20, 200, 40))
			}
			RetainLayer(ctx, "pane", LayerSpec{Rev: 1, W: 200, H: 120, OpaqueBG: RGB(30, 60, 220)}, func(c *Context) {
				builds++
				Column(c).Fill().Background(RGB(30, 60, 220)).Padding(10).Children(func() {
					if Button(c, "MoveBtn").Clicked() {
						clicked++
					}
				})
			})
		})
	}, 400, 120)
	tt.Frame()
	baseBuilds := builds
	// Expand sidebar: pane shifts from x=0 to x=100 without changing Rev.
	showSidebar = true
	tt.Frame()
	if builds != baseBuilds {
		t.Fatalf("expected shifted pane to HIT without rebuild: builds %d -> %d", baseBuilds, builds)
	}
	// Sidebar at x=50, y=60 must stay GREEN (not covered by stale pane texture).
	r, g, b, _ := tt.Image().At(50, 60).RGBA()
	if g>>8 < 180 || r>>8 > 50 || b>>8 > 80 {
		t.Fatalf("sidebar pixel covered by stale layer texture: rgba=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
	// Pane at x=105, y=60 must be BLUE.
	r, g, b, _ = tt.Image().At(105, 60).RGBA()
	if b>>8 < 200 || g>>8 > 90 {
		t.Fatalf("shifted pane pixel missing at new X=105: rgba=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
	// Clicking MoveBtn at its shifted location must work.
	if err := tt.Click("MoveBtn"); err != nil {
		t.Fatalf("Click after shift failed: %v", err)
	}
	if clicked != 1 {
		t.Fatalf("clicked=%d want 1", clicked)
	}
}

// P0-2: OpaqueBG RetainedLayer must clip strictly to its snapped box with zero
// +4 DIP / +1px bleed onto neighboring panes or 1px dividers.
func TestRetainedLayerOpaqueNoBleed(t *testing.T) {
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		coreRow(c).Size(220, 100).Children(func() {
			RetainLayer(ctx, "red", LayerSpec{Rev: 1, W: 100, H: 100, OpaqueBG: RGB(220, 20, 20)}, func(c *Context) {
				Box(c).Fill().Background(RGB(220, 20, 20))
			})
			coreBox(c).Width(1).Height(100).Background(RGB(20, 220, 20))
			coreBox(c).Width(100).Height(100).Background(RGB(20, 40, 220))
		})
	}, 220, 100)
	tt.Frame()
	// Exact 1px green divider at x=100 must remain GREEN.
	r, g, b, _ := tt.Image().At(100, 50).RGBA()
	if g>>8 < 180 || r>>8 > 60 {
		t.Fatalf("1px divider at x=100 overwritten by OpaqueBG bleed: rgb=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
	// Blue neighbor starting at x=101 must remain BLUE (not overwritten by +4 DIP bleed).
	for _, x := range []int{101, 102, 104} {
		r, g, b, _ = tt.Image().At(x, 50).RGBA()
		if b>>8 < 180 || r>>8 > 60 {
			t.Fatalf("blue neighbor at x=%d overwritten by OpaqueBG bleed: rgb=(%d,%d,%d)", x, r>>8, g>>8, b>>8)
		}
	}
}

// P0-3: A MISS frame that is clipped offscreen must NOT leave valid=true for
// the new Rev; scrolling back into view must repaint the new content.
func TestRetainedLayerOffscreenMissRepaints(t *testing.T) {
	rev := uint64(1)
	color := RGB(220, 20, 20)
	show := true
	// Change rev while hidden/offscreen via opacity=0 (paintEffect skips draw).
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		op := float32(1)
		if !show {
			op = 0
		}
		coreColumn(c).Size(200, 200).Opacity(op).Children(func() {
			RetainLayer(ctx, "card", LayerSpec{Rev: rev, W: 100, H: 100, OpaqueBG: color}, func(c *Context) {
				Box(c).Fill().Background(color)
			})
		})
	}, 200, 200)
	tt.Frame()
	// Change color and rev while opacity==0 (MISS skipped paint).
	show = false
	rev = 2
	color = RGB(20, 40, 220)
	tt.Frame()
	// Make visible again with same rev=2: must paint BLUE, not stale RED.
	show = true
	tt.Frame()
	r, _, b, _ := tt.Image().At(50, 50).RGBA()
	if b>>8 < 180 || r>>8 > 60 {
		t.Fatalf("stale texture shown after offscreen MISS: r=%d b=%d (want blue)", r>>8, b>>8)
	}
}

// P0-4: Hole:false with an embedded WebView + covering badge must gracefully
// auto-degrade to pass-through with zero checkBuilt or wp.covers panic.
func TestRetainedLayerAutoWebViewFallback(t *testing.T) {
	dummyWeb := &testWebView{name: "auto"}
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		RetainLayer(ctx, "auto-web", LayerSpec{
			Rev:      1,
			W:        300,
			H:        200,
			OpaqueBG: RGB(255, 255, 255),
		}, func(c *Context) {
			WebView(c, dummyWeb).Fill().Children(func() {
				Text(c, "Badge").Absolute().Top(10).Right(10)
			})
		})
	}, 300, 200)
	tt.Frame()
	tt.Frame()
	holeOps := 0
	for i := range tt.rt.scene.Ops {
		if tt.rt.scene.Ops[i].Kind == scene.OpHole {
			holeOps++
		}
	}
	if holeOps != 1 {
		t.Fatalf("expected 1 OpHole after auto-fallback, got %d", holeOps)
	}
}

// P0-5: Hovering a hoverLook button inside a HIT RetainedLayer must trigger a
// rebuild and actually update the button's rendered hover background.
func TestRetainedLayerHoverLookInsideHit(t *testing.T) {
	tt := newRepaintTester(func(c *context) {
		ctx := makeContext(c)
		RetainLayer(ctx, "hover-pane", LayerSpec{Rev: 1, W: 200, H: 100, OpaqueBG: RGB(255, 255, 255)}, func(c *Context) {
			Column(c).Fill().Background(RGB(255, 255, 255)).Padding(10).Children(func() {
				b := Button(c, "HoverMe")
				if n := b.lookup(); n != nil {
					n.styleFn = func(e *node) {
						if e.Hovered() {
							e.Background(RGB(220, 30, 30))
						}
					}
				}
			})
		})
	})
	tt.Frame()
	tt.Frame()
	box, ok := tt.Find("HoverMe")
	if !ok {
		t.Fatal("HoverMe button not found")
	}
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(box.X + 4), Y: float64(box.Y + 4)})
	tt.frame(16 * time.Millisecond)
	r, g, b, _ := tt.Image().At(int(box.X+2), int(box.Y+2)).RGBA()
	if r>>8 < 180 || g>>8 > 90 || b>>8 > 90 {
		t.Fatalf("hoverLook button did not highlight red inside HIT layer: rgb=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}
}

// P0-6: Nested RetainedLayers shifted by a sibling must not double-offset inner
// coordinates during hit testing.
func TestRetainedLayerNestedShiftNoDoubleOffset(t *testing.T) {
	expand := false
	clicked := 0
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		coreRow(c).Size(400, 120).Children(func() {
			if expand {
				coreBox(c).Width(60).Height(120).Background(RGB(20, 200, 40))
			}
			RetainLayer(ctx, "outer", LayerSpec{Rev: 1, W: 200, H: 120, OpaqueBG: RGB(240, 240, 240)}, func(c *Context) {
				RetainLayer(c, "inner", LayerSpec{Rev: 1, W: 160, H: 80, OpaqueBG: RGB(255, 255, 255)}, func(c *Context) {
					if Button(c, "NestedBtn").Clicked() {
						clicked++
					}
				})
			})
		})
	}, 400, 120)
	tt.Frame()
	tt.Frame()
	expand = true
	tt.Frame()
	if err := tt.Click("NestedBtn"); err != nil {
		t.Fatalf("nested button click after shift failed: %v", err)
	}
	if clicked != 1 {
		t.Fatalf("clicked=%d want 1", clicked)
	}
}

// P1-8: Shortcuts registered inside a HIT RetainedLayer must stay alive across
// steady frames.
func TestRetainedLayerShortcutPreservedOnHit(t *testing.T) {
	fired := 0
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		RetainLayer(ctx, "sc-pane", LayerSpec{Rev: 1, W: 200, H: 100, OpaqueBG: RGB(255, 255, 255)}, func(c *Context) {
			c.OnWindowShortcut(Ctrl, KeyK, func() { fired++ })
			Text(c, "Shortcut host")
		})
	}, 200, 100)
	tt.Frame()
	tt.Frame()
	tt.Frame()
	tt.Key(Ctrl, KeyK)
	if fired != 1 {
		t.Fatalf("shortcut inside retained layer fired %d times, want 1", fired)
	}
}

// P1-9: Unclipped flex children without explicit min sizes must not act as
// strict relayout boundaries, and removing RelayoutBoundary takes effect next frame.
func TestRelayoutBoundaryStrictConditions(t *testing.T) {
	useBoundary := true
	clipIt := false
	var pane *node
	tt := coreNewTester(func(c *context) {
		coreRow(c).Size(400, 200).Children(func() {
			pane = coreBox(c).Width(200).Height(200)
			if useBoundary {
				pane.RelayoutBoundary()
			}
			if clipIt {
				pane.Clip()
			}
		})
	}, 400, 200)
	tt.Frame()
	if pane.isStrictRelayoutBoundary() {
		t.Fatal("unclipped flex child without minW/minH must not be strict relayout boundary")
	}
	clipIt = true
	tt.Frame()
	if !pane.isStrictRelayoutBoundary() {
		t.Fatal("clipped fixed-size child with RelayoutBoundary should be strict")
	}
	useBoundary = false
	tt.Frame()
	if pane.isStrictRelayoutBoundary() {
		t.Fatal("removing RelayoutBoundary must take effect on the next frame")
	}
}

// P1-10: paceSkips must not delay hover-look repaints during low-fps AnimationFrameRate.
func TestPaceSkipsAllowsLookDue(t *testing.T) {
	tt := newRepaintTester(func(c *context) {
		coreBox(c).Size(100, 40).Draw(func(p *Painter, r Rect) {
			p.AnimationFrameRate(10)
		})
	})
	tt.h.hz = 120
	tt.rt.paceEvery = 12
	tt.rt.redraw = true
	tt.rt.pacedAt = tt.clock
	tt.rt.lookDue = false
	if !tt.rt.paceSkips() {
		t.Fatal("expected paceSkips=true when not lookDue")
	}
	tt.rt.lookDue = true
	if tt.rt.paceSkips() {
		t.Fatal("expected paceSkips=false when lookDue=true")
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

// TestRetainLayerInvalidatedOnEvictFrame verifies that an in-place glyph atlas
// eviction advancing text.System.EvictFrame() without bumping AtlasGen safely
// invalidates RetainLayer caches so they never sample overwritten UV slots, and
// that the mid-frame hitKeeper.draw guard schedules a rebuild without blanking
// the cached texture.
func TestRetainLayerInvalidatedOnEvictFrame(t *testing.T) {
	builds := 0
	var layerNode *node
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		el := RetainLayer(ctx, "evict-pane", LayerSpec{
			Rev:      1,
			W:        160,
			H:        60,
			OpaqueBG: RGB(30, 34, 40),
		}, func(c *Context) {
			builds++
			Text(c, "retained text").FontSize(13).TextColor(RGB(230, 230, 230))
		})
		layerNode = el.lookup()
	}, 200, 80)

	// Frame 1: MISS build and record paintedTextFrame.
	tt.Frame()
	if builds != 1 {
		t.Fatalf("frame 1 builds = %d, want 1", builds)
	}
	entry := tt.rt.retainedLayers[layerNode.id]
	if entry == nil || !entry.valid || entry.canvas == nil {
		t.Fatal("expected valid retained entry with canvas after frame 1")
	}
	initialFrame := entry.paintedTextFrame
	initialVer := entry.canvas.img.Version()
	genBefore := tt.rt.text.AtlasGen()

	// Frame 2: HIT with unchanged Rev.
	tt.Frame()
	if builds != 1 {
		t.Fatalf("frame 2 builds = %d, want 1 (HIT)", builds)
	}
	if entry.canvas.img.Version() != initialVer {
		t.Fatal("frame 2 unexpectedly repainted cached canvas")
	}

	// Ensure a glyph is rasterized at <= initialFrame, then age it past
	// minGlyphEvictAge (64) and churn > maxFonts (512) distinct font sizes so
	// internal/text performs a real in-place eviction advancing EvictFrame()
	// without bumping AtlasGen().
	oldLayout := tt.rt.text.Layout(text.Params{Text: "X", Style: text.Style{Size: 13.125}})
	for _, g := range oldLayout.Lines[0].Glyphs {
		tt.rt.text.Glyph(g.Font, g.ID, 1, 0, 0, false)
	}
	oldEvictTarget := tt.rt.text.Frame()
	for range 66 {
		tt.rt.text.EndFrame()
	}
	for i := range 520 {
		sz := float32(15) + float32(i)*0.25
		l := tt.rt.text.Layout(text.Params{Text: "A", Style: text.Style{Size: sz}})
		if len(l.Lines) > 0 && len(l.Lines[0].Glyphs) > 0 {
			g := l.Lines[0].Glyphs[0]
			tt.rt.text.Glyph(g.Font, g.ID, 1, 0, 0, false)
		}
		if tt.rt.text.EvictFrame() > initialFrame {
			break
		}
	}
	if tt.rt.text.EvictFrame() <= initialFrame {
		t.Fatalf("failed to trigger in-place EvictFrame > %d (got %d, oldTarget=%d)",
			initialFrame, tt.rt.text.EvictFrame(), oldEvictTarget)
	}
	if tt.rt.text.AtlasGen() != genBefore {
		t.Fatalf("in-place eviction unexpectedly bumped AtlasGen %d -> %d", genBefore, tt.rt.text.AtlasGen())
	}

	// Frame 3: same Rev=1 MUST MISS because EvictFrame() > entry.paintedTextFrame.
	tt.Frame()
	if builds != 2 {
		t.Fatalf("frame 3 builds = %d, want 2 (MISS after EvictFrame)", builds)
	}
	if entry.canvas.img.Version() == initialVer {
		t.Fatal("frame 3 did not repaint retained canvas after EvictFrame")
	}
	if entry.paintedTextFrame < tt.rt.text.EvictFrame() {
		t.Fatalf("rebuilt entry.paintedTextFrame = %d < EvictFrame %d",
			entry.paintedTextFrame, tt.rt.text.EvictFrame())
	}
	rebuiltVer := entry.canvas.img.Version()

	// Frame 4: steady-state HIT again.
	tt.Frame()
	if builds != 2 {
		t.Fatalf("frame 4 builds = %d, want 2 (HIT after rebuild)", builds)
	}
	if entry.canvas.img.Version() != rebuiltVer {
		t.Fatal("frame 4 unexpectedly repainted cached canvas")
	}

	// Verify mid-frame hitKeeper.draw guard when EvictFrame advances after
	// build-time canHitRetainedLayer already returned HIT: must invalidate and
	// schedule a rebuild next frame without overwriting canvas pixels with empty.
	entry.paintedTextFrame = tt.rt.text.EvictFrame() - 1
	entry.valid = true
	entry.dirty = false
	tt.rt.animating = false
	cv := entry.canvas
	cc := cv.cache
	savedVer := cv.img.Version()
	hit := entry.hitKeeper.draw(cv, &tt.rt.painter, cc.scale, cc.w, cc.h, cc.ox, cc.oy, cc.view, func(cp *Painter) {
		t.Fatal("hitKeeper.draw must not invoke paint fn on empty HIT node")
	})
	if !hit {
		t.Fatal("expected hitKeeper.draw to return true (preserving texture until next-frame rebuild)")
	}
	if entry.valid || !entry.dirty || !tt.rt.animating {
		t.Fatalf("expected invalidation+dirty+animating after mid-frame eviction, got valid=%v dirty=%v animating=%v",
			entry.valid, entry.dirty, tt.rt.animating)
	}
	if cv.img.Version() != savedVer {
		t.Fatal("mid-frame eviction guard must not overwrite existing canvas texture")
	}

	// Second paint pass in the same frame (e.g. after rt.text.Full() triggers
	// rt.makeRoom()): entry.valid is now false, yet hitKeeper.draw MUST still
	// return early without falling through to kl.draw on the empty HIT node.
	hit2 := entry.hitKeeper.draw(cv, &tt.rt.painter, cc.scale, cc.w, cc.h, cc.ox, cc.oy, cc.view, func(cp *Painter) {
		t.Fatal("second hitKeeper.draw in same frame must not invoke paint fn on empty HIT node")
	})
	if !hit2 || entry.valid || !entry.dirty || !tt.rt.animating {
		t.Fatalf("second same-frame hitKeeper.draw: hit=%v valid=%v dirty=%v animating=%v",
			hit2, entry.valid, entry.dirty, tt.rt.animating)
	}
	if cv.img.Version() != savedVer {
		t.Fatal("second same-frame hitKeeper.draw must not overwrite existing canvas texture")
	}

	// Intra-frame AtlasGen mismatch (e.g. makeRoom repacked atlas without
	// bumping EvictFrame): hitKeeper.draw must invalidate and schedule rebuild
	// next frame without falling through to kl.draw.
	entry.paintedTextFrame = tt.rt.text.EvictFrame()
	entry.atlasGen = tt.rt.text.AtlasGen() - 1
	entry.valid = true
	entry.dirty = false
	tt.rt.animating = false
	hit3 := entry.hitKeeper.draw(cv, &tt.rt.painter, cc.scale, cc.w, cc.h, cc.ox, cc.oy, cc.view, func(cp *Painter) {
		t.Fatal("hitKeeper.draw must not invoke paint fn on intra-frame AtlasGen mismatch")
	})
	if !hit3 || entry.valid || !entry.dirty || !tt.rt.animating {
		t.Fatalf("intra-frame AtlasGen mismatch: hit=%v valid=%v dirty=%v animating=%v",
			hit3, entry.valid, entry.dirty, tt.rt.animating)
	}
	if cv.img.Version() != savedVer {
		t.Fatal("intra-frame AtlasGen guard must not overwrite existing canvas texture")
	}
}

// TestRetainLayerAndCacheVersionEmitRegions verifies balanced OpBeginRegion /
// OpEndRegion markers for RetainLayer and CacheVersion nodes, and confirms
// scene.Differ isolates non-adjacent pane updates.
func TestRetainLayerAndCacheVersionEmitRegions(t *testing.T) {
	revs := [3]uint64{1, 1, 1}
	cvVer := uint64(1)
	colors := [3]Color{RGB(40, 60, 80), RGB(40, 80, 60), RGB(80, 40, 60)}
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		coreRow(c).Size(360, 100).Children(func() {
			for i := range 3 {
				idx := i
				RetainLayer(ctx, idx, LayerSpec{
					Rev:      revs[idx],
					W:        80,
					H:        80,
					OpaqueBG: colors[idx],
				}, func(c *Context) {
					Box(c).Fill().Background(colors[idx])
				})
			}
			coreBox(c).Width(80).Height(80).CacheVersion(cvVer).Background(RGB(120, 120, 40))
		})
	}, 360, 100)

	checkBalanced := func(ops []scene.Op) int {
		depth, begins := 0, 0
		for _, op := range ops {
			switch op.Kind {
			case scene.OpBeginRegion:
				depth++
				begins++
			case scene.OpEndRegion:
				depth--
				if depth < 0 {
					t.Fatalf("unbalanced OpEndRegion in ops")
				}
			}
		}
		if depth != 0 {
			t.Fatalf("unclosed OpBeginRegion: depth=%d", depth)
		}
		return begins
	}

	tt.Frame()
	if n := checkBalanced(tt.rt.scene.Ops); n != 4 {
		t.Fatalf("expected 4 region pairs (3 RetainLayer + 1 CacheVersion), got %d", n)
	}
	var d scene.Differ
	d.Diff(&tt.rt.scene)
	d.Remember(&tt.rt.scene)

	// Update pane 0 and pane 2 only; pane 1 must not be damaged.
	revs[0], colors[0] = 2, RGB(220, 40, 40)
	revs[2], colors[2] = 2, RGB(40, 40, 220)
	tt.Frame()
	if n := checkBalanced(tt.rt.scene.Ops); n != 4 {
		t.Fatalf("expected 4 region pairs after update, got %d", n)
	}
	dmg, ok := d.Diff(&tt.rt.scene)
	if !ok {
		t.Fatal("expected partial region damage, got full redraw")
	}
	// Pane 1 occupies roughly x=[80, 160], y=[0, 80].
	pane1 := image.Rect(85, 5, 155, 75)
	for _, r := range dmg {
		if r.Overlaps(pane1) {
			t.Fatalf("unchanged pane 1 (%v) was damaged by %v", pane1, r)
		}
	}
}

// TestRetainLayerAccessAllAndSubsequentHit verifies that Tester accessibility
// queries and automated.AutomationTree see full nodes (and keys) inside a HIT
// RetainLayer without permanently setting rt.access or disabling subsequent
// RetainLayer hits.
func TestRetainLayerAccessAllAndSubsequentHit(t *testing.T) {
	builds := 0
	var layerNode *node
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		el := RetainLayer(ctx, "a11y-pane", LayerSpec{
			Rev:      1,
			W:        240,
			H:        120,
			OpaqueBG: RGB(255, 255, 255),
		}, func(c *Context) {
			builds++
			Column(c).Fill().Padding(10).Children(func() {
				Button(c, "Save Changes").Key("save-btn")
				Text(c, "Status Ready")
			})
		})
		layerNode = el.lookup()
	}, 240, 120)

	// Frame 1 (run by coreNewTester): MISS builds the retained layer.
	if builds != 1 {
		t.Fatalf("frame 1 builds=%d, want 1", builds)
	}
	entry := tt.rt.retainedLayers[layerNode.id]
	if entry == nil || !entry.valid || entry.hit {
		t.Fatalf("frame 1 expected valid MISS entry, got %+v", entry)
	}

	// Frame 2: HIT skips buildFn (e.first == nil).
	tt.Frame()
	if builds != 1 {
		t.Fatalf("frame 2 builds=%d, want 1 (HIT)", builds)
	}
	if !entry.hit || layerNode.first != nil {
		t.Fatalf("frame 2 expected HIT with skipped subtree, got hit=%v first=%v", entry.hit, layerNode.first)
	}

	// Query accessibility while HIT: must see all nodes inside the retained layer
	// without setting rt.access or calling host.updateAccessibility.
	all := tt.AccessAll()
	var sawBtn, sawText bool
	for _, a := range all {
		if a.Role == RoleButton && a.Name == "Save Changes" {
			sawBtn = true
		}
		if a.Name == "Status Ready" {
			sawText = true
		}
	}
	if !sawBtn || !sawText {
		t.Fatalf("AccessAll on HIT layer missing nodes: sawBtn=%v sawText=%v all=%+v", sawBtn, sawText, all)
	}
	if tt.rt.access {
		t.Fatal("AccessAll must not permanently enable rt.access")
	}
	if tt.h.access != nil {
		t.Fatal("AccessAll must not trigger host.updateAccessibility when rt.access was false")
	}

	// Repeated access queries on the same live tree must not rebuild again.
	buildsAfterAccess := builds
	if _, ok := tt.AccessByRole(RoleButton, "Save Changes"); !ok {
		t.Fatal("AccessByRole(RoleButton, Save Changes) returned false")
	}
	if _, ok := tt.Access("Status Ready"); !ok {
		t.Fatal("Access(Status Ready) returned false")
	}
	if builds != buildsAfterAccess {
		t.Fatalf("repeated access queries rebuilt unexpectedly: %d -> %d", buildsAfterAccess, builds)
	}

	// Frame 3: RetainLayer must HIT again.
	tt.Frame()
	if builds != buildsAfterAccess {
		t.Fatalf("frame 3 did not HIT after AccessAll: builds %d -> %d", buildsAfterAccess, builds)
	}
	if !entry.hit {
		t.Fatal("frame 3 expected entry.hit=true")
	}

	// Verify automated.AutomationTree also sees full nodes and keys on a HIT layer.
	tree, keys := automated{&windowHost{rt: tt.rt}}.AutomationTree()
	var sawAutoBtn, sawAutoText, sawKey bool
	for _, n := range tree.Nodes {
		if n.Role == platform.RoleButton && n.Label == "Save Changes" {
			sawAutoBtn = true
			if keys[n.ID] == "save-btn" {
				sawKey = true
			}
		}
		if n.Label == "Status Ready" {
			sawAutoText = true
		}
	}
	if !sawAutoBtn || !sawAutoText || !sawKey {
		t.Fatalf("AutomationTree on HIT layer incomplete: btn=%v text=%v key=%v", sawAutoBtn, sawAutoText, sawKey)
	}
	if tt.rt.access {
		t.Fatal("AutomationTree must not permanently enable rt.access")
	}

	// Frame 4: RetainLayer must still HIT after AutomationTree.
	buildsAfterAuto := builds
	tt.Frame()
	if builds != buildsAfterAuto {
		t.Fatalf("frame 4 did not HIT after AutomationTree: builds %d -> %d", buildsAfterAuto, builds)
	}
	if !entry.hit {
		t.Fatal("frame 4 expected entry.hit=true")
	}
}

// TestRetainLayerHitDoesNotResizeOrBlankOnMismatch verifies that a HIT
// RetainLayer never resizes or blanks its already-painted canvas when p.layer()
// sees a dimension mismatch or when makeRoom() invalidates AtlasGen/EvictFrame
// mid-frame.
func TestRetainLayerHitDoesNotResizeOrBlankOnMismatch(t *testing.T) {
	builds := 0
	var layerNode *node
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		el := RetainLayer(ctx, "no-blank-pane", LayerSpec{
			Rev:      1,
			W:        120,
			H:        80,
			OpaqueBG: RGB(240, 240, 240),
		}, func(c *Context) {
			builds++
			Box(c).Fill().Background(RGB(40, 80, 120))
		})
		layerNode = el.node()
	}, 200, 120)

	tt.Frame()
	if builds != 1 || layerNode == nil {
		t.Fatalf("frame 1 builds=%d layerNode=%v", builds, layerNode)
	}
	entry := tt.rt.retainedLayers[layerNode.id]
	if entry == nil || entry.canvas == nil {
		t.Fatal("missing retained entry/canvas")
	}
	savedCanvas := entry.canvas
	savedVer := savedCanvas.img.Version()
	savedW, savedH := savedCanvas.img.W, savedCanvas.img.H

	// Frame 2: HIT.
	tt.Frame()
	if builds != 1 || !entry.hit {
		t.Fatalf("frame 2 expected HIT, builds=%d hit=%v", builds, entry.hit)
	}

	// Simulate p.layer() seeing a mismatched size on a HIT RetainLayer (e.g.
	// 1px snap drift from fractional parent offset). It must NOT resize/blank
	// the canvas, must return the painted cc.w/cc.h, and must mark dirty.
	entry.dirty = false
	tt.rt.animating = false
	gotCV, _, _, gotW, gotH := tt.rt.painter.layer(layerNode, Rect{W: 300, H: 250}, savedCanvas.cache.scale)
	if gotCV != savedCanvas {
		t.Fatal("p.layer replaced canvas on HIT RetainLayer")
	}
	if savedCanvas.img.W != savedW || savedCanvas.img.H != savedH || savedCanvas.img.Version() != savedVer {
		t.Fatalf("p.layer resized/bumped HIT canvas: (%dx%d v%d) -> (%dx%d v%d)",
			savedW, savedH, savedVer, savedCanvas.img.W, savedCanvas.img.H, savedCanvas.img.Version())
	}
	if gotW != savedCanvas.cache.w || gotH != savedCanvas.cache.h {
		t.Fatalf("p.layer returned (%d,%d), want painted (%d,%d)", gotW, gotH, savedCanvas.cache.w, savedCanvas.cache.h)
	}
	if entry.valid || !entry.dirty || !tt.rt.animating {
		t.Fatalf("expected invalidation after HIT size mismatch: valid=%v dirty=%v animating=%v",
			entry.valid, entry.dirty, tt.rt.animating)
	}

	// Simulate mid-frame invalidateRetainedForAtlas() during makeRoom() retry.
	entry.valid = true
	entry.dirty = false
	tt.rt.animating = false
	entry.atlasGen = tt.rt.text.AtlasGen() - 1
	tt.rt.invalidateRetainedForAtlas()
	if entry.valid || !entry.dirty || !tt.rt.animating {
		t.Fatalf("expected invalidation after invalidateRetainedForAtlas: valid=%v dirty=%v animating=%v",
			entry.valid, entry.dirty, tt.rt.animating)
	}
	// Retry paint pass in the same frame must keep the painted canvas intact
	// and still emit an OpImage quad (never blank/skipped).
	tt.rt.paint(tt.rt.c.root, 200, 120, 1)
	if savedCanvas.img.Version() != savedVer {
		t.Fatal("retry paint pass must not overwrite painted HIT canvas")
	}
	sawImage := false
	for _, op := range tt.rt.scene.Ops {
		if op.Kind == scene.OpImage && op.Image == savedCanvas.img {
			sawImage = true
			break
		}
	}
	if !sawImage {
		t.Fatal("retry paint pass dropped OpImage for HIT RetainLayer")
	}

	// Frame 3: must rebuild cleanly after invalidation.
	tt.Frame()
	if builds != 2 {
		t.Fatalf("frame 3 expected MISS rebuild, builds=%d", builds)
	}
}

// TestRetainLayerBypassClearsStateLayer verifies that switching a pane from
// RetainLayer to a plain Box or Hole:true clears stale rt.stateLayer entries
// for its descendants while a sibling pane stays retained.
func TestRetainLayerBypassClearsStateLayer(t *testing.T) {
	mode := "retain"
	var childID uint64
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		coreRow(c).Size(300, 100).Children(func() {
			RetainLayer(ctx, "sibling", LayerSpec{Rev: 1, W: 100, H: 100, OpaqueBG: RGB(255, 255, 255)}, func(c *Context) {
				Box(c).Fill()
			})
			buildBody := func(c *Context) {
				child := Box(c.Key("active-child")).Fill()
				childID = child.ID()
			}
			switch mode {
			case "retain":
				RetainLayer(ctx, "active", LayerSpec{Rev: 1, W: 100, H: 100, OpaqueBG: RGB(255, 255, 255)}, buildBody)
			case "hole":
				RetainLayer(ctx, "active", LayerSpec{Rev: 1, W: 100, H: 100, Hole: true}, buildBody)
			case "plain":
				Box(ctx.Key("active")).Size(100, 100).Children(func() { buildBody(ctx) })
			}
		})
	}, 300, 100)

	tt.Frame()
	if childID == 0 || tt.rt.stateLayer[childID] == 0 {
		t.Fatalf("expected child %d mapped in stateLayer, got %d", childID, tt.rt.stateLayer[childID])
	}

	mode = "plain"
	tt.Frame()
	if got := tt.rt.stateLayer[childID]; got != 0 {
		t.Fatalf("plain Box bypass left stale stateLayer[%d] = %d", childID, got)
	}

	mode = "retain"
	tt.Frame()
	if tt.rt.stateLayer[childID] == 0 {
		t.Fatalf("expected child %d re-mapped in stateLayer on retain", childID)
	}

	mode = "hole"
	tt.Frame()
	if got := tt.rt.stateLayer[childID]; got != 0 {
		t.Fatalf("Hole:true bypass left stale stateLayer[%d] = %d", childID, got)
	}
}

// TestRetainLayerHitsWithRetainedListRows verifies that ListState{Retain: >0}
// inside a RetainLayer does not poison canHitRetainedLayer via rt.kept, and
// that retained row states stay alive across subsequent HIT frames.
func TestRetainLayerHitsWithRetainedListRows(t *testing.T) {
	ls := ListState{Retain: 20}
	rev := uint64(1)
	builds := 0
	var layerNode *node
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		el := RetainLayer(ctx, "retained-list-pane", LayerSpec{
			Rev:      rev,
			W:        200,
			H:        100,
			OpaqueBG: RGB(255, 255, 255),
		}, func(c *Context) {
			builds++
			List(c, &ls, 40).Grow(1).Rows(func(row ListRow) {
				Box(row.Context).Height(25).Children(func() {
					Textf(row.Context, "row %d", row.Index)
				})
			})
		})
		layerNode = el.node()
	}, 200, 100)

	// Frame 1: build top rows (0..~5).
	tt.Frame()
	if builds != 1 || layerNode == nil {
		t.Fatalf("frame 1 builds=%d layerNode=%v", builds, layerNode)
	}
	// Scroll far down so initial rows move into ls.retainLRU / rt.kept.
	ls.ScrollTo(20, Start)
	rev = 2
	tt.Frame()
	if len(tt.rt.kept) == 0 {
		t.Fatal("expected retained list rows in rt.kept after scrolling")
	}
	var keptID uint64
	for id := range tt.rt.kept {
		keptID = id
		break
	}
	entry := tt.rt.retainedLayers[layerNode.id]
	if entry == nil || len(entry.keptIDs) == 0 {
		t.Fatal("expected retainedEntry.keptIDs populated on MISS")
	}

	// Subsequent frames with unchanged rev MUST HIT and keep the retained row alive.
	buildsBefore := builds
	for i := range 3 {
		tt.Frame()
		if builds != buildsBefore {
			t.Fatalf("frame %d missed RetainLayer with retained list rows (builds %d -> %d)", i+3, buildsBefore, builds)
		}
		if !entry.hit {
			t.Fatalf("frame %d expected entry.hit=true", i+3)
		}
		if !tt.rt.kept[keptID] || tt.rt.states[keptID] == nil {
			t.Fatalf("frame %d pruned retained row %d (inKept=%v inStates=%v)",
				i+3, keptID, tt.rt.kept[keptID], tt.rt.states[keptID] != nil)
		}
	}
}

// TestLookDirtyRetainedLayerDuringInFrameAsksBuild verifies that hover look
// dirtying a HIT RetainLayer while rt.inFrame is true (e.g. rehover(true))
// calls askBuild() so setHover does not fall back to lookDue/repaintFrame.
func TestLookDirtyRetainedLayerDuringInFrameAsksBuild(t *testing.T) {
	var layerNode *node
	tt := coreNewTester(func(c *context) {
		ctx := makeContext(c)
		el := RetainLayer(ctx, "hover-pane", LayerSpec{
			Rev:      1,
			W:        120,
			H:        80,
			OpaqueBG: RGB(255, 255, 255),
		}, func(c *Context) {
			Box(c).Fill().Background(RGB(255, 255, 255))
		})
		layerNode = el.node()
	}, 160, 120)

	tt.Frame()
	tt.Frame()
	entry := tt.rt.retainedLayers[layerNode.id]
	if entry == nil || !entry.hit {
		t.Fatal("expected HIT RetainLayer on frame 2")
	}

	tt.rt.inFrame = true
	tt.rt.buildAsked = false
	tt.rt.lookDue = true
	tt.rt.lookDirtyRetainedLayer(entry.id)
	inFrameAsked := tt.rt.buildAsked
	lookDue := tt.rt.lookDue
	tt.rt.inFrame = false
	if !inFrameAsked || lookDue || !entry.dirty {
		t.Fatalf("lookDirtyRetainedLayer during inFrame: buildAsked=%v lookDue=%v dirty=%v",
			inFrameAsked, lookDue, entry.dirty)
	}
}

// TestProgrammaticScrollDirtiesRetainLayer verifies that calling
// ListState.ScrollTo or ScrollState.ScrollTo on a widget inside a HIT
// RetainLayer dirties the layer so the next frame rebuilds and applies the
// scroll instead of hitting stale cached UI.
func TestProgrammaticScrollDirtiesRetainLayer(t *testing.T) {
	t.Run("ListState.ScrollTo", func(t *testing.T) {
		var ls ListState
		ls.Retain = 10
		builds := 0
		var layerNode *node
		tt := coreNewTester(func(c *context) {
			ctx := makeContext(c)
			el := RetainLayer(ctx, "prog-list-pane", LayerSpec{
				Rev:      1,
				W:        200,
				H:        100,
				OpaqueBG: RGB(255, 255, 255),
			}, func(c *Context) {
				builds++
				List(c, &ls, 40).Grow(1).Rows(func(row ListRow) {
					Box(row.Context).Height(25).Children(func() {
						Textf(row.Context, "row %d", row.Index)
					})
				})
			})
			layerNode = el.node()
		}, 200, 100)

		tt.Frame()
		tt.Frame()
		entry := tt.rt.retainedLayers[layerNode.id]
		if entry == nil || !entry.hit {
			t.Fatal("expected HIT RetainLayer on frame 2")
		}
		buildsBefore := builds
		ls.ScrollTo(20, Start)
		tt.Frame()
		if builds != buildsBefore+1 {
			t.Fatalf("expected MISS rebuild after ListState.ScrollTo, builds %d -> %d", buildsBefore, builds)
		}
		first, _ := ls.PeekVisible()
		if first < 18 {
			t.Fatalf("expected list scrolled near row 20, got first=%d", first)
		}
	})

	t.Run("ScrollState.ScrollTo", func(t *testing.T) {
		var ss ScrollState
		builds := 0
		var layerNode *node
		tt, now := clockTester(func(c *context) {
			ctx := makeContext(c)
			el := RetainLayer(ctx, "prog-scroll-pane", LayerSpec{
				Rev:      1,
				W:        200,
				H:        100,
				OpaqueBG: RGB(255, 255, 255),
			}, func(c *Context) {
				builds++
				Scroll(c).Size(200, 100).TrackScroll(&ss).Children(func() {
					Box(c).Size(200, 1000).Shrink(0)
				})
			})
			layerNode = el.node()
		}, 200, 100)

		tt.Frame()
		tt.Frame()
		entry := tt.rt.retainedLayers[layerNode.id]
		if entry == nil || !entry.hit {
			t.Fatal("expected HIT RetainLayer on frame 2")
		}
		buildsBefore := builds
		ss.ScrollTo(0, 400, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
		tt.Frame()
		if builds == buildsBefore {
			t.Fatalf("expected MISS rebuild after ScrollState.ScrollTo, builds stayed %d", builds)
		}
		*now = now.Add(150 * time.Millisecond)
		tt.Frame()
		if ss.Y < 399 {
			t.Fatalf("expected ScrollState scrolled to 400, got Y=%v", ss.Y)
		}
	})
}
