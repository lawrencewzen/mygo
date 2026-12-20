package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/internal/platform"
)

func TestPoseMovesInFramesThatOnlyPaint(t *testing.T) {
	lifted := false
	var card *node
	clicks := 0
	tt := newRepaintTester(func(c *context) {
		p := Pose{}
		if lifted {
			p = Pose{X: 100, Fade: 0.5}
		}
		card = coreBox(c).Size(40, 40).Background(RGB(255, 0, 0)).AnimatePose(p, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
		if card.Clicked() {
			clicks++
		}
	})
	lifted = true
	tt.rt.requestFrame()
	if built, more := tt.frame(0); !built || !more {
		t.Fatalf("the change: built %v, more %v", built, more)
	}
	builds := tt.builds
	built, more := tt.frame(50 * time.Millisecond)
	if built || !more || tt.builds != builds {
		t.Fatalf("moving: built %v, more %v", built, more)
	}
	if w := card.st.world; !w.Set || w.X < 49 || w.X > 51 {
		t.Fatalf("halfway, the card shows at %+v", w)
	}
	// The pointer finds it where it shows.
	tt.ClickAt(70, 20)
	if clicks != 1 {
		t.Errorf("a click where it shows: %d clicks", clicks)
	}
	// A quarter faded, red over white.
	if p := tt.Image().RGBAAt(70, 20); p.R != 255 || p.G < 54 || p.G > 74 {
		t.Errorf("halfway faded, the card is %v", p)
	}
	tt.frame(100 * time.Millisecond)
	if _, more := tt.frame(10 * time.Millisecond); more {
		t.Error("in place, it asks for frames")
	}
	if w := card.st.world; w.X != 100 {
		t.Errorf("in place, the card shows at %+v", w)
	}
}

func TestPoseWithoutMotion(t *testing.T) {
	lifted := false
	var card *node
	tt, now := clockTester(func(c *context) {
		p := Pose{}
		if lifted {
			p = Pose{Y: -20, Scale: 2, Fade: 1}
		}
		card = coreBox(c).Size(40, 40).AnimatePose(p, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
	}, 200, 200)
	tt.SetPreferences(Preferences{ReduceMotion: true})
	lifted = true
	tt.Frame()
	*now = now.Add(50 * time.Millisecond)
	tt.Frame()
	if w := card.st.world; w.A != 2 || card.poseFade < 0.4 || card.poseFade > 0.6 || !card.Transitioning() {
		t.Errorf("without motion, the card shows as %+v, faded %v", w, card.poseFade)
	}
}

// Poses nest, in frames that only paint as in those that build: what is
// inside moving poses follows them, whether its own pose moves or rests.
func TestNestedPosesInFramesThatOnlyPaint(t *testing.T) {
	moved := false
	var leaf, still *node
	tt := newRepaintTester(func(c *context) {
		outer, inner := Pose{}, Pose{}
		if moved {
			outer, inner = Pose{X: 100}, Pose{Y: 60}
		}
		a := Animation{Duration: 100 * time.Millisecond, Ease: Linear}
		coreBox(c).Size(40, 40).AnimatePose(outer, a).Children(func() {
			// A pose at rest inside a moving one, and a moving one inside it.
			coreBox(c).Size(40, 40).AnimatePose(Pose{X: 10}, a).Children(func() {
				coreBox(c).Size(40, 40).AnimatePose(inner, a).Children(func() {
					leaf = coreBox(c).Size(10, 10)
				})
				still = coreBox(c).Size(10, 10)
			})
		})
	})
	moved = true
	tt.rt.requestFrame()
	tt.frame(0)
	builds := tt.builds
	tt.frame(50 * time.Millisecond)
	if tt.builds != builds {
		t.Fatal("moving poses built the view")
	}
	if w := leaf.st.world; w.X < 59 || w.X > 61 || w.Y < 29 || w.Y > 31 {
		t.Errorf("halfway, the innermost element shows at %+v, want 60, 30", w)
	}
	if w := still.st.world; w.X < 59 || w.X > 61 || w.Y != 0 {
		t.Errorf("halfway, the element under the resting pose shows at %+v, want 60, 0", w)
	}
}

// An element posed for the first time shows at its pose at once, and
// stays there until a build poses it elsewhere; posed elsewhere in the
// next build, which the first asks for, it moves there, as AnimatePose's
// documentation says an entrance goes.
func TestPoseEntersAfterASecondBuild(t *testing.T) {
	for _, second := range []bool{false, true} {
		var card *node
		tt := coreNewTester(func(c *context) {
			card = coreBox(c).Size(40, 40)
			entered := coreLocal(card, "entered", func() bool { return false })
			p := Pose{}
			if !*entered {
				p, *entered = Pose{Y: 8, Fade: 1}, true
				if second {
					c.Invalidate()
				}
			}
			card.AnimatePose(p, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
		}, 200, 200)
		tt.Advance(50 * time.Millisecond)
		y, fade := card.st.world.Y, card.poseFade
		if !second {
			if y != 8 || fade != 1 {
				t.Errorf("without a second build, the card shows at %v, faded %v: want 8, 1", y, fade)
			}
			continue
		}
		if y < 3.9 || y > 4.1 || fade < 0.49 || fade > 0.51 {
			t.Errorf("halfway in, the card shows at %v, faded %v: want 4, 0.5", y, fade)
		}
		tt.Advance(100 * time.Millisecond)
		if y, fade := card.st.world.Y, card.poseFade; y != 0 || fade != 0 {
			t.Errorf("in, the card shows at %v, faded %v", y, fade)
		}
	}
}

// A pose by percent of the element's size follows the size at once, in
// the frame it changes, and moves along its curve when the pose changes.
func TestPosePercent(t *testing.T) {
	w, pct := float32(40), float32(50)
	var card *node
	tt, now := clockTester(func(c *context) {
		card = coreBox(c).Size(w, 20).AnimatePose(Pose{X: 5, XPercent: pct, YPercent: -100}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
	}, 200, 200)
	if m := card.st.world; m.X != 25 || m.Y != -20 {
		t.Fatalf("posed by percent, the card shows at %v, %v", m.X, m.Y)
	}
	w = 80
	tt.Frame()
	if m := card.st.world; m.X != 45 || card.Transitioning() {
		t.Errorf("resized, the card shows at %v", m.X)
	}
	pct = 0
	tt.Frame()
	*now = now.Add(50 * time.Millisecond)
	tt.Frame()
	if m := card.st.world; m.X < 24.9 || m.X > 25.1 {
		t.Errorf("halfway, the card shows at %v", m.X)
	}
}

func TestPoseBlurMovesInFramesThatOnlyPaint(t *testing.T) {
	blurred := false
	var card *node
	tt := newRepaintTester(func(c *context) {
		p := Pose{}
		if blurred {
			p = Pose{Blur: 4}
		}
		card = coreBox(c).Size(60, 40).Background(RGB(255, 0, 0)).
			AnimatePose(p, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
	})
	if card.st.effectLayer != nil || card.effectiveBlur() != 0 {
		t.Fatalf("initially: layer=%v blur=%v", card.st.effectLayer, card.effectiveBlur())
	}
	blurred = true
	tt.rt.requestFrame()
	if built, more := tt.frame(0); !built || !more {
		t.Fatalf("start blur: built=%v more=%v", built, more)
	}
	builds := tt.builds
	built, more := tt.frame(50 * time.Millisecond)
	if built || !more || tt.builds != builds {
		t.Fatalf("mid blur: built=%v more=%v builds=%d (want %d)", built, more, tt.builds, builds)
	}
	if b := card.effectiveBlur(); b < 1.9 || b > 2.1 {
		t.Errorf("halfway blur = %v, want ~2", b)
	}
	if card.st.effectLayer == nil {
		t.Fatal("expected effectLayer while Pose.Blur > 0")
	}
	// Finish blurring to 4.
	tt.frame(60 * time.Millisecond)
	if b := card.effectiveBlur(); b < 3.99 || b > 4.01 {
		t.Errorf("settled blur = %v, want 4", b)
	}
	if !card.noCull {
		t.Error("expected noCull when Pose.Blur > 0")
	}
	// Animate back to 0 and verify layer + blurPad are released.
	blurred = false
	tt.rt.requestFrame()
	tt.frame(0)
	builds = tt.builds
	tt.frame(50 * time.Millisecond)
	if tt.builds != builds {
		t.Fatalf("unblurring rebuilt view: got %d want %d", tt.builds, builds)
	}
	tt.frame(60 * time.Millisecond)
	if card.effectiveBlur() != 0 || card.st.blurPad != 0 || card.st.effectLayer != nil {
		t.Errorf("after blur returns to 0: blur=%v blurPad=%v layer=%v", card.effectiveBlur(), card.st.blurPad, card.st.effectLayer)
	}
}

func TestPoseBlurCombinesWithElementBlurAndReduceMotion(t *testing.T) {
	blurred := false
	var card *node
	tt, now := clockTester(func(c *context) {
		p := Pose{}
		if blurred {
			p = Pose{Blur: 4, Fade: 1}
		}
		card = coreBox(c).Size(40, 40).Blur(3).
			AnimatePose(p, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
	}, 200, 200)
	if card.effectiveBlur() != 3 {
		t.Fatalf("initial effectiveBlur = %v, want 3", card.effectiveBlur())
	}
	tt.SetPreferences(Preferences{ReduceMotion: true})
	blurred = true
	tt.Frame()
	*now = now.Add(50 * time.Millisecond)
	tt.Frame()
	// With ReduceMotion, Blur snaps to 4 (combined with 3 => 5), while Fade stays smooth.
	if b := card.effectiveBlur(); b < 4.99 || b > 5.01 {
		t.Errorf("ReduceMotion effectiveBlur = %v, want 5 (hypot(3,4))", b)
	}
	if card.poseFade < 0.4 || card.poseFade > 0.6 {
		t.Errorf("ReduceMotion poseFade = %v, want ~0.5", card.poseFade)
	}
}

func TestAnimatePoseFromFirstMountAndSubsequent(t *testing.T) {
	show := false
	var card *node
	from := Pose{Y: 20, Scale: 0.8, Fade: 1, Blur: 4}
	target := Pose{}
	tt := newRepaintTester(func(c *context) {
		if !show {
			return
		}
		card = coreBox(c).Size(40, 40).Background(RGB(255, 0, 0)).
			AnimatePoseFrom(from, target, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
	})
	show = true
	tt.rt.requestFrame()
	if built, more := tt.frame(0); !built || !more {
		t.Fatalf("mount: built=%v more=%v", built, more)
	}
	// Scale 0.8 around center (20,20) shifts top-left Y by +4, so 20+4=24.
	if card.poseFade != 1 || card.poseBlur != 4 || card.st.world.Y < 23.9 || card.st.world.Y > 24.1 {
		t.Fatalf("frame 0: fade=%v blur=%v y=%v, want 1, 4, 24", card.poseFade, card.poseBlur, card.st.world.Y)
	}
	if !tt.rt.repainting {
		t.Fatal("expected AnimatePoseFrom with from.Fade=1 to schedule repaintFrame")
	}
	builds := tt.builds
	built, more := tt.frame(50 * time.Millisecond)
	if built || !more || tt.builds != builds {
		t.Fatalf("mid enter: built=%v more=%v builds=%d (want %d)", built, more, tt.builds, builds)
	}
	// Halfway: Y=10, Scale=0.9 (+2 around center) => 12, Fade=0.5, Blur=2.
	if card.poseFade < 0.45 || card.poseFade > 0.55 || card.poseBlur < 1.9 || card.poseBlur > 2.1 || card.st.world.Y < 11.5 || card.st.world.Y > 12.5 {
		t.Errorf("halfway enter: fade=%v blur=%v y=%v", card.poseFade, card.poseBlur, card.st.world.Y)
	}
	// While already mounted on the previous frame, a changed `from` must be ignored.
	from = Pose{Y: 200, Fade: 1, Blur: 20}
	tt.rt.requestFrame()
	tt.frame(0)
	if card.st.world.Y > 15 || card.poseBlur > 3 || card.poseFade > 0.6 {
		t.Errorf("subsequent frame did not ignore from: fade=%v blur=%v y=%v", card.poseFade, card.poseBlur, card.st.world.Y)
	}
	// ReduceMotion snaps non-fade channels immediately on first mount while fading smoothly.
	var rmCard *node
	rmShow := false
	rmTT, rmNow := clockTester(func(c *context) {
		if rmShow {
			rmCard = coreBox(c).Size(40, 40).
				AnimatePoseFrom(Pose{Y: 20, Blur: 4, Fade: 1}, Pose{}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
		}
	}, 100, 100)
	rmTT.SetPreferences(Preferences{ReduceMotion: true})
	rmShow = true
	rmTT.Frame()
	*rmNow = rmNow.Add(50 * time.Millisecond)
	rmTT.Frame()
	if rmCard.st.world.Y != 0 || rmCard.poseBlur != 0 || rmCard.poseFade < 0.4 || rmCard.poseFade > 0.6 {
		t.Errorf("ReduceMotion AnimatePoseFrom: y=%v blur=%v fade=%v", rmCard.st.world.Y, rmCard.poseBlur, rmCard.poseFade)
	}
	// Verify public Element.AnimatePoseFrom wrapper compiles and starts animation.
	pubTT := NewTester(func(c *Context) {
		Box(c).Size(40, 40).AnimatePoseFrom(Pose{Fade: 1, Blur: 4}, Pose{}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
	}, 100, 100)
	pubTT.Frame()
	if pubTT.rt.c.root.first.poseBlur != 4 || pubTT.rt.c.root.first.poseFade != 1 {
		t.Errorf("public Element.AnimatePoseFrom did not initialize from pose: blur=%v fade=%v",
			pubTT.rt.c.root.first.poseBlur, pubTT.rt.c.root.first.poseFade)
	}
}

func TestBlurAnimationNoResizeAndSingleDraw(t *testing.T) {
	t.Run("4_to_0_with_large_shadow", func(t *testing.T) {
		show := false
		var modal *node
		draws := 0
		tt := newRepaintTester(func(c *context) {
			if !show {
				return
			}
			coreBox(c).Fill().Background(RGB(255, 255, 255)).Padding(60).Children(func() {
				modal = coreBox(c).Size(120, 80).Background(RGB(40, 80, 200)).
					AnimatePoseFrom(Pose{Blur: 4}, Pose{Blur: 0}, Animation{Duration: 100 * time.Millisecond, Ease: Linear}).
					Children(func() {
						// Large shadow that used to trigger a second full draw on frame 0.
						coreBox(c).Size(80, 40).Background(RGB(255, 255, 255)).
							Shadow(0, 12, 32, 0, RGBA(0, 0, 0, 80)).
							Draw(func(p *Painter, r Rect) { draws++ })
					})
			})
		})
		show = true
		tt.rt.requestFrame()
		tt.frame(0)
		if draws != 1 {
			t.Fatalf("frame 0 drew %d times, want 1 (no shadow double-paint)", draws)
		}
		if modal.st.effectLayer == nil {
			t.Fatal("expected effectLayer on frame 0")
		}
		img := modal.st.effectLayer.img
		if img.Transient {
			t.Error("expected blur layer to be kept (Transient=false)")
		}
		id := img.ID()
		ver := img.Version()
		w, h := img.W, img.H
		for range 4 {
			tt.frame(20 * time.Millisecond)
			if modal.st.effectLayer == nil {
				t.Fatal("effectLayer dropped before blur reached 0")
			}
			cur := modal.st.effectLayer.img
			if cur.ID() != id {
				t.Fatalf("blur layer texture replaced during animation: %d -> %d", id, cur.ID())
			}
			if cur.W != w || cur.H != h {
				t.Fatalf("blur layer resized during animation: %dx%d -> %dx%d", w, h, cur.W, cur.H)
			}
			if cur.Version() != ver {
				t.Fatalf("blur layer redrawn during animation: ver %d -> %d", ver, cur.Version())
			}
			if draws != 1 {
				t.Fatalf("child Draw ran %d times during blur animation, want 1", draws)
			}
		}
		// Finish animation: blur reaches 0 and layer/blurPad are cleaned up.
		tt.frame(30 * time.Millisecond)
		if modal.effectiveBlur() != 0 || modal.st.blurPad != 0 || modal.st.effectLayer != nil {
			t.Errorf("after blur->0: blur=%v blurPad=%v layer=%v", modal.effectiveBlur(), modal.st.blurPad, modal.st.effectLayer)
		}
	})

	t.Run("0_to_1_5_no_resize", func(t *testing.T) {
		show := false
		var panel *node
		draws := 0
		tt := newRepaintTester(func(c *context) {
			if !show {
				return
			}
			panel = coreBox(c).Size(100, 60).Background(RGB(50, 90, 200)).
				AnimatePoseFrom(Pose{Blur: 0}, Pose{Blur: 1.5}, Animation{Duration: 100 * time.Millisecond, Ease: Linear}).
				Children(func() {
					coreBox(c).Size(50, 30).Draw(func(p *Painter, r Rect) { draws++ })
				})
		})
		show = true
		tt.rt.requestFrame()
		tt.frame(0)
		drawsAfterMount := draws
		// First repaint creates the layer and paints once.
		tt.frame(20 * time.Millisecond)
		if panel.st.effectLayer == nil {
			t.Fatal("expected effectLayer when blur > 0")
		}
		img := panel.st.effectLayer.img
		id, ver, w, h := img.ID(), img.Version(), img.W, img.H
		drawsAfterLayer := draws
		if drawsAfterLayer != drawsAfterMount+1 {
			t.Fatalf("expected 1 draw to populate blur layer, got %d", drawsAfterLayer-drawsAfterMount)
		}
		for range 4 {
			tt.frame(20 * time.Millisecond)
			cur := panel.st.effectLayer.img
			if cur.ID() != id || cur.W != w || cur.H != h || cur.Version() != ver {
				t.Fatalf("0->1.5 changed layer: id=%d/%d size=%dx%d/%dx%d ver=%d/%d",
					cur.ID(), id, cur.W, cur.H, w, h, cur.Version(), ver)
			}
			if draws != drawsAfterLayer {
				t.Fatalf("0->1.5 redrew child: %d != %d", draws, drawsAfterLayer)
			}
		}
	})
}

func TestKeptLayerShortCircuitAndNestedPose(t *testing.T) {
	show := false
	moveInner := false
	outerDraws, innerDraws := 0, 0
	var outer *node
	tt := newRepaintTester(func(c *context) {
		if !show {
			return
		}
		innerPose := Pose{}
		if moveInner {
			innerPose = Pose{X: 30}
		}
		a := Animation{Duration: 100 * time.Millisecond, Ease: Linear}
		outer = coreBox(c).Size(120, 80).Background(RGB(255, 255, 255)).Cache().
			AnimatePoseFrom(Pose{X: 0, Y: 0}, Pose{X: 40, Y: 20}, a).
			Children(func() {
				coreBox(c).Size(20, 20).Draw(func(p *Painter, r Rect) { outerDraws++ })
				coreBox(c).Size(20, 20).AnimatePose(innerPose, a).
					Draw(func(p *Painter, r Rect) { innerDraws++ })
			})
	})
	show = true
	tt.rt.requestFrame()
	tt.frame(0)
	if outerDraws != 1 || innerDraws != 1 {
		t.Fatalf("frame 0: outer=%d inner=%d, want 1, 1", outerDraws, innerDraws)
	}
	// Outer pose moves alone: keptLayer short-circuits in O(1), skipping child Draw calls.
	tt.frame(50 * time.Millisecond)
	if outerDraws != 1 || innerDraws != 1 {
		t.Fatalf("outer moving only: outer=%d inner=%d, want 1, 1 (O(1) short-circuit)", outerDraws, innerDraws)
	}
	// Now start animating a nested descendant's pose: keptLayer MUST repaint.
	moveInner = true
	tt.rt.requestFrame()
	tt.frame(0)
	baseOuter, baseInner := outerDraws, innerDraws
	tt.frame(50 * time.Millisecond)
	if outerDraws <= baseOuter || innerDraws <= baseInner {
		t.Fatalf("nested pose moving was falsely short-circuited: outer=%d->%d inner=%d->%d",
			baseOuter, outerDraws, baseInner, innerDraws)
	}
	// Wait for nested pose to settle, then verify repaintFrame short-circuits again.
	tt.frame(60 * time.Millisecond)
	_ = outer
	settledOuter, settledInner := outerDraws, innerDraws
	tt.rt.redraw, tt.rt.untracked = true, true
	tt.frame(10 * time.Millisecond)
	if outerDraws != settledOuter || innerDraws != settledInner {
		t.Fatalf("after settle: outer=%d->%d inner=%d->%d, expected short-circuit",
			settledOuter, outerDraws, settledInner, innerDraws)
	}
}

func TestCacheAndPoseBlurCombined(t *testing.T) {
	show := false
	draws := 0
	var box *node
	tt := newRepaintTester(func(c *context) {
		if !show {
			return
		}
		box = coreBox(c).Size(60, 40).Background(RGB(220, 40, 40)).Cache().
			AnimatePoseFrom(Pose{Blur: 3}, Pose{Blur: 3}, Animation{Duration: 100 * time.Millisecond, Ease: Linear}).
			Children(func() {
				coreBox(c).Size(20, 20).Draw(func(p *Painter, r Rect) { draws++ })
			})
	})
	show = true
	tt.rt.requestFrame()
	tt.frame(0)
	// Check that scene emitted OpImage with blur = 3*scale.
	foundBlur := false
	for _, op := range tt.rt.scene.Ops {
		if op.Image == box.st.effectLayer.img && op.Blur >= 2.9 && op.Blur <= 3.1 {
			foundBlur = true
		}
	}
	if !foundBlur {
		t.Fatalf("expected OpImage with Blur ~3, ops=%+v", tt.rt.scene.Ops)
	}
	if draws != 1 {
		t.Fatalf("initial draws = %d, want 1", draws)
	}
	tt.rt.redraw, tt.rt.untracked = true, true
	tt.frame(16 * time.Millisecond)
	if draws != 1 {
		t.Fatalf("expected cache hit on repaintFrame, draws = %d", draws)
	}
}

func TestPoseSettleRebuildsForWebViewPlacement(t *testing.T) {
	show := false
	tt := newRepaintTester(func(c *context) {
		if !show {
			return
		}
		coreBox(c).Size(100, 60).
			AnimatePoseFrom(Pose{Scale: 0.9}, Pose{Scale: 1}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
	})
	show = true
	tt.rt.requestFrame()
	tt.frame(0)
	// Simulate an active WebView registered on the last build frame.
	tt.rt.webPlaces = append(tt.rt.webPlaces, webPlace{})
	// Mid-animation: repaint-only, no rebuild.
	builds := tt.builds
	if built, more := tt.frame(50 * time.Millisecond); built || !more || tt.builds != builds {
		t.Fatalf("mid: built=%v more=%v builds=%d (want %d)", built, more, tt.builds, builds)
	}
	// Settle frame: triggers rt.animating=true so the next frame rebuilds for placeWebViews.
	built, more := tt.frame(60 * time.Millisecond)
	if built || !more || !tt.rt.animating {
		t.Fatalf("settle: built=%v more=%v animating=%v, want animating=true", built, more, tt.rt.animating)
	}
	// Next frame rebuilds once.
	if built, _ := tt.frame(10 * time.Millisecond); !built || tt.builds != builds+1 {
		t.Fatalf("post-settle: built=%v builds=%d (want %d)", built, tt.builds, builds+1)
	}
}

// Regression test for P0-1: a groupLayer sliding through a clip in repaintFrame
// must redraw when its visible slice (ox, oy, view) changes even if w, h stay equal.
func TestGroupLayerSlidesThroughClipInRepaintFrame(t *testing.T) {
	show := false
	tt := newRepaintTester(func(c *context) {
		if !show {
			return
		}
		coreBox(c).Size(100, 100).Background(RGB(255, 255, 255)).ClipX().ClipY().Children(func() {
			coreBox(c).Size(200, 100).Opacity(0.5).
				AnimatePoseFrom(Pose{X: 0}, Pose{X: -100}, Animation{Duration: 100 * time.Millisecond, Ease: Linear}).
				Children(func() {
					// Overlapping children force a groupLayer.
					coreBox(c).Absolute().Left(0).Top(0).Size(100, 100).Background(RGB(255, 0, 0))
					coreBox(c).Absolute().Left(50).Top(0).Size(50, 100).Background(RGB(255, 0, 0))
					coreBox(c).Absolute().Left(100).Top(0).Size(100, 100).Background(RGB(0, 0, 255))
					coreBox(c).Absolute().Left(100).Top(0).Size(50, 100).Background(RGB(0, 0, 255))
				})
		})
	})
	show = true
	tt.rt.requestFrame()
	tt.frame(0)
	// At X=0, (20,50) is red blended over white.
	if p := tt.Image().RGBAAt(20, 50); p.R < 200 || p.B > 160 {
		t.Fatalf("at X=0, (20,50) = %v, want red-tinted", p)
	}
	// At end of animation (X=-100), (20,50) should show blue blended over white.
	tt.frame(100 * time.Millisecond)
	if p := tt.Image().RGBAAt(20, 50); p.B < 200 || p.R > 160 {
		t.Fatalf("at X=-100, (20,50) = %v, want blue-tinted (groupLayer froze?)", p)
	}
}

// Regression test for P0-2: tryScrollRepaint must invalidate keptLayer on the
// scrolled List itself and on enclosing Cache/Blur ancestors.
func TestTryScrollRepaintInvalidatesKeptLayers(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cacheSelf bool
		blurOuter bool
	}{
		{"cached_list", true, false},
		{"cached_parent", false, false},
		{"blurred_parent", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ls := ListState{Overscan: 6, Retain: 16}
			scroll := ScrollState{PaintOnly: true}
			builds, draws := 0, 0
			tt := NewTester(func(c *Context) {
				builds++
				wrap := Box(c).Size(160, 100).Background(RGB(255, 255, 255))
				if !tc.cacheSelf {
					if tc.blurOuter {
						wrap.Blur(2)
					} else {
						wrap.Cache()
					}
				}
				wrap.Children(func() {
					l := List(c.Key("scroll-list"), &ls, 40).Size(160, 100).TrackScroll(&scroll).Rows(func(row ListRow) {
						Box(row.Context).Height(20).Draw(func(p *Painter, r Rect) { draws++ })
					})
					if tc.cacheSelf {
						l.Cache()
					}
				})
			}, 200, 120)
			for range 2 {
				tt.Frame()
			}
			tt.Move(80, 50)
			beforeBuilds, beforeDraws := builds, draws
			tt.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: 80, Y: 50, DY: 30, Precise: true})
			if builds != beforeBuilds {
				t.Fatalf("expected tryScrollRepaint (0 rebuilds), got %d rebuilds", builds-beforeBuilds)
			}
			if scroll.Y <= 0 {
				t.Fatalf("list did not scroll: scroll.Y=%v", scroll.Y)
			}
			if draws <= beforeDraws {
				t.Fatalf("tryScrollRepaint was falsely short-circuited: draws stayed %d", draws)
			}
		})
	}
}

// Regression test for P1-1: dropGroupLayer must release effectLayer when:
// 1. an Opacity<1 group stops overlapping,
// 2. an Opacity<1 leaf node's Pose.Blur returns to 0,
// 3. a node transitions Pose{Blur:4, Fade:0} -> Pose{Blur:0, Fade:1}.
func TestDropGroupLayerFreesTexture(t *testing.T) {
	t.Run("opacity_group_becomes_flat", func(t *testing.T) {
		overlap := true
		var grp *node
		tt := coreNewTester(func(c *context) {
			grp = coreBox(c).Size(100, 60).Opacity(0.5).Children(func() {
				coreBox(c).Absolute().Left(0).Top(0).Size(40, 40).Background(RGB(255, 0, 0))
				left := float32(20)
				if !overlap {
					left = 50
				}
				coreBox(c).Absolute().Left(left).Top(0).Size(40, 40).Background(RGB(0, 0, 255))
			})
		}, 200, 100)
		tt.Frame()
		if grp.st.effectLayer == nil {
			t.Fatal("expected groupLayer while children overlap")
		}
		overlap = false
		tt.Frame()
		if grp.st.effectLayer != nil {
			t.Fatal("expected effectLayer to be released once children no longer overlap")
		}
	})

	t.Run("opacity_leaf_blur_returns_to_zero", func(t *testing.T) {
		show := false
		var leaf *node
		tt := newRepaintTester(func(c *context) {
			if !show {
				return
			}
			leaf = coreBox(c).Size(40, 40).Background(RGB(255, 0, 0)).Opacity(0.5).
				AnimatePoseFrom(Pose{Blur: 4}, Pose{Blur: 0}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
		})
		show = true
		tt.rt.requestFrame()
		tt.frame(0)
		if leaf.st.effectLayer == nil {
			t.Fatal("expected effectLayer while blurred")
		}
		tt.frame(110 * time.Millisecond)
		if leaf.effectiveBlur() != 0 || leaf.st.blurPad != 0 || leaf.st.effectLayer != nil {
			t.Fatalf("after blur->0 on Opacity<1 leaf: blur=%v blurPad=%v layer=%v",
				leaf.effectiveBlur(), leaf.st.blurPad, leaf.st.effectLayer)
		}
	})

	t.Run("blur_to_zero_while_fading_out", func(t *testing.T) {
		show := false
		var modal *node
		tt := newRepaintTester(func(c *context) {
			if !show {
				return
			}
			modal = coreBox(c).Size(60, 40).Background(RGB(255, 0, 0)).
				AnimatePoseFrom(Pose{Blur: 4, Fade: 0}, Pose{Blur: 0, Fade: 1}, Animation{Duration: 100 * time.Millisecond, Ease: Linear}).
				Children(func() {
					coreBox(c).Size(20, 20).Background(RGB(0, 0, 255))
				})
		})
		show = true
		tt.rt.requestFrame()
		tt.frame(0)
		if modal.st.effectLayer == nil {
			t.Fatal("expected effectLayer while blurred and visible")
		}
		tt.frame(110 * time.Millisecond)
		if modal.effectiveBlur() != 0 || modal.st.blurPad != 0 || modal.st.effectLayer != nil {
			t.Fatalf("after fade out + blur->0: blur=%v blurPad=%v layer=%v",
				modal.effectiveBlur(), modal.st.blurPad, modal.st.effectLayer)
		}
	})
}

// Regression test: lookDue (hover style change without rebuild) must break
// keptLayer's O(1) short-circuit via rt.lookFrame.
func TestLookDueBreaksKeptLayerShortCircuit(t *testing.T) {
	draws := 0
	tt := newRepaintTester(func(c *context) {
		coreBox(c).Size(100, 60).Cache().Children(func() {
			coreBox(c).Size(40, 40).Draw(func(p *Painter, r Rect) { draws++ })
		})
	})
	base := draws
	// Plain repaintFrame short-circuits.
	tt.rt.redraw, tt.rt.untracked = true, true
	tt.frame(16 * time.Millisecond)
	if draws != base {
		t.Fatalf("plain repaintFrame should short-circuit: %d != %d", draws, base)
	}
	// lookDue repaintFrame must redraw.
	tt.rt.lookDue = true
	tt.frame(16 * time.Millisecond)
	if draws != base+1 {
		t.Fatalf("lookDue repaintFrame should redraw keptLayer: %d != %d", draws, base+1)
	}
}

// Regression test: Cache() + Pose.Blur 4->0 resets blurPad to 0 and shrinks
// the cached layer cleanly once blur reaches 0.
func TestCacheWithPoseBlurShrinksAfterZero(t *testing.T) {
	show := false
	var box *node
	tt := newRepaintTester(func(c *context) {
		if !show {
			return
		}
		box = coreBox(c).Size(60, 40).Background(RGB(220, 40, 40)).Cache().
			AnimatePoseFrom(Pose{Blur: 4}, Pose{Blur: 0}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
	})
	show = true
	tt.rt.requestFrame()
	tt.frame(0)
	if box.st.blurPad != 12 {
		t.Fatalf("initial blurPad = %v, want 12", box.st.blurPad)
	}
	w0, h0 := box.st.effectLayer.img.W, box.st.effectLayer.img.H
	tt.frame(110 * time.Millisecond)
	if box.st.blurPad != 0 {
		t.Fatalf("after blur->0: blurPad = %v, want 0", box.st.blurPad)
	}
	if box.st.effectLayer == nil {
		t.Fatal("Cache() element should retain its effectLayer")
	}
	if box.st.effectLayer.img.W > w0 || box.st.effectLayer.img.H > h0 {
		t.Fatalf("expected layer not to grow after blur->0: %dx%d -> %dx%d",
			w0, h0, box.st.effectLayer.img.W, box.st.effectLayer.img.H)
	}
	// Verify cached part actually shrank from ~93x73 (blurPad=12) to ~69x49 (blurPad=0).
	c := box.st.effectLayer.cache
	if c.w >= 85 || c.h >= 65 {
		t.Fatalf("cached layer part did not shrink after blur->0: %dx%d", c.w, c.h)
	}
}

// Regression test: AnimatePoseFrom restarts from `from` after being unmounted
// for a frame (r.frame+1 < rt.frame), and snaps immediately when instant.
func TestAnimatePoseFromRemountAndInstant(t *testing.T) {
	show := false
	var card *node
	tt, now := clockTester(func(c *context) {
		if show {
			card = coreBox(c).Size(40, 40).
				AnimatePoseFrom(Pose{Y: 20, Blur: 4, Fade: 1}, Pose{}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
		}
	}, 200, 200)
	// First mount starts at `from` and settles to target after advancing clock.
	show = true
	tt.Frame()
	*now = now.Add(150 * time.Millisecond)
	tt.Frame()
	if card.poseFade != 0 || card.poseBlur != 0 || card.st.world.Y != 0 {
		t.Fatalf("settled: fade=%v blur=%v y=%v", card.poseFade, card.poseBlur, card.st.world.Y)
	}
	// Unmount for one frame, then remount with the same key/parent slot.
	show = false
	tt.Frame()
	show = true
	*now = now.Add(16 * time.Millisecond)
	tt.rt.requestFrame()
	tt.rt.runFrame()
	if card.poseFade != 1 || card.poseBlur != 4 || card.st.world.Y != 20 {
		t.Fatalf("remount did not restart from `from`: fade=%v blur=%v y=%v",
			card.poseFade, card.poseBlur, card.st.world.Y)
	}
	// Instant mode (DisableAnimations) snaps all channels including Fade directly to `to`.
	var instCard *node
	instShow := false
	instTT := coreNewTester(func(c *context) {
		if instShow {
			c.DisableAnimations()
			instCard = coreBox(c).Size(40, 40).
				AnimatePoseFrom(Pose{Y: 20, Blur: 4, Fade: 1}, Pose{}, Animation{Duration: 100 * time.Millisecond, Ease: Linear})
		}
	}, 100, 100)
	instShow = true
	instTT.Frame()
	if instCard.poseFade != 0 || instCard.poseBlur != 0 || instCard.st.world.Y != 0 {
		t.Fatalf("instant AnimatePoseFrom did not snap to target: fade=%v blur=%v y=%v",
			instCard.poseFade, instCard.poseBlur, instCard.st.world.Y)
	}
}

// Regression test for P1-2: Effect + Cache + AnimatePose(Fade) must invalidate
// keptLayer when Fade animates in repaintFrame because e.fade() is baked into cv.
func TestEffectCacheFadeRepaint(t *testing.T) {
	show := false
	draws := 0
	var box *node
	tt := newRepaintTester(func(c *context) {
		if !show {
			return
		}
		box = coreBox(c).Size(60, 40).Background(RGB(255, 0, 0)).
			Effect(imageEffect{region: true}).Cache().
			AnimatePoseFrom(Pose{Fade: 1}, Pose{Fade: 0}, Animation{Duration: 100 * time.Millisecond, Ease: Linear}).
			Draw(func(p *Painter, r Rect) { draws++ })
	})
	show = true
	tt.rt.requestFrame()
	tt.frame(0)
	if box.poseFade != 1 {
		t.Fatalf("frame 0 fade = %v, want 1", box.poseFade)
	}
	baseDraws := draws
	tt.frame(50 * time.Millisecond)
	if box.poseFade < 0.45 || box.poseFade > 0.55 {
		t.Fatalf("frame 1 fade = %v, want ~0.5", box.poseFade)
	}
	if draws <= baseDraws {
		t.Fatalf("Effect+Cache+Pose.Fade was falsely short-circuited: draws stayed %d", draws)
	}
}
