package ui

import (
	"bytes"
	"fmt"
	"testing"
	"time"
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
