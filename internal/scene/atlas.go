package scene

import (
	"cmp"
	"image"
	"slices"
)

// MaxAtlasSize is the largest width and height an Atlas grows to.
const MaxAtlasSize = 4096

// Atlas packs small bitmaps, such as rasterized glyphs, into one larger
// bitmap that renderers keep as a texture. It records which rectangles
// changed so that renderers upload only those. Main thread only.
//
// Lasting bitmaps fill shelves down from the top. Bitmaps a single frame
// draws, such as the masks of animated shapes, fill shelves up from the
// bottom, and ResetTransient frees them all at once, so that they never
// crowd out the lasting ones.
type Atlas struct {
	// BPP is the number of bytes per pixel: 1 for coverage masks, 4 for
	// premultiplied RGBA.
	BPP int
	// W and H are the size in pixels; Pix holds rows of W*BPP bytes.
	W, H int
	Pix  []byte

	gen     uint64
	version uint64
	log     []atlasChange
	// Lasting shelves span rows [0, bottom), transient ones [top, H).
	shelves, transient []shelf
	bottom, top        int
	// freeBuckets holds recycled lasting slots (padded w+1 by h+1) bucketed
	// by rounded height for fast in-place reuse without moving existing
	// allocations or bumping gen. pendingFree holds slots freed during the
	// last two frames so GPU work referencing them finishes before reuse.
	freeBuckets map[int][]freeSlot
	freeCount   int
	pendingFree [2][]freeSlot
	// repackBuf is reused across Repack calls to avoid per-glyph heap allocs.
	repackBuf []byte
}

// maxAtlasFreeSlots caps retained recycled slots to bound memory and scan cost.
const maxAtlasFreeSlots = 4096

func freeBucket(h int) int { return (h + 3) / 4 }

type atlasChange struct {
	version uint64
	r       image.Rectangle
}

type shelf struct{ y, h, x int }

type freeSlot struct{ x, y, w, h int }

// atlasLog is how many changes an atlas remembers; a renderer further
// behind uploads the whole atlas.
const atlasLog = 512

// NewAtlas returns an empty w×h atlas of bpp bytes per pixel.
func NewAtlas(bpp, w, h int) *Atlas {
	return &Atlas{BPP: bpp, W: w, H: h, Pix: make([]byte, w*h*bpp), gen: 1, top: h}
}

// Generation changes when the atlas is resized, reset or repacked, which
// makes renderers create a new texture and upload all of it.
func (a *Atlas) Generation() uint64 { return a.gen }

// Version increases with every change.
func (a *Atlas) Version() uint64 { return a.version }

// Changes returns the rectangles changed since version, or full when the
// renderer, which last uploaded version of generation gen, must upload
// everything.
func (a *Atlas) Changes(gen, version uint64) (rects []image.Rectangle, full bool) {
	if gen != a.gen {
		return nil, true
	}
	if version == a.version {
		return nil, false
	}
	if len(a.log) == 0 || a.log[0].version > version+1 {
		return nil, true
	}
	var union image.Rectangle
	for _, c := range a.log {
		if c.version > version {
			rects = append(rects, c.r)
			union = union.Union(c.r)
		}
	}
	// Many small uploads cost more than one larger one.
	if len(rects) > 32 {
		return []image.Rectangle{union}, false
	}
	return rects, false
}

// Alloc reserves a lasting w×h rectangle, keeping a pixel of padding to its
// right and below it so that filtering never reads a neighbor. It checks
// recycled slots first so freed glyphs are reused in place without moving
// existing bitmaps or bumping Generation. It reports false when the atlas is
// full; the caller then frees stale slots, repacks, grows or resets it.
func (a *Atlas) Alloc(w, h int) (x, y int, ok bool) {
	if x, y, ok := a.allocFree(w, h); ok {
		return x, y, true
	}
	return a.alloc(&a.shelves, false, w, h)
}

// Free queues a lasting w×h rectangle (originally returned by Alloc) for
// deferred in-place reuse after two AdvanceFrame calls so in-flight GPU work
// and current-frame scenes cannot observe overwritten pixels. Existing
// allocations stay valid and Generation does not change.
func (a *Atlas) Free(x, y, w, h int) {
	if w <= 0 || h <= 0 || x < 0 || y < 0 || x+w > a.W || y+h > a.H {
		return
	}
	if a.freeCount+len(a.pendingFree[0])+len(a.pendingFree[1]) >= maxAtlasFreeSlots {
		return
	}
	pw, ph := min(w+1, a.W-x), min(h+1, a.H-y)
	a.pendingFree[0] = append(a.pendingFree[0], freeSlot{x: x, y: y, w: pw, h: ph})
}

