package gpu

import (
	"image"
	"testing"

	"github.com/egoist/mygo/internal/scene"
)

func TestBlurCacheReuseAndEviction(t *testing.T) {
	var c BlurCache[int]
	nextTex := 1
	frees := 0
	valid := func(tex *int) bool { return *tex != 0 }
	free := func(tex *int) {
		if *tex != 0 {
			frees++
			*tex = 0
		}
	}
	alloc := func(e *BlurEntry[int], w, h int) {
		e.Tex = nextTex
		nextTex++
		c.SetAllocated(e, w, h)
	}

	area := image.Rect(0, 0, 100, 80)
	// First allocation for img 1.
	k1 := BlurKey{ImgID: 1, Area: area, Down: 1, Sigma: 1.0, Radius: 3}
	e, need := c.Acquire(k1, 1, 100, 80, 1, valid, free)
	if !need {
		t.Fatal("expected initial allocation")
	}
	alloc(e, 100, 80)
	tex1 := e.Tex

	// Static hit at frame 2 returns same entry without allocation.
	if hit := c.Lookup(k1, 1, 100, 80, 2, valid); hit == nil || hit.Tex != tex1 || hit.LastFrame != 2 {
		t.Fatalf("expected cache hit with tex %d at frame 2, got %+v", tex1, hit)
	}

	// Dynamic sigma animation over 30 frames reuses the exact same texture in place.
	for f := uint64(3); f < 33; f++ {
		k := BlurKey{ImgID: 1, Area: area, Down: 1, Sigma: 1.0 + float32(f)*0.05, Radius: 3 + int(f%4)}
		if hit := c.Lookup(k, 1, 100, 80, f, valid); hit != nil {
			t.Fatalf("unexpected hit for changing sigma at frame %d", f)
		}
		e, need := c.Acquire(k, 1, 100, 80, f, valid, free)
		if need {
			t.Fatalf("frame %d: expected in-place texture reuse, got alloc", f)
		}
		if e.Tex != tex1 {
			t.Fatalf("frame %d: got tex %d, want reused tex %d", f, e.Tex, tex1)
		}
		if c.Len() != 1 || c.Bytes != 100*80*4 {
			t.Fatalf("frame %d: len=%d bytes=%d, want 1 and %d", f, c.Len(), c.Bytes, 100*80*4)
		}
	}
	if nextTex != 2 || frees != 0 {
		t.Fatalf("expected 1 alloc and 0 frees during sigma animation, got %d allocs and %d frees", nextTex-1, frees)
	}

	// Two different blurs of the same image in the SAME frame must not steal each other.
	kSameA := BlurKey{ImgID: 1, Area: area, Down: 1, Sigma: 2.0, Radius: 6}
	kSameB := BlurKey{ImgID: 1, Area: area, Down: 1, Sigma: 2.5, Radius: 8}
	eA, needA := c.Acquire(kSameA, 1, 100, 80, 40, valid, free)
	if needA || eA.Tex != tex1 {
		t.Fatalf("expected first blur in frame 40 to reuse tex %d, got need=%v tex=%d", tex1, needA, eA.Tex)
	}
	eB, needB := c.Acquire(kSameB, 1, 100, 80, 40, valid, free)
	if !needB {
		t.Fatal("expected second blur in same frame to allocate separate texture")
	}
	alloc(eB, 100, 80)
	tex2 := eB.Tex
	if tex2 == tex1 || c.Len() != 2 || c.Bytes != 2*100*80*4 {
		t.Fatalf("unexpected state after two same-frame blurs: tex1=%d tex2=%d len=%d bytes=%d", tex1, tex2, c.Len(), c.Bytes)
	}

	// Exact-size match must be preferred over mismatched entry of the same image.
	kSmall := BlurKey{ImgID: 1, Area: area, Down: 2, Sigma: 1.5, Radius: 5}
	eS, needS := c.Acquire(kSmall, 1, 50, 40, 41, valid, free)
	if needS {
		// Reused one of the 100×80 entries, freeing it because size differs.
		alloc(eS, 50, 40)
	}
	if c.Bytes != (100*80+50*40)*4 {
		t.Fatalf("bytes=%d, want %d after resize reuse", c.Bytes, (100*80+50*40)*4)
	}
	// Now ask for a new 100×80 blur: must pick the remaining 100×80 entry instead of the 50×40 one.
	kBig := BlurKey{ImgID: 1, Area: area, Down: 1, Sigma: 3.0, Radius: 9}
	eBig, needBig := c.Acquire(kBig, 1, 100, 80, 42, valid, free)
	if needBig {
		t.Fatal("expected exact 100×80 match to be reused without allocation")
	}
	if eBig.W != 100 || eBig.H != 80 {
		t.Fatalf("reused wrong size %dx%d", eBig.W, eBig.H)
	}

	// Version bump reuses matching size in place and evicts remaining stale entry.
	kVer2 := BlurKey{ImgID: 1, Area: area, Down: 1, Sigma: 1.0, Radius: 3}
	eV2, needV2 := c.Acquire(kVer2, 2, 100, 80, 43, valid, free)
	if needV2 || c.Len() != 1 || c.Bytes != 100*80*4 || eV2.Ver != 2 {
		t.Fatalf("after ver bump: need=%v len=%d bytes=%d ver=%d", needV2, c.Len(), c.Bytes, eV2.Ver)
	}

	// Delete removes entry and releases bytes (e.g. on allocation failure).
	kFail := BlurKey{ImgID: 2, Area: area, Down: 1, Sigma: 1.0, Radius: 3}
	eF, needF := c.Acquire(kFail, 1, 10, 10, 44, valid, free)
	if !needF {
		t.Fatal("expected alloc for img 2")
	}
	_ = eF
	c.Delete(kFail, free)
	if c.Len() != 1 || c.Bytes != 100*80*4 {
		t.Fatalf("after delete: len=%d bytes=%d", c.Len(), c.Bytes)
	}

	// Trim enforces MaxBlurCacheEntries without evicting current-frame entries.
	for i := 0; i < MaxBlurCacheEntries+5; i++ {
		k := BlurKey{ImgID: uint64(100 + i), Area: image.Rect(0, 0, 8, 8), Down: 1, Sigma: 1, Radius: 3}
		e, need := c.Acquire(k, 1, 8, 8, uint64(50+i), valid, free)
		if need {
			alloc(e, 8, 8)
		}
		c.Trim(k, uint64(50+i), free)
	}
	if c.Len() > MaxBlurCacheEntries {
		t.Fatalf("len=%d exceeds MaxBlurCacheEntries=%d", c.Len(), MaxBlurCacheEntries)
	}

	// Sweep evicts old entries only.
	c.Sweep(300, 120, free)
	if c.Len() != 0 || c.Bytes != 0 {
		t.Fatalf("after sweep at frame 300: len=%d bytes=%d, want 0", c.Len(), c.Bytes)
	}

	// ReleaseAll frees everything and resets bytes.
	kR := BlurKey{ImgID: 999, Area: area, Down: 1, Sigma: 1, Radius: 3}
	eR, _ := c.Acquire(kR, 1, 16, 16, 301, valid, free)
	alloc(eR, 16, 16)
	before := frees
	c.ReleaseAll(free)
	if frees != before+1 || c.Len() != 0 || c.Bytes != 0 {
		t.Fatalf("after ReleaseAll: frees=%d (want %d) len=%d bytes=%d", frees, before+1, c.Len(), c.Bytes)
	}
}

