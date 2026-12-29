package scene

import (
	"image"
	"math"
	"testing"
)

// TestDamageOfNestedTransformedClip checks that a clip under a
// transform that turns it, nested in a rounded one, changes all the
// rounded one cuts as it comes and goes: the GPU's renderers then cut the
// outer clip with a mask rather than in the shader, at its edges a unit in
// the last place apart. A clip only moved changes nothing around it, as
// the renderers cut it as any other.
func TestDamageOfNestedTransformedClip(t *testing.T) {
	outer := Op{Kind: OpPushClip, Rect: Rect{X: 10, Y: 10, W: 150, H: 150}, Radii: Uniform(8)}
	corner := Op{Kind: OpFill, Rect: Rect{X: 10, Y: 10, W: 20, H: 20}, Color: Color{R: 255, A: 255}}
	nested := []Op{
		{Kind: OpPushClip, Rect: Rect{W: 40, H: 40}, Transform: Translation(100, 100).Mul(Rotation(10))},
		{Kind: OpFill, Rect: Rect{X: 100, Y: 100, W: 20, H: 20}, Color: Color{G: 255, A: 255}},
		{Kind: OpPopClip},
	}
	without := &Scene{Width: 200, Height: 200, Ops: []Op{outer, corner, {Kind: OpPopClip}}}
	with := &Scene{Width: 200, Height: 200, Ops: append(append([]Op{outer, corner}, nested...), Op{Kind: OpPopClip})}
	for _, frames := range [][2]*Scene{{without, with}, {with, without}} {
		d := Differ{Reach: 2}
		d.Diff(frames[0])
		d.Remember(frames[0])
		damage, ok := d.Diff(frames[1])
		if !ok {
			t.Fatal("no damage found")
		}
		// The fill in the outer clip's corner, which the inner clip
		// does not reach.
		at := image.Rect(10, 10, 30, 30)
		hit := false
		for _, r := range damage {
			hit = hit || at.In(r)
		}
		if !hit {
			t.Errorf("%d to %d ops: damage %v misses %v", len(frames[0].Ops), len(frames[1].Ops), damage, at)
		}
	}
	nested[0].Transform = Translation(100.5, 100.25)
	with.Ops = append(append([]Op{outer, corner}, nested...), Op{Kind: OpPopClip})
	d := Differ{Reach: 2}
	d.Diff(without)
	d.Remember(without)
	damage, _ := d.Diff(with)
	for _, r := range damage {
		if r.Overlaps(image.Rect(10, 10, 30, 30)) {
			t.Errorf("a clip only moved coming: damage %v reaches the outer clip's corner", damage)
		}
	}
}

// TestDamageOfClipInRoundedCorners checks that a clip reaching into the
// corners of a rounded one changes all the rounded one cuts as it comes
// and goes, which the GPU's renderers then cut with a mask (#1418), and
// that one away from them changes only what it cuts.
func TestDamageOfClipInRoundedCorners(t *testing.T) {
	outer := Op{Kind: OpPushClip, Rect: Rect{X: 10, Y: 10, W: 150, H: 150}, Radii: Uniform(8)}
	corner := Op{Kind: OpFill, Rect: Rect{X: 10, Y: 10, W: 20, H: 20}, Color: Color{R: 255, A: 255}}
	nested := func(r Rect) []Op {
		return []Op{{Kind: OpPushClip, Rect: r}, {Kind: OpFill, Rect: r, Color: Color{G: 255, A: 255}}, {Kind: OpPopClip}}
	}
	without := &Scene{Width: 200, Height: 200, Ops: []Op{outer, corner, {Kind: OpPopClip}}}
	at := image.Rect(10, 10, 30, 30)
	for _, c := range []struct {
		r       Rect
		corners bool
	}{{Rect{X: 10, Y: 120, W: 150, H: 40}, true}, {Rect{X: 60, Y: 60, W: 40, H: 40}, false}} {
		with := &Scene{Width: 200, Height: 200, Ops: append(append([]Op{outer, corner}, nested(c.r)...), Op{Kind: OpPopClip})}
		for _, frames := range [][2]*Scene{{without, with}, {with, without}} {
			d := Differ{Reach: 2}
			d.Diff(frames[0])
			d.Remember(frames[0])
			damage, ok := d.Diff(frames[1])
			if !ok {
				t.Fatal("no damage found")
			}
			hit := false
			for _, r := range damage {
				hit = hit || r.Overlaps(at)
			}
			if hit != c.corners {
				t.Errorf("clip %v, %d to %d ops: damage %v reaches %v: %v", c.r, len(frames[0].Ops), len(frames[1].Ops), damage, at, hit)
			}
		}
	}
}

