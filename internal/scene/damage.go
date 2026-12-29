package scene

import (
	"image"
	"math"
	"slices"
)

// A Differ finds where the successive scenes of a window differ, so that a
// renderer redraws only there: a blinking caret, a ticking clock or a
// button under the pointer redraws only itself.
//
// It compares the operations of two scenes from both ends, so a change in
// the middle of the display list damages the boxes of the operations that
// changed, clipped as they draw, where they drew before and where they
// draw now. Glyphs whose pixels changed in an atlas, and images whose
// pixels changed, count as changed.
type Differ struct {
	// Reach is how far, in pixels, a renderer draws beyond the geometry of
	// an operation: its antialiased edge, a pixel for the CPU's. Three more
	// are added under a transform, whose quads the GPU's renderers grow by
	// a pixel or two.
	Reach float32
	// Wide compares the colors outside the sRGB gamut (Scene.Wide) too, for
	// a renderer that draws them; others draw their nearest sRGB colors,
	// which the operations hold.
	Wide bool

	// valid tells that the last scene, of w×h pixels, is remembered to
	// compare the next with.
	valid   bool
	w, h    int
	clear   Color
	text    TextParams
	ops     []Op
	glyphs  []Glyph
	stops   []Stop
	effects []EffectOp
	wide    []WideColors
	words   []uint32
	// bounds is where each operation of the last scene drew, next where
	// those of the scene Diff was given draw; versions has the versions of
	// the last scene's images.
	bounds, next []image.Rectangle
	// encloses and encloses2 tell, for each clip of the last scene and of
	// the one Diff was given, that it holds an op drawn under a transform
	// that does more than move it, or a clip reaching into rounded corners
	// (see opBounds).
	encloses, encloses2 []bool
	pushes              []int
	corners             ClipCorners
	versions            []uint64
	effectImageVersions [][4]uint64
	mask, color         atlasMark
	damage              []image.Rectangle
	clips               []image.Rectangle
	// pre and suf are how many ops the scenes Diff compared last share at
	// their starts and ends, n and m how many each has (see Match).
	pre, suf, n, m int
	diffed         bool
	// hasRegions/hasRegions2 report whether the last/current scene contains
	// balanced OpBeginRegion/OpEndRegion markers. regionMatch is true when
	// Match should consult matches instead of pre/suf.
	hasRegions, hasRegions2 bool
	regionMatch             bool
	matches                 []int
	regionsPrev, regionsCur []regionSpan
}

// maxRects is the maximum number of disjoint damage rectangles kept before
// merging the pair whose union adds the fewest pixels.
const maxRects = 32

type regionSpan struct {
	id    uint64
	rev   uint64
	start int // index of OpBeginRegion
	end   int // index of OpEndRegion (inclusive)
}

// atlasMark is the state of an atlas a scene drew from.
type atlasMark struct {
	atlas        *Atlas
	gen, version uint64
}

// changes returns the rectangles of a that changed since the mark, or
// false when everything may have.
func (m *atlasMark) changes(a *Atlas) ([]image.Rectangle, bool) {
	if a == nil || m.atlas == nil {
		return nil, a == m.atlas
	}
	if a != m.atlas {
		return nil, false
	}
	rects, full := a.Changes(m.gen, m.version)
	return rects, !full
}

func (m *atlasMark) set(a *Atlas) {
	m.atlas = a
	if a != nil {
		m.gen, m.version = a.Generation(), a.Version()
	}
}

// Invalidate makes the next Diff find that everything changed.
func (d *Differ) Invalidate() { d.valid, d.diffed = false, false }

