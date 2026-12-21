package ui

import (
	"image"
	"time"

	"github.com/egoist/mygo/internal/scene"
)

// Cache keeps what the element paints, with its children, in a bitmap of
// the GPU that frames draw as one image, as Flutter's RepaintBoundary and
// SwiftUI's drawingGroup do: for a still subtree that costs much to draw,
// as a card of gradients, blurred images and large shadows, under or
// around a drawing that moves. A frame redrawing where something above or
// next to it changed then draws the bitmap there, not each of its layers,
// and moving or rotating the element (Translate, Rotate, AnimatePose)
// moves the bitmap, not what it holds.
//
// The bitmap holds the element's box, and what it and those inside it
// paint around it: shadows, focus rings, and children beyond the box that
// it does not clip, as Draw callbacks paint (within the box and the
// shadows' reach), in the pixels it shows on: at the window's scale times
// the scale the element's transform draws it at (Scale, AnimatePose,
// Transition's ScaleContent), so that scaled up it is as sharp as the
// subtree laid out larger. At rest it is drawn at that scale itself, on
// whole pixels where the transform only scales and moves it; while the
// scale changes, as an animation grows it, at steps of about 9% (at or
// above the scale), drawn again only as the scale crosses one, and once
// more at the scale itself in the frame after it stops. It is drawn
// again, too, when what the subtree paints changes: built anew with other
// content, laid out at another size, at another window scale or in
// another theme, or as something inside it moves on its own
// (Painter.AnimationFrame, a pose, a transition), as then it is every
// frame. Painting the window still paints the subtree, to tell; frames
// that only paint the drawings that asked for them
// (Painter.AnimationFrame, Painter.After) do not.
//
// As in an effect's bitmap (Effect), its text is smoothed in grayscale
// where the subtree paints no opaque background under it, web views
// inside it do not show, and a subtree larger than 8192 pixels across is
// drawn as it is. A bitmap drawn larger than the window's scale is at
// most 4096 pixels across, and 8 times the window's scale: beyond, it is
// stretched as before. Turned, skewed or in perspective, the bitmap is
// resampled, and shows a little softer than the shapes it holds would.
func (e *node) Cache() *node { e.cache = keptLayer{}; return e }

// CacheVersion is like Cache, but skips repainting and scene diffing
// altogether when ver (non-zero), layer size, scale, and text atlas
// generation match the last painted layer (and nothing inside animated).
func (e *node) CacheVersion(ver uint64) *node {
	e.cache = keptLayer{ver: ver, hasVer: ver != 0}
	return e
}

// CacheOpaque is like Cache, but clears the offscreen layer to bg (when
// bg.A == 255) and paints with opaque=true so subpixel (ClearType) text
// antialiasing is preserved inside the cached texture.
func (e *node) CacheOpaque(bg Color) *node {
	e.cache = keptLayer{opaqueBG: bg}
	return e
}

// CacheOpaqueVersion combines CacheOpaque with CacheVersion.
func (e *node) CacheOpaqueVersion(ver uint64, bg Color) *node {
	e.cache = keptLayer{ver: ver, hasVer: ver != 0, opaqueBG: bg}
	return e
}

// layerKeeper renders an element's layer only when what it paints
// changed (Cache): the methods are linked into apps that use it alone.
type layerKeeper interface {
	// area returns the area of e's layer, in its own space: its box and
	// what it and those inside it paint around it.
	area(e *node) Rect
	// draw draws cv as Canvas.drawPart does, unless what fn paints is what
	// it painted last. It reports whether a cache hit skipped painting.
	draw(cv *Canvas, p *Painter, scale float32, w, h int, ox, oy float32, view Rect, fn func(cp *Painter)) bool
}

type keptLayer struct {
	ver      uint64
	hasVer   bool
	opaqueBG Color
}

func (kl keptLayer) opaqueLayer() bool { return kl.opaqueBG.A == 255 }

