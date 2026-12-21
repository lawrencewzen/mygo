package ui

import "github.com/egoist/mygo/internal/scene"

// Frames that only paint again. A drawing that moves with the time
// (Painter.AnimationFrame, AnimationFrameRate, After) while nothing else
// changes has the next frame paint the elements of this one again, without
// building the view; yet painting them all again, every background, text
// run and Draw callback of the window, costs as much as what the window
// shows. So the frame painting the window keeps, for each Draw or DrawOver
// callback that asked to be painted again, the operations of the scene it
// painted and the painter as it was: a frame that only paints again runs
// those callbacks alone, as they were, and puts what they paint in the
// place of what they painted, in the last frame's scene. Anything else
// asking for such a frame (a pose moving, a drawing in a canvas or a
// layer, content changing) has the frame paint the window whole, as do the
// inspector and a drag.

// paintPart is a Draw (or, after, DrawOver) callback of element e, called
// with box, that painted the operations of the window's scene from start
// to end, with the painter as it was then, its opaque backgrounds and holes
// apart.
type paintPart struct {
	e          *node
	after      bool
	input      bool
	scrollbar  bool
	box        Rect
	start, end int
	painter    Painter
	under      []opaqueBox
	holes      []Rect
	// from and to are where it painted the frame being painted, at the
	// end of the scene's operations.
	from, to int
}

// draw calls e's Draw callback (DrawOver's when after) with box, noting
// what it painted when it asks to be painted again (paintPart).
func (p *Painter) draw(e *node, box Rect, after bool) {
	p.drawPart(e, box, after, false, false)
}

// drawInput paints e's input element, noting what it painted when its caret
// asks to be painted again (paintPart).
func (p *Painter) drawInput(e *node) {
	p.drawPart(e, Rect{}, false, true, false)
}

// drawScrollbars paints e's scroll bars, noting what they painted when a
// ScrollOnly bar animates or schedules a hold timer so repaintParts can
// update only the scroll bar without repainting the whole window.
func (p *Painter) drawScrollbars(e *node) {
	p.drawPart(e, Rect{}, false, false, true)
}

func (p *Painter) drawPart(e *node, box Rect, after, input, scrollbar bool) {
	call := func() {
		switch {
		case scrollbar:
			p.scrollbars(e)
		case input:
			e.paintInput(p)
		case after:
			e.paintAfterFn(p, box)
		default:
			e.paintFn(p, box)
		}
	}
	if p.drawing || p.s != &p.rt.scene {
		// Into a layer or a canvas, painted whole.
		call()
		return
	}
	rt := p.rt
	start, state, uses := len(p.s.Ops), *p, rt.text.TransientUses()
	// Layers of paths drawn on the CPU end where a part does, which is
	// painted again alone (pathSpill).
	sp := &rt.paths.spill
	sp.run++
	opened := sp.opened
	p.drawing, p.asked = true, false
	call()
	p.drawing = false
	sp.run++
	if p.asked {
		rt.partTransient += rt.text.TransientUses() - uses
		sp.inParts += sp.opened - opened
		rt.drawn = append(rt.drawn, paintPart{e: e, after: after, input: input, scrollbar: scrollbar, box: box, start: start, end: len(p.s.Ops), painter: state,
			under: append([]opaqueBox(nil), state.under...), holes: append([]Rect(nil), state.holes...)})
	}
}

// asks notes that the drawing painting asks to be painted again: by
// itself, as its part, from a Draw or DrawOver callback of the window's
// painting, else with the whole window.
func (p *Painter) asks() {
	if p.drawing {
		p.asked = true
	} else {
		p.rt.untracked = true
	}
}

// partsGrowth is how much more glyphs, stops, effects, colors and words a
// scene painted in parts holds than it did painted whole, past which the
// next frame paints it whole: what the parts painted before stays in them.
const partsGrowth = 4096

// sceneData returns how many glyphs, stops, effects, colors and words s
// holds.
func sceneData(s *scene.Scene) int {
	return len(s.Glyphs) + len(s.Stops) + len(s.Effects) + len(s.Wide) + len(s.Words)
}