// Diff compares s with the last scene Remember kept, and returns the
// rectangles where they differ, at most maxRects, apart from each other, or
// false when everything may have: none is kept, s is of another size, or
// starts with another color, or its atlases were reset. It finds where
// each operation of s draws as it goes (Bounds). The rectangles are valid
// until the next Diff.
//
// When both scenes contain balanced OpBeginRegion/OpEndRegion markers,
// matching regions are diffed independently so concurrent changes in
// non-adjacent regions never swallow unchanged regions between them.
func (d *Differ) Diff(s *Scene) ([]image.Rectangle, bool) {
	d.diffed = false
	d.regionMatch = false
	d.next = d.opBounds(s, d.next[:0])
	d.pre, d.suf, d.n, d.m = 0, 0, 0, len(s.Ops)
	d.regionsCur, d.hasRegions2 = parseTopRegions(s.Ops, 0, len(s.Ops), d.regionsCur[:0])
	if !d.valid || s.Width != d.w || s.Height != d.h || s.Clear != d.clear || s.Text != d.text {
		return nil, false
	}
	maskRects, ok := d.mask.changes(s.MaskAtlas)
	if !ok {
		return nil, false
	}
	colorRects, ok := d.color.changes(s.ColorAtlas)
	if !ok {
		return nil, false
	}
	same := func(i, j int) bool { return d.same(i, s, j, maskRects, colorRects) }
	n, m := len(d.ops), len(s.Ops)
	d.damage = d.damage[:0]
	frameArea := s.Width * s.Height
	if d.hasRegions && d.hasRegions2 && (len(d.regionsPrev) > 0 || len(d.regionsCur) > 0) {
		if cap(d.matches) < m {
			d.matches = make([]int, m)
		} else {
			d.matches = d.matches[:m]
		}
		for j := range d.matches {
			d.matches[j] = -1
		}
		allMatch, overflow := d.diffRegionRange(0, n, 0, m, d.regionsPrev, d.regionsCur, s, same, frameArea, 0)
		d.n, d.m = n, m
		d.diffed = true
		d.regionMatch = true
		if overflow {
			return nil, false
		}
		if allMatch && n == m && len(d.damage) == 0 {
			d.pre = n
		}
		return d.damage, true
	}
	pre := 0
	for pre < n && pre < m && same(pre, pre) {
		pre++
	}
	suf := 0
	for suf < n-pre && suf < m-pre && same(n-1-suf, m-1-suf) {
		suf++
	}
	d.pre, d.suf, d.n, d.m = pre, suf, n, m
	d.diffed = true
	if n == m {
		many := n-pre-suf > 64
		for k := pre; k < n-suf; k++ {
			if !same(k, k) {
				d.damage = addRect(d.damage, d.bounds[k])
				d.damage = addRect(d.damage, d.next[k])
				if many && frameArea > 0 && damagePixels(d.damage)*2 >= frameArea {
					return nil, false
				}
			}
		}
	} else {
		many := (n-pre-suf)+(m-pre-suf) > 64
		for i := pre; i < n-suf; i++ {
			d.damage = addRect(d.damage, d.bounds[i])
			if many && frameArea > 0 && damagePixels(d.damage)*2 >= frameArea {
				return nil, false
			}
		}
		for j := pre; j < m-suf; j++ {
			d.damage = addRect(d.damage, d.next[j])
			if many && frameArea > 0 && damagePixels(d.damage)*2 >= frameArea {
				return nil, false
			}
		}
	}
	return d.damage, true
}

// parseTopRegions extracts balanced top-level OpBeginRegion..OpEndRegion spans
// inside ops[start:end]. It returns ok=false if markers are unbalanced.
func parseTopRegions(ops []Op, start, end int, out []regionSpan) ([]regionSpan, bool) {
	depth := 0
	var cur regionSpan
	for i := start; i < end; i++ {
		op := &ops[i]
		switch op.Kind {
		case OpBeginRegion:
			if depth == 0 {
				cur = regionSpan{id: op.RegionID, rev: op.RegionRev, start: i}
			}
			depth++
		case OpEndRegion:
			if depth == 0 {
				return out, false
			}
			depth--
			if depth == 0 {
				cur.end = i
				out = append(out, cur)
			}
		}
	}
	if depth != 0 {
		return out, false
	}
	return out, true
}

