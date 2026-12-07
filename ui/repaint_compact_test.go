package ui

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/scene"
)

func TestRepaintPartsCompact5000Frames(t *testing.T) {
	makeView := func() func(c *Context) {
		var t0 time.Time
		return func(c *Context) {
			Box(c).Size(300, 200).Column().Children(func() {
				// Static multi-stop gradient + text outside the animated part.
				Box(c).Size(300, 60).Draw(func(p *Painter, box Rect) {
					p.FillGradient(box, LinearGradient{
						Angle: 90,
						Stops: []GradientStop{
							{At: 0, Color: RGB(20, 40, 80)},
							{At: 0.5, Color: RGB(40, 120, 180)},
							{At: 1, Color: RGB(180, 220, 240)},
						},
					}, 4)
					p.Text(box.X+8, box.Y+20, "static header", 14, RGB(255, 255, 255))
				})
				// Animated Paint-Only part with multi-stop FillGradient + StrokePath + Text.
				Box(c).Size(300, 140).Draw(func(p *Painter, box Rect) {
					p.AnimationFrameRate(60)
					if t0.IsZero() {
						t0 = p.Now()
					}
					ms := int(p.Now().Sub(t0).Milliseconds() / 16)
					tVal := float32(ms%8) / 8
					p.FillGradient(box, LinearGradient{
						Angle: 180,
						Stops: []GradientStop{
							{At: 0, Color: RGB(uint8(40+150*tVal), 50, 90)},
							{At: 0.35, Color: RGB(90, uint8(80+100*tVal), 160)},
							{At: 0.7, Color: RGB(150, 120, uint8(80+150*tVal))},
							{At: 1, Color: RGB(240, 200, 120)},
						},
					}, 6)
					var path Path
					path.MoveTo(box.X+10, box.Y+20+tVal*40)
					path.LineTo(box.X+150, box.Y+80-tVal*30)
					path.LineTo(box.X+280, box.Y+30+tVal*50)
					p.StrokePath(&path, 2, RGB(255, 255, 255))
					p.Text(box.X+12, box.Y+110, fmt.Sprintf("frame %d", ms%10), 14, RGB(255, 255, 255))
				})
			})
		}
	}

	parts := NewTester(makeView(), 300, 200)
	whole := NewTester(makeView(), 300, 200)
	whole.rt.noParts = true

	parts.Frame()
	whole.Frame()
	baseData := sceneData(&parts.rt.scene)
	startFrame := parts.rt.frame

	const frames = 5000
	for i := 0; i < frames; i++ {
		parts.Advance(17 * time.Millisecond)
		whole.Advance(17 * time.Millisecond)
		curData := sceneData(&parts.rt.scene)
		if curData > baseData+128 {
			t.Fatalf("frame %d: sceneData leaked to %d (base %d)", i, curData, baseData)
		}
	}
	if parts.rt.frame != startFrame || parts.rt.partPaints < frames {
		t.Fatalf("fell back to full build/paint: frame %d -> %d, partPaints %d", startFrame, parts.rt.frame, parts.rt.partPaints)
	}
	if !bytes.Equal(parts.Image().Pix, whole.Image().Pix) {
		t.Fatalf("final frame pixels differ between repaintParts and full paint")
	}
}