// repaintParts paints the parts of the last frame painted again (see
// paintPart), and reports whether it could: false when the window must be
// painted whole, as when the glyph atlases, which every window shares,
// moved or forgot the glyphs the rest of the scene draws, as another
// window making room in them does, or when the rest of the scene draws
// masks drawn for its frame alone, in room of the atlas that the frames
// since drew over: painted whole again, they last.
func (rt *engine) repaintParts() bool {
	s := &rt.scene
	if rt.untracked || len(rt.drawn) == 0 || rt.insp.open || rt.drag != nil || rt.noParts ||
		sceneData(s) > 2*rt.partsBase+partsGrowth || atlasGenerations(s) != rt.atlases ||
		rt.text.EvictFrame() > rt.paintedTextFrame || rt.transient {
		return false
	}
	rt.painting = true
	defer func() { rt.painting = false }()
	rt.partPaints++
	rt.paths.spill.beginPaint()
	n := len(s.Ops)
	auxBefore := sceneData(s)
	// The canvases the last frame drew are drawn: those the parts draw
	// anew are this frame's.
	clear(s.Canvases)
	s.Canvases = s.Canvases[:0]
	for i := range rt.drawn {
		pt := &rt.drawn[i]
		rt.painter = pt.painter
		p := &rt.painter
		p.under = append(rt.under[:0], pt.under...)
		p.holes = append(rt.holes[:0], pt.holes...)
		// A part that no longer asks to be painted again stays, as what
		// it painted last stays in the scene.
		pt.from = len(s.Ops)
		p.drawing, p.asked = true, false
		rt.paths.spill.run++
		if pt.scrollbar {
			p.scrollbars(pt.e)
		} else if pt.input {
			pt.e.paintInput(p)
		} else if pt.after {
			pt.e.paintAfterFn(p, pt.box)
		} else {
			pt.e.paintFn(p, pt.box)
		}
		rt.paths.spill.run++
		p.drawing = false
		pt.to = len(s.Ops)
		rt.under, rt.holes = p.under[:0], p.holes[:0]
	}
	ops, last := rt.partOps[:0], 0
	for i := range rt.drawn {
		pt := &rt.drawn[i]
		ops = append(ops, s.Ops[last:pt.start]...)
		start := len(ops)
		ops = append(ops, s.Ops[pt.from:pt.to]...)
		last, pt.start, pt.end = pt.end, start, len(ops)
	}
	ops = append(ops, s.Ops[last:n]...)
	clear(s.Ops)
	rt.partOps, s.Ops = s.Ops[:0], ops
	if sceneData(s) != auxBefore {
		rt.compactParts(s)
	}
	rt.finishSpills()
	return true
}

// onlyScrollbarRepaint reports whether every repaint part waiting in rt.drawn
// is a scroll bar, so a no-op pointer move need not cancel the repaint loop.
func (rt *engine) onlyScrollbarRepaint() bool {
	if len(rt.drawn) == 0 {
		return false
	}
	for i := range rt.drawn {
		if !rt.drawn[i].scrollbar {
			return false
		}
	}
	return true
}