// diffRegionRange compares prevOps[pStart:pEnd] against curOps[cStart:cEnd],
// matching child regions by RegionID so non-adjacent region changes stay
// isolated. It returns allIdentical (true when op indices and contents match
// 1:1) and overflow (true when damage exceeded half the frame area).
func (d *Differ) diffRegionRange(pStart, pEnd, cStart, cEnd int, pRegs, cRegs []regionSpan, s *Scene, same func(i, j int) bool, frameArea, depth int) (allIdentical, overflow bool) {
	if len(pRegs) == 0 && len(cRegs) == 0 || depth >= 8 {
		return d.diffFlatRange(pStart, pEnd, cStart, cEnd, same, frameArea)
	}
	allIdentical = (pEnd-pStart == cEnd-cStart)
	// Fast path: match top-level region sequence 1:1 when counts and IDs align.
	sameSeq := len(pRegs) == len(cRegs)
	if sameSeq {
		for k := range pRegs {
			if pRegs[k].id != cRegs[k].id {
				sameSeq = false
				break
			}
		}
	}
	if sameSeq {
		pPos, cPos := pStart, cStart
		for k := range pRegs {
			pr, cr := pRegs[k], cRegs[k]
			// Gap before this region.
			if pPos < pr.start || cPos < cr.start {
				eq, ov := d.diffFlatRange(pPos, pr.start, cPos, cr.start, same, frameArea)
				allIdentical = allIdentical && eq
				if ov {
					return false, true
				}
			}
			// Region markers themselves draw nothing; record their match.
			if cr.start < len(d.matches) {
				d.matches[cr.start] = pr.start
			}
			if cr.end < len(d.matches) {
				d.matches[cr.end] = pr.end
			}
			if d.ops[pr.start].RegionRev != s.Ops[cr.start].RegionRev {
				allIdentical = false
			}
			var subP, subC []regionSpan
			var okP, okC bool
			if depth < 7 {
				subP, okP = parseTopRegions(d.ops, pr.start+1, pr.end, nil)
				subC, okC = parseTopRegions(s.Ops, cr.start+1, cr.end, nil)
			}
			var eq, ov bool
			if okP && okC && (len(subP) > 0 || len(subC) > 0) {
				eq, ov = d.diffRegionRange(pr.start+1, pr.end, cr.start+1, cr.end, subP, subC, s, same, frameArea, depth+1)
			} else {
				eq, ov = d.diffFlatRange(pr.start+1, pr.end, cr.start+1, cr.end, same, frameArea)
			}
			allIdentical = allIdentical && eq && (pr.start == cr.start && pr.end == cr.end)
			if ov {
				return false, true
			}
			pPos, cPos = pr.end+1, cr.end+1
		}
		// Trailing gap after the last region.
		if pPos < pEnd || cPos < cEnd {
			eq, ov := d.diffFlatRange(pPos, pEnd, cPos, cEnd, same, frameArea)
			allIdentical = allIdentical && eq
			if ov {
				return false, true
			}
		}
		return allIdentical, false
	}

	// General path: regions were added, removed, or reordered. Match by ID.
	allIdentical = false
	used := make([]bool, len(pRegs))
	pByID := make(map[uint64]int, len(pRegs))
	for i, pr := range pRegs {
		if _, exists := pByID[pr.id]; !exists {
			pByID[pr.id] = i
		}
	}
	damageRange := func(bounds []image.Rectangle, start, end int) bool {
		many := end-start > 64
		for idx := start; idx < end; idx++ {
			d.damage = addRect(d.damage, bounds[idx])
			if many && frameArea > 0 && damagePixels(d.damage)*2 >= frameArea {
				return true
			}
		}
		return false
	}
	// Damage gap ops outside regions conservatively when region lists changed.
	pPos := pStart
	for _, pr := range pRegs {
		if damageRange(d.bounds, pPos, pr.start) {
			return false, true
		}
		pPos = pr.end + 1
	}
	if damageRange(d.bounds, pPos, pEnd) {
		return false, true
	}
	cPos := cStart
	maxPrevIdx := -1
	for _, cr := range cRegs {
		if damageRange(d.next, cPos, cr.start) {
			return false, true
		}
		cPos = cr.end + 1
		pi, ok := pByID[cr.id]
		if !ok || used[pi] {
			if damageRange(d.next, cr.start+1, cr.end) {
				return false, true
			}
			continue
		}
		used[pi] = true
		pr := pRegs[pi]
		if cr.start < len(d.matches) {
			d.matches[cr.start] = pr.start
		}
		if cr.end < len(d.matches) {
			d.matches[cr.end] = pr.end
		}
		if pi < maxPrevIdx {
			// Region order inverted (Z-order change): damage both old and new
			// bounds so overlapping pixels are guaranteed to redraw.
			if damageRange(d.bounds, pr.start+1, pr.end) || damageRange(d.next, cr.start+1, cr.end) {
				return false, true
			}
			continue
		}
		maxPrevIdx = pi
		_, ov := d.diffFlatRange(pr.start+1, pr.end, cr.start+1, cr.end, same, frameArea)
		if ov {
			return false, true
		}
	}
	if damageRange(d.next, cPos, cEnd) {
		return false, true
	}
	for i, pr := range pRegs {
		if !used[i] {
			if damageRange(d.bounds, pr.start+1, pr.end) {
				return false, true
			}
		}
	}
	return false, false
}