func (kl keptLayer) regionInfo(e *node) (uint64, uint64, bool) {
	if kl.hasVer && e != nil && e.id != 0 {
		return e.id, kl.ver, true
	}
	return 0, 0, false
}

func (kl keptLayer) area(e *node) Rect {
	box := Rect{e.x, e.y, e.w, e.h}
	if kl.opaqueBG.A == 255 {
		return box
	}
	grown := func(r Rect, m float32) Rect { return Rect{r.X - m, r.Y - m, r.W + 2*m, r.H + 2*m} }
	// As setInk: the shadows' margin, and as much again as a focus ring.
	area := grown(box, e.shadowMargin()+4)
	if e.flags&(flagClipX|flagClipY|flagScrollX|flagScrollY) != 0 {
		return area // all inside within the box
	}
	inv, ok := e.world.Inverse()
	if !ok {
		return area
	}
	var walk func(n *node, clip Rect, clipped bool)
	walk = func(n *node, clip Rect, clipped bool) {
		for ch := n.first; ch != nil; ch = ch.next {
			if ch.flags&flagInvisible != 0 || ch.hidden || ch.isInline() {
				continue
			}
			// In e's space: e's transform taken off theirs.
			m := inv.Mul(ch.world)
			r := transformRect(m, grown(Rect{ch.x, ch.y, ch.w, ch.h}, ch.shadowMargin()+4))
			if clipped {
				r = intersect(r, clip)
			}
			if r.W > 0 && r.H > 0 {
				area = union(area, r)
			}
			if ch.flags&(flagClipX|flagClipY|flagScrollX|flagScrollY) != 0 {
				cr, _ := ch.clipRect()
				c := transformRect(m, cr)
				if clipped {
					c = intersect(c, clip)
				}
				walk(ch, c, true)
			} else {
				walk(ch, clip, clipped)
			}
		}
	}
	walk(e, Rect{}, false)
	return area
}

// layerCache is what a canvas kept by Cache holds to tell whether what it
// is drawn with changed: the last scene, which differ remembers, and
// another to paint the next into.
type layerCache struct {
	spare            *scene.Scene
	differ           scene.Differ
	hasVer           bool
	ver              uint64
	builtFrame       uint64
	paintedFrame     uint64
	w, h             int
	ox, oy           float32
	view             Rect
	scale            float32
	atlasGen         uint64
	paintedTextFrame uint64
	theme            Theme
	textParams       scene.TextParams
	opaqueBG         Color
	hadAnim          bool
	painted          bool
}

// paintCanvasOpaque clears cv to opaque bg and paints fn with opaque=true so
// subpixel (ClearType) text antialiasing is preserved on offscreen layers.
// It returns the minimum text frame whose cached glyph UVs were emitted into
// the canvas.
func paintCanvasOpaque(cv *Canvas, p *Painter, scale float32, w, h int, bg Color, fn func(cp *Painter)) uint64 {
	s := cv.img.Scene
	sc := bg.scene()
	s.Reset(cv.img.W, cv.img.H, sc)
	s.Background = sc
	if w != cv.img.W || h != cv.img.H {
		s.Drawn = image.Pt(w, h)
	}
	s.Scale = scale
	parent := p.s
	s.MaskAtlas, s.ColorAtlas, s.Text = parent.MaskAtlas, parent.ColorAtlas, parent.Text
	part := Rect{W: float32(w) / scale, H: float32(h) / scale}
	var underBuf [1]opaqueBox
	underBuf[0] = opaqueBox{r: everywhere, opaque: true}
	cp := &Painter{
		rt:            p.rt,
		s:             s,
		scale:         scale,
		opacity:       1,
		clip:          part,
		theme:         p.theme,
		opaque:        true,
		under:         underBuf[:1],
		minGlyphFrame: p.rt.text.Frame(),
	}
	if s.Drawn != (image.Point{}) {
		cp.Clip(part, 0, func() { fn(cp) })
	} else {
		fn(cp)
	}
	return cp.minGlyphFrame
}