// A masked clip changes all it cuts when its mask changes: the stops of
// its gradient, or the pixels of its image; and nothing when they are the
// same, in another frame's scene.
func TestDamageOfMaskedClip(t *testing.T) {
	img := NewImageRGBA(4, 4, make([]byte, 64))
	build := func(alpha uint8) *Scene {
		return &Scene{Width: 100, Height: 100, Stops: []Stop{{Color: Color{A: alpha}}, {Color: Color{}, At: 1}}, Ops: []Op{
			{Kind: OpPushClip, Rect: Rect{X: 10, Y: 10, W: 40, H: 40}, Paint: PaintLinearStops, Gradient: [4]float32{10, 10, 50, 10}, Stops: [2]int32{0, 2}},
			{Kind: OpFill, Rect: Rect{X: 10, Y: 10, W: 40, H: 40}, Color: Color{R: 255, A: 255}},
			{Kind: OpPopClip},
			{Kind: OpPushClip, Rect: Rect{X: 60, Y: 60, W: 4, H: 4}, Image: img, Src: Rect{W: 4, H: 4}},
			{Kind: OpFill, Rect: Rect{X: 60, Y: 60, W: 4, H: 4}, Color: Color{G: 255, A: 255}},
			{Kind: OpPopClip},
		}}
	}
	d := Differ{Reach: 1}
	d.Diff(build(255))
	d.Remember(build(255))
	if damage, ok := d.Diff(build(255)); !ok || len(damage) != 0 {
		t.Fatalf("the same masks: damage %v, %v", damage, ok)
	}
	d.Remember(build(255))
	if damage, ok := d.Diff(build(128)); !ok || len(damage) != 1 || !image.Rect(10, 10, 50, 50).In(damage[0]) {
		t.Errorf("other stops: damage %v, %v", damage, ok)
	}
	d.Remember(build(128))
	img.Changed()
	if damage, ok := d.Diff(build(128)); !ok || len(damage) != 1 || !image.Rect(60, 60, 64, 64).In(damage[0]) {
		t.Errorf("the image changed: damage %v, %v", damage, ok)
	}
}

// An effect painting quads (EffectOp.Instances) damages where it paints
// when a quad's data changes, though the scene reuses its words next
// frame (Words), and nothing when the quads stay the same.
func TestDamageOfInstances(t *testing.T) {
	fx := &Effect{Name: "quads"}
	words := make([]uint32, 2*(InstanceHead+1))
	build := func(data float32) *Scene {
		for i, q := range []Rect{{X: 10, Y: 10, W: 20, H: 20}, {X: 50, Y: 40, W: 20, H: 20}} {
			w := words[i*(InstanceHead+1):]
			for k, v := range []float32{q.X, q.Y, q.W, q.H, q.W, q.H, data} {
				w[k] = math.Float32bits(v)
			}
		}
		return &Scene{Width: 100, Height: 100, Words: words,
			Ops:     []Op{{Kind: OpEffect, Rect: Rect{X: 10, Y: 10, W: 60, H: 50}}},
			Effects: []EffectOp{{Effect: fx, Instances: words, InstanceWords: InstanceHead + 1}}}
	}
	d := Differ{Reach: 1}
	d.Diff(build(1))
	d.Remember(build(1))
	if damage, ok := d.Diff(build(1)); !ok || len(damage) != 0 {
		t.Fatalf("the same quads: damage %v, %v", damage, ok)
	}
	d.Remember(build(1))
	if damage, ok := d.Diff(build(2)); !ok || len(damage) != 1 || !image.Rect(10, 10, 70, 60).In(damage[0]) {
		t.Errorf("other data: damage %v, %v", damage, ok)
	}
}