// diffFlatRange runs a prefix/suffix diff within prevOps[pStart:pEnd] and
// curOps[cStart:cEnd], recording matches in d.matches and adding changed
// bounds to d.damage.
func (d *Differ) diffFlatRange(pStart, pEnd, cStart, cEnd int, same func(i, j int) bool, frameArea int) (allIdentical, overflow bool) {
	pn, cm := pEnd-pStart, cEnd-cStart
	pre := 0
	for pre < pn && pre < cm && same(pStart+pre, cStart+pre) {
		d.matches[cStart+pre] = pStart + pre
		pre++
	}
	suf := 0
	for suf < pn-pre && suf < cm-pre && same(pEnd-1-suf, cEnd-1-suf) {
		d.matches[cEnd-1-suf] = pEnd - 1 - suf
		suf++
	}
	if pn == cm {
		if pre == pn {
			return pStart == cStart, false
		}
		many := pn-pre-suf > 64
		for k := pre; k < pn-suf; k++ {
			pi, cj := pStart+k, cStart+k
			d.matches[cj] = pi
			if !same(pi, cj) {
				d.damage = addRect(d.damage, d.bounds[pi])
				d.damage = addRect(d.damage, d.next[cj])
				if many && frameArea > 0 && damagePixels(d.damage)*2 >= frameArea {
					return false, true
				}
			}
		}
		return false, false
	}
	many := (pn-pre-suf)+(cm-pre-suf) > 64
	for i := pStart + pre; i < pEnd-suf; i++ {
		d.damage = addRect(d.damage, d.bounds[i])
		if many && frameArea > 0 && damagePixels(d.damage)*2 >= frameArea {
			return false, true
		}
	}
	for j := cStart + pre; j < cEnd-suf; j++ {
		d.damage = addRect(d.damage, d.next[j])
		if many && frameArea > 0 && damagePixels(d.damage)*2 >= frameArea {
			return false, true
		}
	}
	return false, false
}

func damagePixels(rs []image.Rectangle) int {
	n := 0
	for _, r := range rs {
		if r.Max.X > r.Min.X && r.Max.Y > r.Min.Y {
			n += (r.Max.X - r.Min.X) * (r.Max.Y - r.Min.Y)
		}
	}
	return n
}

// Match returns the op of the last scene that op j of the scene Diff was
// given last stands for, and false for none: the rest of the ops in the
// same place, when the scenes have as many, that Diff found the same, and
// those it compared as changed, whose places are in the damage already.
// A renderer drawing an op that Match finds differently from the last
// frame (with another pipeline, say) damages its bounds.
func (d *Differ) Match(j int) (int, bool) {
	if d.regionMatch {
		if j >= 0 && j < len(d.matches) && d.matches[j] >= 0 {
			return d.matches[j], true
		}
		return 0, false
	}
	switch {
	case j < d.pre:
		return j, true
	case j >= d.m-d.suf && j < d.m:
		return j - d.m + d.n, true
	case d.n == d.m && j < d.m:
		return j, true
	}
	return 0, false
}

// Bounds returns where each operation of the scene Diff was given last
// draws, within the clips around it.
func (d *Differ) Bounds() []image.Rectangle { return d.next }