// compactParts rebuilds s's auxiliary tables (Glyphs, Stops, Effects, Wide,
// Words) from the live operations in s.Ops so that repeated repaintParts frames
// do not accumulate dead entries from replaced parts.
func (rt *engine) compactParts(s *scene.Scene) {
	glyphs := rt.partGlyphs[:0]
	stops := rt.partStops[:0]
	effects := rt.partEffects[:0]
	wide := rt.partWide[:0]
	words := rt.partWords[:0]

	var wideMap []uint16
	hasWide := len(s.Wide) > 0
	if hasWide {
		wideMap = rt.partWideMap
		if cap(wideMap) < len(s.Wide) {
			wideMap = make([]uint16, len(s.Wide))
		} else {
			wideMap = wideMap[:len(s.Wide)]
			clear(wideMap)
		}
	}
	remapWide := func(w uint16) uint16 {
		if w == 0 || int(w) > len(s.Wide) {
			return 0
		}
		if m := wideMap[w-1]; m != 0 {
			return m
		}
		wide = append(wide, s.Wide[w-1])
		m := uint16(len(wide))
		wideMap[w-1] = m
		return m
	}

	for i := range s.Ops {
		op := &s.Ops[i]
		switch op.Kind {
		case scene.OpGlyphs:
			if op.Start >= 0 && op.End > op.Start && int(op.End) <= len(s.Glyphs) {
				start := int32(len(glyphs))
				glyphs = append(glyphs, s.Glyphs[op.Start:op.End]...)
				if hasWide {
					for j := start; j < int32(len(glyphs)); j++ {
						if glyphs[j].Wide != 0 {
							glyphs[j].Wide = remapWide(glyphs[j].Wide)
						}
					}
				}
				op.Start, op.End = start, int32(len(glyphs))
			} else {
				op.Start, op.End = 0, 0
			}
		case scene.OpEffect:
			if op.Start >= 0 && int(op.Start) < len(s.Effects) {
				fx := s.Effects[op.Start]
				if fx.Glyphs[0] >= 0 && fx.Glyphs[1] > fx.Glyphs[0] && int(fx.Glyphs[1]) <= len(s.Glyphs) {
					start := int32(len(glyphs))
					glyphs = append(glyphs, s.Glyphs[fx.Glyphs[0]:fx.Glyphs[1]]...)
					if hasWide {
						for j := start; j < int32(len(glyphs)); j++ {
							if glyphs[j].Wide != 0 {
								glyphs[j].Wide = remapWide(glyphs[j].Wide)
							}
						}
					}
					fx.Glyphs = [2]int32{start, int32(len(glyphs))}
				} else {
					fx.Glyphs = [2]int32{0, 0}
				}
				if len(fx.Uniforms) > 0 {
					words = append(words, fx.Uniforms...)
				}
				if len(fx.WideUniforms) > 0 {
					words = append(words, fx.WideUniforms...)
				}
				if len(fx.Instances) > 0 {
					words = append(words, fx.Instances...)
				}
				op.Start = int32(len(effects))
				effects = append(effects, fx)
			} else {
				op.Start = 0
			}
		}
		if op.Paint.HasStops() && op.Stops[0] >= 0 && op.Stops[1] > op.Stops[0] && int(op.Stops[1]) <= len(s.Stops) {
			start := int32(len(stops))
			stops = append(stops, s.Stops[op.Stops[0]:op.Stops[1]]...)
			op.Stops = [2]int32{start, int32(len(stops))}
		} else if op.Paint.HasStops() || op.Stops != [2]int32{} {
			op.Stops = [2]int32{0, 0}
		}
		if op.Wide != 0 && hasWide {
			op.Wide = remapWide(op.Wide)
		}
	}

	at := 0
	for i := range effects {
		fx := &effects[i]
		n, w, q := len(fx.Uniforms), len(fx.WideUniforms), len(fx.Instances)
		if n > 0 {
			fx.Uniforms = words[at : at+n : at+n]
		} else if fx.Uniforms != nil {
			fx.Uniforms = words[at:at:at]
		}
		if w > 0 {
			fx.WideUniforms = words[at+n : at+n+w : at+n+w]
		} else if fx.WideUniforms != nil {
			fx.WideUniforms = words[at+n : at+n : at+n]
		}
		if q > 0 {
			fx.Instances = words[at+n+w : at+n+w+q : at+n+w+q]
		} else if fx.Instances != nil {
			fx.Instances = words[at+n+w : at+n+w : at+n+w]
		}
		at += n + w + q
	}

	if len(wide) == 0 && len(effects) > 0 {
		hasWideUniforms := false
		for i := range effects {
			if len(effects[i].WideUniforms) > 0 {
				hasWideUniforms = true
				break
			}
		}
		if hasWide {
			wide = append(wide, s.Wide[0])
		} else if hasWideUniforms {
			wide = append(wide, scene.WideColors{})
		}
	}

	clear(s.Effects)
	rt.partGlyphs, s.Glyphs = s.Glyphs[:0], glyphs
	rt.partStops, s.Stops = s.Stops[:0], stops
	rt.partEffects, s.Effects = s.Effects[:0], effects
	rt.partWide, s.Wide = s.Wide[:0], wide
	rt.partWords, s.Words = s.Words[:0], words
	if hasWide {
		rt.partWideMap = wideMap[:0]
	}
}
