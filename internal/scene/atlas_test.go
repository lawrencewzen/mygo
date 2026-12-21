package scene

import (
	"image"
	"testing"
)

func TestAtlasZones(t *testing.T) {
	a := NewAtlas(1, 128, 128)
	lx, ly, ok := a.Alloc(10, 10)
	if !ok || lx != 0 || ly != 0 {
		t.Fatalf("lasting at %d,%d %v", lx, ly, ok)
	}
	tx, ty, ok := a.AllocTransient(10, 10)
	if !ok || tx != 0 || ty != 128-12 { // shelves round up to 4 rows
		t.Fatalf("transient at %d,%d %v", tx, ty, ok)
	}
	// The zones share the rows between them and never overlap.
	var lasting, transient []image.Rectangle
	for {
		x, y, ok := a.Alloc(20, 20)
		if !ok {
			break
		}
		lasting = append(lasting, image.Rect(x, y, x+21, y+21))
		x, y, ok = a.AllocTransient(20, 20)
		if !ok {
			break
		}
		transient = append(transient, image.Rect(x, y, x+21, y+21))
	}
	if len(lasting) == 0 || len(transient) == 0 {
		t.Fatalf("%d lasting, %d transient", len(lasting), len(transient))
	}
	for _, l := range lasting {
		for _, r := range transient {
			if l.Overlaps(r) {
				t.Fatalf("%v overlaps %v", l, r)
			}
		}
	}
	a.ResetTransient()
	if x, y, ok := a.AllocTransient(10, 10); !ok || x != tx || y != ty {
		t.Errorf("after ResetTransient at %d,%d %v, want %d,%d", x, y, ok, tx, ty)
	}
}

func TestAtlasPutClearsPadding(t *testing.T) {
	a := NewAtlas(1, 16, 16)
	x, y, _ := a.AllocTransient(3, 3)
	a.Put(x, y, 3, 3, []byte{9, 9, 9, 9, 9, 9, 9, 9, 9}, 3)
	a.ResetTransient()
	x, y, _ = a.AllocTransient(2, 2)
	a.Put(x, y, 2, 2, []byte{1, 1, 1, 1}, 2)
	for j := range 3 {
		for i := range 3 {
			want := byte(0)
			if i < 2 && j < 2 {
				want = 1
			}
			if got := a.Pix[(y+j)*a.W+x+i]; got != want {
				t.Errorf("pixel %d,%d is %d, want %d", i, j, got, want)
			}
		}
	}
	rects, full := a.Changes(a.Generation(), a.Version()-1)
	if full || len(rects) != 1 || rects[0] != image.Rect(x, y, x+3, y+3) {
		t.Errorf("changes %v %v", rects, full)
	}
}

func TestAtlasRepackAndGrow(t *testing.T) {
	a := NewAtlas(1, 32, 32)
	var rects []image.Rectangle
	for i := range 6 {
		w, h := 4+i, 6-i/2
		x, y, ok := a.Alloc(w, h)
		if !ok {
			t.Fatal("full")
		}
		pix := make([]byte, w*h)
		for k := range pix {
			pix[k] = byte(10*i + k%7)
		}
		a.Put(x, y, w, h, pix, w)
		rects = append(rects, image.Rect(x, y, x+w, y+h))
	}
	kept := []image.Rectangle{rects[1], rects[4], rects[5]}
	want := make([][]byte, len(kept))
	for i, r := range kept {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			want[i] = append(want[i], a.Pix[y*a.W+r.Min.X:y*a.W+r.Max.X]...)
		}
	}
	check := func(what string, pos []image.Point) {
		t.Helper()
		for i, r := range kept {
			var got []byte
			for y := pos[i].Y; y < pos[i].Y+r.Dy(); y++ {
				got = append(got, a.Pix[y*a.W+pos[i].X:y*a.W+pos[i].X+r.Dx()]...)
			}
			if string(got) != string(want[i]) {
				t.Errorf("%s: rectangle %d holds %v, want %v", what, i, got, want[i])
			}
		}
	}
	gen := a.Generation()
	pos, ok := a.Repack(kept)
	if !ok || a.Generation() == gen {
		t.Fatalf("Repack: %v, generation %d", ok, a.Generation())
	}
	check("repacked", pos)
	if _, ok := a.Repack([]image.Rectangle{image.Rect(0, 0, 40, 4)}); ok {
		t.Error("Repack placed a rectangle wider than the atlas")
	}
	check("after a failed repack", pos)
	if !a.Grow() || a.W != 64 || a.H != 64 {
		t.Fatalf("Grow: %dx%d", a.W, a.H)
	}
	check("grown", pos)
	if _, _, ok := a.Alloc(40, 40); !ok {
		t.Error("no room after growing")
	}
}