// AddBackdrops adds to damage, rectangles to redraw in s after Diff, the
// effects of s that read their backdrops it meets, with those backdrops,
// and returns it: an effect reads its backdrop after drawing the
// operations before it within the area drawn, which must hold all of it
// for the backdrop to hold none of what the frame drew before. So the
// damage becomes rectangles apart from each other.
func (d *Differ) AddBackdrops(s *Scene, damage []image.Rectangle) []image.Rectangle {
	if len(s.Effects) == 0 || len(damage) == 0 {
		return damage
	}
	for changed := true; changed; {
		changed = false
		for i := range s.Ops {
			op := &s.Ops[i]
			if op.Kind != OpEffect || int(op.Start) >= len(s.Effects) || d.next[i].Empty() {
				continue
			}
			fx := &s.Effects[op.Start]
			if fx.Effect == nil || !fx.Effect.Backdrop {
				continue
			}
			need := s.BackdropOf(op.Transform.Bounds(op.Rect), fx.Blur, s.Width, s.Height).Area.Union(d.next[i])
			for _, r := range damage {
				if r.Overlaps(need) && !need.In(r) {
					damage = addRect(damage, need)
					changed = true
					break
				}
			}
		}
		// Rectangles that overlap become one.
		for i := 0; i < len(damage); i++ {
			for j := i + 1; j < len(damage); j++ {
				if damage[i].Overlaps(damage[j]) {
					damage[i] = damage[i].Union(damage[j])
					damage = append(damage[:j], damage[j+1:]...)
					changed = true
					j = i
				}
			}
		}
	}
	return damage
}

// same reports whether operation i of the last scene draws what operation
// j of s does.
func (d *Differ) same(i int, s *Scene, j int, maskRects, colorRects []image.Rectangle) bool {
	if d.bounds[i] != d.next[j] {
		return false
	}
	a, b := d.ops[i], s.Ops[j]
	// Glyphs and effects are compared by what Start and End point at.
	sa, sb := a.Start, b.Start
	ga, gb := d.glyphs[:0], s.Glyphs[:0]
	if a.Kind == OpGlyphs && b.Kind == OpGlyphs {
		ga, gb = d.glyphs[a.Start:a.End], s.Glyphs[b.Start:b.End]
	} else if a.Kind == OpEffect && b.Kind == OpEffect && int(sa) < len(d.effects) && int(sb) < len(s.Effects) {
		// A shader's effect filling mask glyphs.
		x, y := d.effects[sa].Glyphs, s.Effects[sb].Glyphs
		ga, gb = d.glyphs[x[0]:x[1]], s.Glyphs[y[0]:y[1]]
	}
	a.Start, a.End, b.Start, b.End = 0, 0, 0, 0
	if a.Kind == OpPushClip && d.encloses[i] != d.encloses2[j] {
		return false
	}
	// Gradients' stops are compared by what Stops point at.
	if !sameStops(d.stops, a.Stops, s.Stops, b.Stops) {
		return false
	}
	a.Stops, b.Stops = [2]int32{}, [2]int32{}
	// The colors outside the sRGB gamut are compared by what Wide points
	// at in each scene's own table.
	wa, wb := a.Wide, b.Wide
	a.Wide, b.Wide = 0, 0
	if a != b || !d.sameWide(wa, s, wb) {
		return false
	}
	if !d.sameGlyphs(ga, s, gb, maskRects, colorRects) {
		return false
	}
	switch b.Kind {
	case OpImage, OpPushClip:
		// A clip's image masks it.
		if b.Image != nil && b.Image.Version() != d.versions[i] {
			return false
		}
	case OpEffect:
		if int(sa) >= len(d.effects) || int(sb) >= len(s.Effects) || !d.effects[sa].Same(&s.Effects[sb]) {
			return false
		}
		if int(sa) >= len(d.effectImageVersions) {
			return false
		}
		for k, img := range s.Effects[sb].Images {
			if img != nil && img.Version() != d.effectImageVersions[sa][k] {
				return false
			}
		}
	}
	return true
}