// TestDifferRememberAfterCompaction checks that Differ.Remember keeps all ops
// in sync with compacted auxiliary tables when a shared prefix's Glyphs or
// Stops offsets shift (as ui.compactParts does after ShaderFill/Text parts).
func TestDifferRememberAfterCompaction(t *testing.T) {
	fx := &Effect{Name: "shaderFill"}
	// Frame 1: dead prefix entries in Glyphs/Stops before the live prefix ops,
	// followed by a changing tail op.
	f1 := &Scene{
		Width: 200, Height: 200,
		Glyphs: []Glyph{
			{X: 999, Y: 999}, // dead glyph 0
			{X: 10, Y: 20},   // live glyph 1 for prefix op 0
			{X: 30, Y: 40},   // live glyph 2 for prefix op 1 (effect)
		},
		Stops: []Stop{
			{Color: Color{A: 1}},          // dead stop 0
			{Color: Color{R: 255, A: 255}}, // live stop 1
			{Color: Color{B: 255, A: 255}, At: 1},
		},
		Effects: []EffectOp{
			{Effect: fx, Glyphs: [2]int32{2, 3}},
		},
		Ops: []Op{
			{Kind: OpGlyphs, Rect: Rect{X: 10, Y: 10, W: 20, H: 20}, Start: 1, End: 2, Paint: PaintLinearStops, Stops: [2]int32{1, 3}},
			{Kind: OpEffect, Rect: Rect{X: 30, Y: 10, W: 20, H: 20}, Start: 0},
			{Kind: OpFill, Rect: Rect{X: 100, Y: 100, W: 20, H: 20}, Color: Color{R: 255, A: 255}},
		},
	}
	// Frame 2: compacted prefix (indices shifted to 0), tail op changed.
	f2 := &Scene{
		Width: 200, Height: 200,
		Glyphs: []Glyph{
			{X: 10, Y: 20},
			{X: 30, Y: 40},
		},
		Stops: []Stop{
			{Color: Color{R: 255, A: 255}},
			{Color: Color{B: 255, A: 255}, At: 1},
		},
		Effects: []EffectOp{
			{Effect: fx, Glyphs: [2]int32{1, 2}},
		},
		Ops: []Op{
			{Kind: OpGlyphs, Rect: Rect{X: 10, Y: 10, W: 20, H: 20}, Start: 0, End: 1, Paint: PaintLinearStops, Stops: [2]int32{0, 2}},
			{Kind: OpEffect, Rect: Rect{X: 30, Y: 10, W: 20, H: 20}, Start: 0},
			{Kind: OpFill, Rect: Rect{X: 100, Y: 100, W: 20, H: 20}, Color: Color{G: 255, A: 255}},
		},
	}
	// Frame 3: prefix unchanged (still compacted), tail op moved.
	f3 := &Scene{
		Width:  200,
		Height: 200,
		Glyphs: append([]Glyph(nil), f2.Glyphs...),
		Stops:  append([]Stop(nil), f2.Stops...),
		Effects: []EffectOp{
			{Effect: fx, Glyphs: [2]int32{1, 2}},
		},
		Ops: []Op{
			{Kind: OpGlyphs, Rect: Rect{X: 10, Y: 10, W: 20, H: 20}, Start: 0, End: 1, Paint: PaintLinearStops, Stops: [2]int32{0, 2}},
			{Kind: OpEffect, Rect: Rect{X: 30, Y: 10, W: 20, H: 20}, Start: 0},
			{Kind: OpFill, Rect: Rect{X: 140, Y: 100, W: 20, H: 20}, Color: Color{G: 255, A: 255}},
		},
	}

	d := Differ{Reach: 1}
	d.Diff(f1)
	d.Remember(f1)

	dmg2, ok := d.Diff(f2)
	if !ok || len(dmg2) != 1 || !image.Rect(100, 100, 120, 120).In(dmg2[0]) {
		t.Fatalf("frame 2 damage = %v, %v", dmg2, ok)
	}
	d.Remember(f2)

	dmg3, ok := d.Diff(f3)
	if !ok || len(dmg3) == 0 {
		t.Fatalf("frame 3 damage = %v, %v", dmg3, ok)
	}
	for _, r := range dmg3 {
		if r.Overlaps(image.Rect(10, 10, 50, 30)) {
			t.Fatalf("frame 3 falsely damaged unchanged prefix: %v", dmg3)
		}
	}
	d.Remember(f3)
}