func TestCanSkipBlurDown(t *testing.T) {
	tests := []struct {
		name       string
		imgW, imgH int
		bk         scene.Backdrop
		want       bool
	}{
		{
			name: "down 1 full image",
			imgW: 100, imgH: 80,
			bk:   scene.Backdrop{Area: image.Rect(0, 0, 100, 80), Down: 1, Sigma: 1.5, Radius: 5},
			want: true,
		},
		{
			name: "down 1 subrect from origin",
			imgW: 100, imgH: 80,
			bk:   scene.Backdrop{Area: image.Rect(0, 0, 60, 40), Down: 1, Sigma: 2.0, Radius: 6},
			want: true,
		},
		{
			name: "down 2 cannot skip",
			imgW: 100, imgH: 80,
			bk:   scene.Backdrop{Area: image.Rect(0, 0, 100, 80), Down: 2, Sigma: 2.0, Radius: 6},
			want: false,
		},
		{
			name: "nonzero origin cannot skip",
			imgW: 100, imgH: 80,
			bk:   scene.Backdrop{Area: image.Rect(10, 0, 100, 80), Down: 1, Sigma: 1.5, Radius: 5},
			want: false,
		},
		{
			name: "zero radius cannot skip",
			imgW: 100, imgH: 80,
			bk:   scene.Backdrop{Area: image.Rect(0, 0, 100, 80), Down: 1, Sigma: 0, Radius: 0},
			want: false,
		},
		{
			name: "source smaller than area cannot skip",
			imgW: 50, imgH: 80,
			bk:   scene.Backdrop{Area: image.Rect(0, 0, 60, 80), Down: 1, Sigma: 1.5, Radius: 5},
			want: false,
		},
	}
	for _, tc := range tests {
		if got := CanSkipBlurDown(tc.imgW, tc.imgH, tc.bk); got != tc.want {
			t.Errorf("%s: CanSkipBlurDown=%v, want %v", tc.name, got, tc.want)
		}
	}
}