// sameWide reports whether the colors outside the sRGB gamut that wa
// points at in the last scene are those wb does in s, when they are drawn.
func (d *Differ) sameWide(wa uint16, s *Scene, wb uint16) bool {
	if !d.Wide || wa == 0 && wb == 0 {
		return true
	}
	if wa == 0 || wb == 0 || int(wa) > len(d.wide) || int(wb) > len(s.Wide) {
		return false
	}
	return d.wide[wa-1] == s.Wide[wb-1]
}

// sameStops reports whether stops sa[a[0]:a[1]] of the last scene are
// those sb[b[0]:b[1]] of the new one.
func sameStops(sa []Stop, a [2]int32, sb []Stop, b [2]int32) bool {
	if a[1]-a[0] != b[1]-b[0] {
		return false
	}
	if a[1] <= a[0] {
		return true
	}
	if int(a[1]) > len(sa) || int(b[1]) > len(sb) || a[0] < 0 || b[0] < 0 {
		return false
	}
	for i := range a[1] - a[0] {
		if sa[a[0]+i] != sb[b[0]+i] {
			return false
		}
	}
	return true
}

// sameGlyphs reports whether glyphs ga of the last scene draw what gb of
// s do, none of them in an area of the atlases that changed.
func (d *Differ) sameGlyphs(ga []Glyph, s *Scene, gb []Glyph, maskRects, colorRects []image.Rectangle) bool {
	if len(ga) != len(gb) {
		return false
	}
	noAtlasChanges := len(maskRects) == 0 && len(colorRects) == 0
	if noAtlasChanges && !d.Wide {
		if slices.Equal(ga, gb) {
			return true
		}
		if len(s.Wide) == 0 && len(d.wide) == 0 {
			return false
		}
	}
	for k := range gb {
		g := &gb[k]
		if x := ga[k]; x != *g {
			wa := x.Wide
			x.Wide = g.Wide
			if x != *g || !d.sameWide(wa, s, g.Wide) {
				return false
			}
		} else if d.Wide && g.Wide != 0 && !d.sameWide(g.Wide, s, g.Wide) {
			return false
		}
		if noAtlasChanges {
			continue
		}
		rects := maskRects
		if g.Colored || g.Subpixel {
			rects = colorRects
		}
		at := image.Rect(int(g.U), int(g.V), int(g.U)+int(g.UW), int(g.V)+int(g.VH))
		for _, c := range rects {
			if c.Overlaps(at) {
				return false
			}
		}
	}
	return true
}

// addRect adds a rectangle to damage, merged with one it touches. Past
// maxRects, it merges the two rectangles whose union grows by the fewest
// pixels rather than collapsing all rectangles into one bounding box.
func addRect(damage []image.Rectangle, b image.Rectangle) []image.Rectangle {
	if b.Empty() {
		return damage
	}
	for i := 0; i < len(damage); {
		if damage[i].Inset(-8).Overlaps(b) {
			b = b.Union(damage[i])
			damage = slices.Delete(damage, i, i+1)
			i = 0
			continue
		}
		i++
	}
	damage = append(damage, b)
	if len(damage) <= maxRects {
		return damage
	}
	bi, bj, best := 0, 1, -1
	for i := range damage {
		for j := i + 1; j < len(damage); j++ {
			u := damage[i].Union(damage[j])
			grows := u.Dx()*u.Dy() - damage[i].Dx()*damage[i].Dy() - damage[j].Dx()*damage[j].Dy()
			if best < 0 || grows < best {
				bi, bj, best = i, j, grows
			}
		}
	}
	u := damage[bi].Union(damage[bj])
	damage = slices.Delete(damage, bj, bj+1)
	damage = slices.Delete(damage, bi, bi+1)
	return addRect(damage, u)
}