func TestAtlasGrowToSingleAlloc(t *testing.T) {
	a := NewAtlas(4, 1, 1)
	gen0 := a.Generation()
	if !a.GrowTo(1024, 1024) {
		t.Fatal("expected GrowTo to succeed")
	}
	if a.W != 1024 || a.H != 1024 {
		t.Fatalf("got %dx%d, want 1024x1024", a.W, a.H)
	}
	if a.Generation() != gen0+1 {
		t.Fatalf("expected exactly 1 generation bump, got %d -> %d", gen0, a.Generation())
	}
	if a.GrowTo(512, 512) {
		t.Error("GrowTo should return false when already large enough")
	}
}

func TestAtlasFreeAndInPlaceReuse(t *testing.T) {
	a := NewAtlas(4, 64, 64)
	x1, y1, ok := a.Alloc(20, 20)
	if !ok {
		t.Fatal("alloc 1 failed")
	}
	x2, y2, ok := a.Alloc(20, 20)
	if !ok {
		t.Fatal("alloc 2 failed")
	}
	bottomBefore := a.bottom
	genBefore := a.Generation()
	// Verify deferred free queue: slot is NOT immediately reused in same frame.
	a.Free(x1, y1, 20, 20)
	a.Free(x2, y2, 20, 20)
	if a.FreeCount() != 0 {
		t.Fatalf("FreeCount before AdvanceFrame = %d, want 0", a.FreeCount())
	}
	a.AdvanceFrame()
	if a.FreeCount() != 0 {
		t.Fatalf("FreeCount after 1 AdvanceFrame = %d, want 0", a.FreeCount())
	}
	a.AdvanceFrame()
	if a.FreeCount() != 2 {
		t.Fatalf("FreeCount after 2 AdvanceFrame = %d, want 2", a.FreeCount())
	}
	rx, ry, ok := a.Alloc(20, 20)
	if !ok {
		t.Fatal("realloc failed")
	}
	if (rx != x1 || ry != y1) && (rx != x2 || ry != y2) {
		t.Fatalf("reused (%d,%d), want (%d,%d) or (%d,%d)", rx, ry, x1, y1, x2, y2)
	}
	if a.Generation() != genBefore {
		t.Fatalf("in-place reuse bumped Generation from %d to %d", genBefore, a.Generation())
	}
	if a.bottom != bottomBefore {
		t.Fatalf("in-place reuse grew bottom from %d to %d", bottomBefore, a.bottom)
	}
	// Verify larger slot splits horizontal remainder cleanly after 2 frames.
	a.Free(rx, ry, 20, 20)
	a.AdvanceFrame()
	a.AdvanceFrame()
	sx, sy, ok := a.Alloc(8, 20)
	if !ok || ((sx != x1 || sy != y1) && (sx != x2 || sy != y2)) {
		t.Fatalf("expected split reuse at (%d,%d) or (%d,%d), got (%d,%d) ok=%v", x1, y1, x2, y2, sx, sy, ok)
	}
	if a.FreeCount() < 2 {
		t.Errorf("expected remainder split slot to be kept, FreeCount=%d", a.FreeCount())
	}
}

func BenchmarkAtlasRepack(b *testing.B) {
	a := NewAtlas(4, 1024, 1024)
	var rects []image.Rectangle
	pix := make([]byte, 24*24*4)
	for i := range 500 {
		w := 12 + (i % 13)
		h := 14 + (i % 11)
		x, y, ok := a.Alloc(w, h)
		if !ok {
			break
		}
		a.Put(x, y, w, h, pix, w*4)
		rects = append(rects, image.Rect(x, y, x+w, y+h))
	}
	// Warm repackBuf once to measure steady-state double-buffer reuse.
	if pos, ok := a.Repack(rects); ok {
		for i := range rects {
			rects[i] = image.Rect(pos[i].X, pos[i].Y, pos[i].X+rects[i].Dx(), pos[i].Y+rects[i].Dy())
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		pos, ok := a.Repack(rects)
		if !ok {
			b.Fatal("Repack failed")
		}
		for i := range rects {
			rects[i] = image.Rect(pos[i].X, pos[i].Y, pos[i].X+rects[i].Dx(), pos[i].Y+rects[i].Dy())
		}
	}
}