// TestDamageSubpixelGlyphUsesColorAtlas verifies that ClearType subpixel glyphs
// (Subpixel: true, Colored: false) check ColorAtlas change rects rather than
// MaskAtlas change rects.
func TestDamageSubpixelGlyphUsesColorAtlas(t *testing.T) {
	mask := NewAtlas(1, 64, 64)
	color := NewAtlas(4, 64, 64)
	makeScene := func() *Scene {
		return &Scene{
			Width:      100,
			Height:     100,
			MaskAtlas:  mask,
			ColorAtlas: color,
			Glyphs: []Glyph{{
				X: 10, Y: 10, W: 12, H: 12,
				U: 0, V: 0, UW: 12, VH: 12,
				Subpixel: true, Colored: false,
			}},
			Ops: []Op{{
				Kind: OpGlyphs, Rect: Rect{X: 10, Y: 10, W: 12, H: 12},
				Start: 0, End: 1,
			}},
		}
	}

	s1 := makeScene()
	d := Differ{Reach: 1}
	d.Diff(s1)
	d.Remember(s1)

	// Changing only MaskAtlas must NOT damage a subpixel glyph.
	x, y, ok := mask.Alloc(12, 12)
	if !ok {
		t.Fatal("mask alloc failed")
	}
	mask.Put(x, y, 12, 12, make([]byte, 12*12), 12)
	s2 := makeScene()
	dmg, known := d.Diff(s2)
	if !known || len(dmg) != 0 {
		t.Fatalf("MaskAtlas change falsely damaged subpixel glyph: dmg=%v known=%v", dmg, known)
	}
	d.Remember(s2)

	// Changing ColorAtlas overlapping the glyph's UV MUST damage it.
	color.Put(0, 0, 12, 12, make([]byte, 12*12*4), 12*4)
	s3 := makeScene()
	dmg, known = d.Diff(s3)
	if !known || len(dmg) == 0 {
		t.Fatalf("ColorAtlas change failed to damage subpixel glyph: dmg=%v known=%v", dmg, known)
	}
}

func TestDamageOfEffectImages(t *testing.T) {
	fx := &Effect{Name: "textured"}
	img0 := NewImageRGBA(4, 4, make([]byte, 64))
	img1 := NewImageRGBA(4, 4, make([]byte, 64))
	img2 := NewImageRGBA(4, 4, make([]byte, 64))
	want := image.Rect(10, 20, 50, 60)
	build := func(a, b *Image) *Scene {
		return &Scene{
			Width:   100,
			Height:  100,
			Ops:     []Op{{Kind: OpEffect, Rect: Rect{X: 10, Y: 20, W: 40, H: 40}}},
			Effects: []EffectOp{{Effect: fx, Images: [4]*Image{a, b}}},
		}
	}

	d := Differ{Reach: 1}
	s := build(img0, img1)
	d.Diff(s)
	d.Remember(s)

	// Same effect and unchanged images stay clean across frames.
	s = build(img0, img1)
	if damage, ok := d.Diff(s); !ok || len(damage) != 0 {
		t.Fatalf("unchanged effect images: damage %v, %v", damage, ok)
	}
	d.Remember(s) // steady frame

	// Mutating Images[1] after a steady frame damages only the effect rect.
	img1.Changed()
	s = build(img0, img1)
	if damage, ok := d.Diff(s); !ok || len(damage) != 1 || !want.In(damage[0]) {
		t.Fatalf("Images[1] changed after steady frame: damage %v, %v", damage, ok)
	}
	d.Remember(s)

	// Replacing Images[0] with a new pointer damages the effect rect.
	s = build(img2, img1)
	if damage, ok := d.Diff(s); !ok || len(damage) != 1 || !want.In(damage[0]) {
		t.Fatalf("Images[0] replaced with new image: damage %v, %v", damage, ok)
	}
	d.Remember(s)

	// Replacing Images[0] with nil damages the effect rect.
	s = build(nil, img1)
	if damage, ok := d.Diff(s); !ok || len(damage) != 1 || !want.In(damage[0]) {
		t.Fatalf("Images[0] replaced with nil: damage %v, %v", damage, ok)
	}
}