// opBounds appends where each operation of s draws, within the clips
// around it.
func (d *Differ) opBounds(s *Scene, out []image.Rectangle) []image.Rectangle {
	clip := image.Rect(0, 0, s.Width, s.Height)
	d.clips, d.pushes = d.clips[:0], d.pushes[:0]
	d.corners.Reset()
	if cap(d.encloses2) < len(s.Ops) {
		d.encloses2 = make([]bool, len(s.Ops))
	} else {
		d.encloses2 = d.encloses2[:len(s.Ops)]
		clear(d.encloses2)
	}
	reach := func(m Affine) float32 {
		if m.Set {
			return d.Reach + 3
		}
		return d.Reach
	}
	for i := range s.Ops {
		op := &s.Ops[i]
		var b image.Rectangle
		corners := false
		switch op.Kind {
		case OpFill, OpImage, OpEffect, OpHole:
			b = outset(op.Transform.Bounds(op.Rect), reach(op.Transform))
		case OpShadow:
			if op.Inset {
				b = outset(op.Transform.Bounds(op.Cast), reach(op.Transform))
			} else {
				e := 1.5*op.Blur + 1
				box := Rect{X: op.Rect.X - e, Y: op.Rect.Y - e, W: op.Rect.W + 2*e, H: op.Rect.H + 2*e}
				b = outset(op.Transform.Bounds(box), reach(op.Transform))
			}
		case OpGlyphs:
			// The glyphs without transforms of their own as one box, which
			// the op's transform maps, the others each.
			x0, y0, x1, y1 := float32(math.MaxFloat32), float32(math.MaxFloat32), float32(-math.MaxFloat32), float32(-math.MaxFloat32)
			for _, g := range s.Glyphs[op.Start:op.End] {
				// The GPU's renderers draw the bitmap's own size, at a
				// whole pixel.
				w, h := max(g.W, float32(g.UW)), max(g.H, float32(g.VH))
				if !g.Transform.Set {
					x0, y0, x1, y1 = min(x0, g.X), min(y0, g.Y), max(x1, g.X+w), max(y1, g.Y+h)
					continue
				}
				m := op.Transform.Mul(g.Transform)
				b = b.Union(outset(m.Bounds(Rect{X: g.X, Y: g.Y, W: w, H: h}), reach(m)))
			}
			switch {
			case x0 > x1:
			case op.Transform.Set:
				b = b.Union(outset(op.Transform.Bounds(Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}), reach(op.Transform)))
			default:
				b = b.Union(outsetEdges(x0, y0, x1, y1, d.Reach))
			}
		case OpPushClip:
			// A clip that changes changes everything it cuts.
			b = outset(op.Transform.Bounds(op.Rect), reach(op.Transform))
			d.clips = append(d.clips, clip)
			d.pushes = append(d.pushes, i)
			clip = clip.Intersect(b)
			corners = d.corners.Push(op) >= 0
		case OpPopClip:
			if len(d.clips) > 0 {
				clip = d.clips[len(d.clips)-1]
				d.clips = d.clips[:len(d.clips)-1]
				d.pushes = d.pushes[:len(d.pushes)-1]
				d.corners.Pop()
			}
		}
		// The GPU's renderers cut what a clip holds with a mask once an op
		// in it is drawn under a transform that does more than move it
		// (Reshaped), and in the shader otherwise, which differ at its
		// edge by a unit in the last place: a clip that starts or stops
		// holding one changes all it cuts. A clip pushed under such a
		// transform is one for the clips around it, not for itself, which
		// it was pushed onto already (as gpu.Builder.markEnclosing has it).
		// So does a clip that starts or stops holding one that reaches
		// into its rounded corners, or those of a clip it is in
		// (ClipCorners).
		if corners || op.Kind != OpPopClip && Reshaped(s, op) {
			j := len(d.pushes) - 1
			if op.Kind == OpPushClip {
				j--
			}
			for ; j >= 0 && !d.encloses2[d.pushes[j]]; j-- {
				d.encloses2[d.pushes[j]] = true
			}
		}
		out = append(out, b.Intersect(clip))
	}
	return out
}

// outsetEdges returns the pixels the box from x0, y0 to x1, y1 grown by d
// touches.
func outsetEdges(x0, y0, x1, y1, d float32) image.Rectangle {
	return image.Rect(int(math.Floor(float64(x0-d))), int(math.Floor(float64(y0-d))),
		int(math.Ceil(float64(x1+d))), int(math.Ceil(float64(y1+d))))
}