func (kl keptLayer) draw(cv *Canvas, p *Painter, scale float32, w, h int, ox, oy float32, view Rect, fn func(cp *Painter)) bool {
	c := cv.cache
	if c == nil {
		c = &layerCache{spare: &scene.Scene{}}
		cv.cache = c
	}
	atlasGen := p.rt.text.AtlasGen()
	th := *p.Theme()
	tp := p.s.Text
	verHit := kl.hasVer && c.hasVer && c.ver == kl.ver
	repaintHit := p.lifting == nil && c.builtFrame == p.rt.frame &&
		c.ox == ox && c.oy == oy && c.view == view &&
		(p.owner == nil || p.owner.childReposedFrame <= c.paintedFrame) &&
		c.paintedFrame >= p.rt.lookFrame
	if c.painted && !c.hadAnim &&
		c.w == w && c.h == h && c.scale == scale &&
		c.atlasGen == atlasGen && p.rt.text.EvictFrame() <= c.paintedTextFrame &&
		c.theme == th && c.textParams == tp &&
		c.opaqueBG == kl.opaqueBG &&
		(verHit || repaintHit) {
		if c.paintedTextFrame < p.minGlyphFrame {
			p.minGlyphFrame = c.paintedTextFrame
		}
		return true
	}
	last := cv.img.Scene
	cv.img.Scene = c.spare
	savedAnim, savedRepaint, savedAt := p.rt.animating, p.rt.repainting, p.rt.repaintAt
	savedFull, savedRate := p.rt.repaintFull, p.rt.repaintRate
	p.rt.animating, p.rt.repainting, p.rt.repaintAt = false, false, time.Time{}
	p.rt.repaintFull, p.rt.repaintRate = false, 0
	var minGlyphFrame uint64
	if kl.opaqueBG.A == 255 {
		minGlyphFrame = paintCanvasOpaque(cv, p, scale, w, h, kl.opaqueBG, fn)
	} else {
		minGlyphFrame = cv.paint(p, scale, w, h, fn)
	}
	if minGlyphFrame < p.minGlyphFrame {
		p.minGlyphFrame = minGlyphFrame
	}
	hadAnim := p.rt.animating || p.rt.repainting || !p.rt.repaintAt.IsZero() || p.rt.text.Full()
	if savedAnim {
		p.rt.animating = true
	}
	if savedRepaint {
		p.rt.repainting = true
	}
	if !savedAt.IsZero() && (p.rt.repaintAt.IsZero() || savedAt.Before(p.rt.repaintAt)) {
		p.rt.repaintAt = savedAt
	}
	if savedFull {
		p.rt.repaintFull = true
	}
	if savedRate != 0 && (p.rt.repaintRate == 0 || savedRate > p.rt.repaintRate) {
		p.rt.repaintRate = savedRate
	}
	s := cv.img.Scene
	c.spare = last
	// Kept, the scene is that of the frame all the same, whose glyphs the
	// atlases hold, for a renderer drawing the canvas anew.
	damage, known := c.differ.Diff(s)
	c.differ.Remember(s)
	if !known || len(damage) > 0 || s.Scale != last.Scale || s.Drawn != last.Drawn {
		cv.drawn(p)
	}
	c.hasVer, c.ver, c.builtFrame, c.paintedFrame = kl.hasVer, kl.ver, p.rt.frame, p.rt.paintFrames
	c.w, c.h, c.ox, c.oy, c.view, c.scale, c.atlasGen = w, h, ox, oy, view, scale, atlasGen
	c.paintedTextFrame = minGlyphFrame
	c.theme, c.textParams, c.opaqueBG, c.hadAnim, c.painted = th, tp, kl.opaqueBG, hadAnim, true
	return false
}