// AdvanceFrame promotes slots freed two frames ago into the reusable free
// buckets. Call once per frame after the previous frame finishes drawing.
func (a *Atlas) AdvanceFrame() {
	if len(a.pendingFree[1]) > 0 {
		if a.freeBuckets == nil {
			a.freeBuckets = make(map[int][]freeSlot)
		}
		for _, s := range a.pendingFree[1] {
			if a.freeCount >= maxAtlasFreeSlots {
				break
			}
			b := freeBucket(s.h)
			a.freeBuckets[b] = append(a.freeBuckets[b], s)
			a.freeCount++
		}
		a.pendingFree[1] = a.pendingFree[1][:0]
	}
	if len(a.pendingFree[0]) > 0 {
		a.pendingFree[1] = append(a.pendingFree[1][:0], a.pendingFree[0]...)
		a.pendingFree[0] = a.pendingFree[0][:0]
	}
}

// FreeCount returns the number of reusable recycled slots (excluding pending
// deferred slots).
func (a *Atlas) FreeCount() int { return a.freeCount }

// NeedsPreEvict reports whether lasting shelves are approaching capacity while
// recycled and pending-free slots remain sparse, so callers can pre-evict
// stale glyphs into the deferred free queue before Alloc hits a full atlas.
func (a *Atlas) NeedsPreEvict() bool {
	avail := a.freeCount + len(a.pendingFree[0]) + len(a.pendingFree[1])
	return a.bottom >= a.H*7/8 && avail < 256
}

func (a *Atlas) clearFree() {
	clear(a.freeBuckets)
	a.freeCount = 0
	a.pendingFree[0] = a.pendingFree[0][:0]
	a.pendingFree[1] = a.pendingFree[1][:0]
}

func (a *Atlas) allocFree(w, h int) (x, y int, ok bool) {
	if a.freeCount == 0 || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	pw, ph := w+1, h+1
	maxH := ph + ph/4 + 2
	maxW := pw + max(pw/2, 8) + 4
	bMin, bMax := freeBucket(ph), freeBucket(maxH)
	bestBucket, bestIdx, bestWaste := -1, -1, 0
	for b := bMin; b <= bMax; b++ {
		slots := a.freeBuckets[b]
		for i, s := range slots {
			if s.w < pw || s.h < ph || s.h > maxH || s.w > maxW {
				continue
			}
			waste := s.w*s.h - pw*ph
			if bestIdx < 0 || waste < bestWaste {
				bestBucket, bestIdx, bestWaste = b, i, waste
				if waste == 0 {
					break
				}
			}
		}
		if bestIdx >= 0 && bestWaste == 0 {
			break
		}
	}
	if bestIdx < 0 {
		return 0, 0, false
	}
	slots := a.freeBuckets[bestBucket]
	s := slots[bestIdx]
	last := len(slots) - 1
	slots[bestIdx] = slots[last]
	slots = slots[:last]
	if len(slots) == 0 {
		delete(a.freeBuckets, bestBucket)
	} else {
		a.freeBuckets[bestBucket] = slots
	}
	a.freeCount--
	if rem := s.w - pw; rem >= 8 && a.freeCount < maxAtlasFreeSlots {
		remSlot := freeSlot{x: s.x + pw, y: s.y, w: rem, h: s.h}
		rb := freeBucket(remSlot.h)
		a.freeBuckets[rb] = append(a.freeBuckets[rb], remSlot)
		a.freeCount++
	}
	return s.x, s.y, true
}

// AllocTransient is Alloc for a rectangle needed until ResetTransient.
func (a *Atlas) AllocTransient(w, h int) (x, y int, ok bool) {
	return a.alloc(&a.transient, true, w, h)
}

func (a *Atlas) alloc(shelves *[]shelf, up bool, w, h int) (x, y int, ok bool) {
	pw, ph := w+1, h+1
	if pw > a.W || ph > a.H {
		return 0, 0, false
	}
	best := -1
	for i, s := range *shelves {
		if s.h >= ph && s.h <= ph+ph/4+2 && a.W-s.x >= pw && (best < 0 || s.h < (*shelves)[best].h) {
			best = i
		}
	}
	if best < 0 {
		if a.bottom+ph > a.top {
			return 0, 0, false
		}
		// A shelf a little taller than its first bitmap takes the next
		// ones, which are often a little taller (larger text, shapes).
		step := max(4, ph/8)
		sh := min((ph+step-1)/step*step, a.top-a.bottom)
		y := a.bottom
		if up {
			a.top -= sh
			y = a.top
		} else {
			a.bottom += sh
		}
		*shelves = append(*shelves, shelf{y: y, h: sh})
		best = len(*shelves) - 1
	}
	s := &(*shelves)[best]
	x, y = s.x, s.y
	s.x += pw
	return x, y, true
}

// ResetTransient frees the rectangles AllocTransient reserved.
func (a *Atlas) ResetTransient() {
	a.transient = a.transient[:0]
	a.top = a.H
}