func outset(rc Rect, d float32) image.Rectangle {
	return image.Rect(int(math.Floor(float64(rc.X-d))), int(math.Floor(float64(rc.Y-d))),
		int(math.Ceil(float64(rc.X+rc.W+d))), int(math.Ceil(float64(rc.Y+rc.H+d))))
}

// Remember keeps what Diff needs of s, which Diff was given last, to
// compare the next scene with.
func (d *Differ) Remember(s *Scene) {
	steady := d.diffed && d.valid && s.Width == d.w && s.Height == d.h &&
		s.Clear == d.clear && s.Text == d.text && len(s.Ops) == len(d.ops) && d.pre == len(s.Ops)
	preCopy := 0
	if d.diffed && d.valid && s.Width == d.w && s.Height == d.h &&
		s.Clear == d.clear && s.Text == d.text && len(s.Ops) == len(d.ops) && d.pre > 0 {
		preCopy = d.pre
	}
	d.diffed = false
	d.valid = true
	d.w, d.h = s.Width, s.Height
	d.clear, d.text = s.Clear, s.Text
	if !steady {
		if len(d.ops) > len(s.Ops) {
			clear(d.ops[len(s.Ops):])
		}
		d.ops = append(d.ops[:0], s.Ops...)
		d.glyphs = append(d.glyphs[:0], s.Glyphs...)
		d.stops = append(d.stops[:0], s.Stops...)
		d.wide = d.wide[:0]
		if d.Wide {
			d.wide = append(d.wide, s.Wide...)
		}
		if len(d.effects) > len(s.Effects) {
			clear(d.effects[len(s.Effects):])
		}
		d.effects = append(d.effects[:0], s.Effects...)
		// The uniforms' and the quads' words, which the scene reuses next
		// frame (Words), kept apart.
		d.words = d.words[:0]
		for i := range d.effects {
			d.words = append(d.words, d.effects[i].Uniforms...)
			d.words = append(d.words, d.effects[i].WideUniforms...)
			d.words = append(d.words, d.effects[i].Instances...)
		}
		at := 0
		for i := range d.effects {
			fx := &d.effects[i]
			n, w, q := len(fx.Uniforms), len(fx.WideUniforms), len(fx.Instances)
			fx.Uniforms = d.words[at : at+n : at+n]
			if fx.WideUniforms != nil {
				fx.WideUniforms = d.words[at+n : at+n+w : at+n+w]
			}
			if fx.Instances != nil {
				fx.Instances = d.words[at+n+w : at+n+w+q : at+n+w+q]
			}
			at += n + w + q
		}
		if cap(d.effectImageVersions) < len(d.effects) {
			d.effectImageVersions = make([][4]uint64, len(d.effects))
		} else {
			d.effectImageVersions = d.effectImageVersions[:len(d.effects)]
		}
		for i := range d.effects {
			var v [4]uint64
			for k, img := range d.effects[i].Images {
				if img != nil {
					v[k] = img.Version()
				}
			}
			d.effectImageVersions[i] = v
		}
		if preCopy > 0 {
			for i := preCopy; i < len(s.Ops); i++ {
				v := uint64(0)
				if img := s.Ops[i].Image; img != nil {
					v = img.Version()
				}
				d.versions[i] = v
			}
		} else {
			d.versions = d.versions[:0]
			for i := range s.Ops {
				v := uint64(0)
				if img := s.Ops[i].Image; img != nil {
					v = img.Version()
				}
				d.versions = append(d.versions, v)
			}
		}
	}
	d.bounds, d.next = d.next, d.bounds
	d.encloses, d.encloses2 = d.encloses2, d.encloses
	d.regionsPrev, d.regionsCur = d.regionsCur, d.regionsPrev
	d.hasRegions = d.hasRegions2
	d.mask.set(s.MaskAtlas)
	d.color.set(s.ColorAtlas)
}

// Release forgets the last scene and lets go of what it kept.
func (d *Differ) Release() {
	reach, wide := d.Reach, d.Wide
	*d = Differ{Reach: reach, Wide: wide}
}