func TestFocusedInputWithAnimationStaysInRepaintParts(t *testing.T) {
	for _, multiline := range []bool{false, true} {
		name := "TextInput"
		if multiline {
			name = "TextArea"
		}
		t.Run(name, func(t *testing.T) {
			text := "hello world"
			ticks := 0
			tt := NewTester(func(c *Context) {
				Box(c).Size(300, 160).Column().Children(func() {
					if multiline {
						TextArea(c, &text).Size(280, 60)
					} else {
						TextInput(c, &text).Size(280, 36)
					}
					Box(c).Size(280, 60).Draw(func(p *Painter, box Rect) {
						p.AnimationFrameRate(60)
						ticks++
						p.Fill(Rect{X: box.X + float32(ticks%40), Y: box.Y, W: 10, H: 10}, RGB(255, 0, 0), 0)
					})
				})
			}, 300, 160)

			tt.Frame()
			tt.ClickAt(20, 20)
			tt.Frame()
			if len(tt.rt.drawn) < 2 {
				t.Fatalf("%s expected both input and animation in rt.drawn, got %d", name, len(tt.rt.drawn))
			}
			if tt.rt.untracked {
				t.Fatalf("%s focused set rt.untracked = true", name)
			}
			startFrame := tt.rt.frame
			startParts := tt.rt.partPaints
			for i := 0; i < 40; i++ {
				tt.Advance(20 * time.Millisecond)
				if tt.rt.untracked {
					t.Fatalf("%s frame %d: rt.untracked became true", name, i)
				}
			}
			if tt.rt.frame != startFrame {
				t.Fatalf("%s fell back to full tree build: frame %d -> %d", name, startFrame, tt.rt.frame)
			}
			if tt.rt.partPaints <= startParts+30 {
				t.Fatalf("%s expected repaintParts hits, got %d -> %d", name, startParts, tt.rt.partPaints)
			}
		})
	}
}

func TestCompactPartsWideSentinelEmptyRangesAndWordsRealloc(t *testing.T) {
	var rt engine
	fx := &scene.Effect{Name: "test"}
	bigWords := make([]uint32, 64)
	for i := range bigWords {
		bigWords[i] = uint32(i + 1)
	}
	s := &scene.Scene{
		Width:  100,
		Height: 100,
		Glyphs: []scene.Glyph{{X: 1, Y: 2}},
		Stops:  []scene.Stop{{Color: scene.Color{R: 255, A: 255}}},
		Wide:   []scene.WideColors{{Color: [4]float32{1, 0, 0, 1}}},
		Effects: []scene.EffectOp{
			{
				Effect:       fx,
				Glyphs:       [2]int32{1, 1}, // empty range
				Uniforms:     bigWords[:4],
				WideUniforms: bigWords[4:8],
				Instances:    bigWords[8:16],
			},
			{
				Effect:    fx,
				Glyphs:    [2]int32{0, 1},
				Uniforms:  bigWords[:32],
				Instances: bigWords[32:64],
			},
		},
		Ops: []scene.Op{
			{Kind: scene.OpGlyphs, Start: 1, End: 1},                                    // empty glyph range
			{Kind: scene.OpFill, Paint: scene.PaintLinearStops, Stops: [2]int32{1, 1}}, // empty stops range
			{Kind: scene.OpEffect, Start: 0},
			{Kind: scene.OpEffect, Start: 1},
		},
	}

	rt.compactParts(s)

	if len(s.Wide) == 0 {
		t.Fatalf("expected wide sentinel to be preserved when WideUniforms are present")
	}
	if s.Ops[0].Start != 0 || s.Ops[0].End != 0 {
		t.Fatalf("empty OpGlyphs not zeroed: %d..%d", s.Ops[0].Start, s.Ops[0].End)
	}
	if s.Ops[1].Stops != [2]int32{0, 0} {
		t.Fatalf("empty Stops not zeroed: %v", s.Ops[1].Stops)
	}
	if s.Effects[0].Glyphs != [2]int32{0, 0} {
		t.Fatalf("empty Effect.Glyphs not zeroed: %v", s.Effects[0].Glyphs)
	}
	// Verify all Effect word slices point into s.Words' final backing array.
	if len(s.Words) == 0 {
		t.Fatalf("expected s.Words to be populated")
	}
	base := &s.Words[0]
	_ = base
	for i := range s.Effects {
		e := &s.Effects[i]
		for _, sl := range [][]uint32{e.Uniforms, e.WideUniforms, e.Instances} {
			if len(sl) == 0 {
				continue
			}
			// Mutating sl[0] must be visible in s.Words (same backing array).
			orig := sl[0]
			sl[0] = 0xdeadbeef
			found := false
			for _, w := range s.Words {
				if w == 0xdeadbeef {
					found = true
					break
				}
			}
			sl[0] = orig
			if !found {
				t.Fatalf("effect %d slice detached from s.Words backing array", i)
			}
		}
	}
}