// Put copies a w×h bitmap with rows of stride bytes to (x, y), and clears
// the padding after it, which may hold an earlier bitmap's pixels.
func (a *Atlas) Put(x, y, w, h int, src []byte, stride int) {
	bpp := a.BPP
	row := w * bpp
	for j := 0; j < h; j++ {
		i := ((y+j)*a.W + x) * bpp
		copy(a.Pix[i:][:row], src[j*stride:][:row])
		if x+w < a.W {
			clear(a.Pix[i+row:][:bpp])
		}
	}
	r := image.Rect(x, y, min(x+w+1, a.W), min(y+h+1, a.H))
	if y+h < a.H {
		i := ((y+h)*a.W + x) * bpp
		clear(a.Pix[i:][:r.Dx()*bpp])
	}
	a.version++
	a.log = append(a.log, atlasChange{a.version, r})
	if len(a.log) > atlasLog {
		a.log = append(a.log[:0], a.log[len(a.log)-atlasLog/2:]...)
	}
}

// Grow doubles the atlas up to MaxAtlasSize, keeping its lasting bitmaps
// where they are; it frees the transient ones. It reports false when the
// atlas is already at its largest.
func (a *Atlas) Grow() bool {
	if a.W >= MaxAtlasSize && a.H >= MaxAtlasSize {
		return false
	}
	w, h := min(a.W*2, MaxAtlasSize), min(a.H*2, MaxAtlasSize)
	return a.growTo(w, h)
}

// GrowTo grows the atlas in a single allocation to the smallest power-of-two
// dimensions >= minW and minH (clamped to MaxAtlasSize and >= current size).
// It reports false when no growth is needed or the atlas is already at its
// largest.
func (a *Atlas) GrowTo(minW, minH int) bool {
	w, h := a.W, a.H
	for w < minW && w < MaxAtlasSize {
		w = min(w*2, MaxAtlasSize)
	}
	for h < minH && h < MaxAtlasSize {
		h = min(h*2, MaxAtlasSize)
	}
	// Keep atlas square when jumping from tiny initial sizes (e.g. 1x1).
	if w > h && h < MaxAtlasSize {
		h = min(w, MaxAtlasSize)
	} else if h > w && w < MaxAtlasSize {
		w = min(h, MaxAtlasSize)
	}
	if w == a.W && h == a.H {
		return false
	}
	return a.growTo(w, h)
}

func (a *Atlas) growTo(w, h int) bool {
	pix := make([]byte, w*h*a.BPP)
	for j := 0; j < a.bottom; j++ {
		copy(pix[j*w*a.BPP:], a.Pix[j*a.W*a.BPP:(j+1)*a.W*a.BPP])
	}
	a.W, a.H, a.Pix = w, h, pix
	a.ResetTransient()
	a.changedAll()
	return true
}

// Repack frees the atlas and allocates rects, lasting rectangles of it,
// again, tallest first, moving their pixels along using a double buffer
// instead of per-glyph heap allocations. It returns where each went, or
// false, changing nothing, when they do not fit.
func (a *Atlas) Repack(rects []image.Rectangle) ([]image.Point, bool) {
	order := make([]int, len(rects))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int {
		return cmp.Or(cmp.Compare(rects[j].Dy(), rects[i].Dy()), cmp.Compare(rects[j].Dx(), rects[i].Dx()))
	})
	plan := Atlas{W: a.W, H: a.H, top: a.H}
	pos := make([]image.Point, len(rects))
	for _, i := range order {
		x, y, ok := plan.alloc(&plan.shelves, false, rects[i].Dx(), rects[i].Dy())
		if !ok {
			return nil, false
		}
		pos[i] = image.Pt(x, y)
	}
	dstSize := len(a.Pix)
	if cap(a.repackBuf) < dstSize {
		a.repackBuf = make([]byte, dstSize)
	} else {
		a.repackBuf = a.repackBuf[:dstSize]
		clear(a.repackBuf)
	}
	dst := a.repackBuf
	src := a.Pix
	stride := a.W * a.BPP
	for i, r := range rects {
		row := r.Dx() * a.BPP
		srcX := r.Min.X * a.BPP
		dstX := pos[i].X * a.BPP
		for j := 0; j < r.Dy(); j++ {
			si := (r.Min.Y+j)*stride + srcX
			di := (pos[i].Y+j)*stride + dstX
			copy(dst[di:di+row], src[si:si+row])
		}
	}
	a.Pix, a.repackBuf = dst, src
	a.shelves, a.bottom = plan.shelves, plan.bottom
	a.clearFree()
	a.ResetTransient()
	a.changedAll()
	return pos, true
}

// Reset empties the atlas: every allocation becomes invalid.
func (a *Atlas) Reset() {
	clear(a.Pix)
	a.shelves = a.shelves[:0]
	a.clearFree()
	a.bottom = 0
	a.ResetTransient()
	a.changedAll()
}

// changedAll makes renderers upload the whole atlas.
func (a *Atlas) changedAll() {
	a.gen++
	a.version++
	a.log = a.log[:0]
}
