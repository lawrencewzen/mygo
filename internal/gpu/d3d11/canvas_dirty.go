package d3d11

import (
	"image"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/scene"
)

// canvasDirtyState tracks frame-to-frame scene damage, pipeline keys, and any
// pending GPU scroll-shift blit for a persistent offscreen canvasTexture.
type canvasDirtyState struct {
	diff          scene.Differ
	pipelines     gpu.Pipelines
	part          gpu.Part
	held          bool
	hasScroll     bool
	scrollExposed image.Rectangle
}

func (c *canvasDirtyState) init() {
	c.diff.Reach = 2
}

func (c *canvasDirtyState) reset() {
	c.held = false
	c.hasScroll = false
	c.scrollExposed = image.Rectangle{}
	c.diff.Invalidate()
}

func (c *canvasDirtyState) release() {
	c.held = false
	c.hasScroll = false
	c.scrollExposed = image.Rectangle{}
	c.diff.Release()
}

func (c *canvasDirtyState) recordScroll(exposed image.Rectangle) {
	if exposed.Empty() {
		return
	}
	if c.hasScroll {
		c.scrollExposed = c.scrollExposed.Union(exposed)
	} else {
		c.scrollExposed = exposed
		c.hasScroll = true
	}
}

// plan decides whether a canvas redraw can be skipped, drawn partially into
// part, or must be drawn whole.
func (c *canvasDirtyState) plan(s *scene.Scene, canPartial bool) (part *gpu.Part, damage []image.Rectangle, known, skip bool) {
	if !canPartial {
		c.hasScroll = false
		c.scrollExposed = image.Rectangle{}
		return nil, nil, false, false
	}
	damage, known = c.diff.Diff(s)
	known = known && c.held
	grow := func(d []image.Rectangle) []image.Rectangle { return c.diff.AddBackdrops(s, d) }
	if c.hasScroll {
		exposed := c.scrollExposed
		c.hasScroll = false
		c.scrollExposed = image.Rectangle{}
		if c.held && c.part.Set([]image.Rectangle{exposed}, s.Width, s.Height, grow) {
			if len(c.part.Rects) == 0 {
				c.diff.Remember(s)
				return nil, nil, known, true
			}
			return &c.part, []image.Rectangle{exposed}, known, false
		}
		return nil, damage, known, false
	}
	if !known {
		return nil, nil, false, false
	}
	if len(damage) == 0 {
		return nil, nil, true, true
	}
	if c.part.Set(damage, s.Width, s.Height, grow) {
		if len(c.part.Rects) == 0 {
			c.diff.Remember(s)
			return nil, nil, true, true
		}
		return &c.part, damage, true, false
	}
	return nil, damage, true, false
}

func (c *canvasDirtyState) remember(s *scene.Scene) {
	c.diff.Remember(s)
	c.pipelines.Remember()
	c.held = true
}

// planCanvasScroll computes the source, destination, and newly exposed strip
// rectangles for a vertical scroll shift of rect (clamped to bounds) by dy
// device pixels. Positive dy scrolls content up (exposing the bottom strip);
// negative dy scrolls content down (exposing the top strip).
func planCanvasScroll(bounds, rect image.Rectangle, dy int) (src, dst, exposed image.Rectangle, ok bool) {
	r := rect.Intersect(bounds)
	if r.Empty() || dy == 0 {
		return image.Rectangle{}, image.Rectangle{}, image.Rectangle{}, false
	}
	if dy > 0 {
		if dy >= r.Dy() {
			return image.Rectangle{}, image.Rectangle{}, image.Rectangle{}, false
		}
		src = image.Rect(r.Min.X, r.Min.Y+dy, r.Max.X, r.Max.Y)
		dst = image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Max.Y-dy)
		exposed = image.Rect(r.Min.X, r.Max.Y-dy, r.Max.X, r.Max.Y)
		return src, dst, exposed, true
	}
	shift := -dy
	if shift >= r.Dy() {
		return image.Rectangle{}, image.Rectangle{}, image.Rectangle{}, false
	}
	src = image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Max.Y-shift)
	dst = image.Rect(r.Min.X, r.Min.Y+shift, r.Max.X, r.Max.Y)
	exposed = image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+shift)
	return src, dst, exposed, true
}

// rectsCoveredBy reports whether every non-empty rectangle in rects (clamped
// to w×h) is contained within one of scissors.
func rectsCoveredBy(rects []image.Rectangle, scissors []gpu.Scissor, w, h int) bool {
	frame := image.Rect(0, 0, w, h)
	for _, r := range rects {
		r = r.Intersect(frame)
		if r.Empty() {
			continue
		}
		covered := false
		for _, sc := range scissors {
			sr := image.Rect(int(sc.Left), int(sc.Top), int(sc.Right), int(sc.Bottom))
			if r.In(sr) {
				covered = true
				break
			}
		}
		if !covered {
			return false
		}
	}
	return true
}
