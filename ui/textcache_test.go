package ui

import (
	"fmt"
	"strings"
	"testing"
)

func TestCachedGlyphsBaselineShift(t *testing.T) {
	var target *node
	tt := coreNewTester(func(c *context) {
		target = coreRichText(c,
			Span{Text: "Run "},
			Span{Text: "go test ./...", Font: "monospace", Size: 12, BaselineShift: -1.5, Background: RGBA(80, 80, 80, 0.2), Radius: 3},
			Span{Text: " now."},
		).FontSize(14).TextColor(RGB(20, 20, 20))
	}, 400, 100)
	tt.Frame()
	tt.Frame()
	if target == nil || target.st.text == nil || target.st.text.glyphs == nil {
		t.Fatal("expected cachedGlyphs for paragraph with BaselineShift")
	}
	cg := target.st.text.glyphs
	if len(cg.chunks) == 0 || !cg.chunks[0].built {
		t.Fatalf("expected chunk 0 built, got %d chunks", len(cg.chunks))
	}
	if len(cg.chunks[0].shifts) == 0 {
		t.Error("expected recorded glyph shifts for BaselineShift span")
	}
}

func TestCachedGlyphsInlineChildren(t *testing.T) {
	var para *node
	tt := coreNewTester(func(c *context) {
		para = coreRichText(c, Span{Text: "See "}).FontSize(14).Children(func() {
			coreLink(c, "documentation", "https://example.com")
			coreText(c, " for details.")
		})
	}, 400, 100)
	tt.Frame()
	tt.Frame()
	if para == nil || para.st.text == nil || para.st.text.glyphs == nil {
		t.Fatal("expected cachedGlyphs for paragraph with inline children")
	}
	cg := para.st.text.glyphs
	if len(cg.chunks) == 0 || !cg.chunks[0].built {
		t.Fatalf("expected chunk 0 built for inline paragraph, got %d chunks", len(cg.chunks))
	}
}

func TestCachedGlyphsHorizontalOverflow(t *testing.T) {
	var para *node
	longLine := strings.Repeat("abcdefghij ", 30)
	tt := coreNewTester(func(c *context) {
		coreBox(c).Width(120).Height(60).Clip().Children(func() {
			para = coreText(c, longLine).NoWrap().FontSize(14)
		})
	}, 200, 100)
	tt.Frame()
	if para == nil || para.st.text == nil || para.st.text.glyphs == nil {
		t.Fatal("expected cachedGlyphs for horizontally overflowing NoWrap text")
	}
	cg := para.st.text.glyphs
	if len(cg.chunks) == 0 || !cg.chunks[0].built {
		t.Fatal("expected chunk 0 built for overflowing NoWrap text")
	}
	// Second frame must hit cache and clip glyphs horizontally.
	tt.Frame()
	clipRight := float32(120) * tt.h.scale
	emitted := tt.rt.scene.Glyphs
	if len(emitted) == 0 {
		t.Fatal("expected visible glyphs emitted")
	}
	for i, g := range emitted {
		if g.X > clipRight+2 {
			t.Fatalf("glyph %d emitted past horizontal clip: X=%v clipRight=%v", i, g.X, clipRight)
		}
	}
}

func TestCachedGlyphsChunkedOver64Lines(t *testing.T) {
	var lines strings.Builder
	for i := range 150 {
		fmt.Fprintf(&lines, "line %03d: chunked glyph cache test\n", i)
	}
	text := lines.String()
	var para *node
	var scroll ScrollState
	tt := coreNewTester(func(c *context) {
		coreScroll(c).TrackScroll(&scroll).Width(300).Height(120).Children(func() {
			para = coreText(c, text).FontSize(14)
		})
	}, 320, 140)
	tt.Frame()
	if para == nil || para.st.text == nil || para.st.text.glyphs == nil {
		t.Fatal("expected cachedGlyphs for >64 line block")
	}
	cg := para.st.text.glyphs
	if len(cg.chunks) != 3 {
		t.Fatalf("expected 3 chunks for 150 lines, got %d", len(cg.chunks))
	}
	if !cg.chunks[0].built {
		t.Error("expected chunk 0 built when visible at top")
	}
	if cg.chunks[2].built {
		t.Error("expected offscreen chunk 2 NOT built lazily at top")
	}
	// Scroll to bottom and verify chunk 2 builds lazily while chunk 0 remains built.
	tt.Scroll(150, 60, 0, 10000)
	tt.Frame()
	if !cg.chunks[2].built {
		t.Error("expected chunk 2 built after scrolling to bottom")
	}
	if !cg.chunks[0].built {
		t.Error("expected chunk 0 to remain cached")
	}
}

func TestInlineParagraphCullable(t *testing.T) {
	var para *node
	tt := coreNewTester(func(c *context) {
		coreBox(c).Width(400).Height(200).Children(func() {
			para = coreRichText(c, Span{Text: "Read "}).FontSize(14).Children(func() {
				coreLink(c, "the guide", "https://example.com")
				coreText(c, " carefully.")
			})
		})
	}, 420, 220)
	tt.Frame()
	if para == nil {
		t.Fatal("para is nil")
	}
	if para.noCull {
		t.Errorf("expected paragraph with contained inline Link to be cullable (noCull=false), vis=%v,%v,%v,%v ink=%v",
			para.x, para.y, para.w, para.h, para.ink)
	}
}

func TestSpanCacheImmutableFastPath(t *testing.T) {
	var sc spanCache
	spans := []Span{
		{Text: "hello ", Color: RGB(10, 20, 30)},
		{Text: "world", Weight: 700, Color: RGB(40, 50, 60)},
		{Text: " 中文", Font: "monospace", BaselineShift: -0.5},
	}
	sc.join(spans)
	sc.update(spans)
	key1, hash1 := sc.key, sc.colorHash
	if key1 == "" || hash1 == 0 {
		t.Fatal("expected populated key and colorHash")
	}
	// Same immutable slice header hits O(1) fast path.
	sc.update(spans)
	if sc.key != key1 || sc.colorHash != hash1 {
		t.Fatal("fast path altered key/colorHash")
	}
	// In-place mutation of color, style, or text on the SAME slice backing array
	// must NEVER produce a stale hit.
	spans[0].Color = RGB(220, 30, 40)
	sc.update(spans)
	if sc.colorHash == hash1 {
		t.Fatal("in-place color mutation returned stale colorHash")
	}
	hashAfterColor := sc.colorHash
	spans[1].Weight = 400
	sc.update(spans)
	if sc.key == key1 || sc.colorHash == hashAfterColor {
		// key must change when weight changes
		if sc.key == key1 {
			t.Fatal("in-place weight mutation returned stale key")
		}
	}
	keyAfterWeight := sc.key
	// Mutating text + join must invalidate cache too.
	spans[0].Text = "goodbye "
	sc.join(spans)
	sc.update(spans)
	if sc.key == keyAfterWeight {
		t.Fatal("expected text mutation to recompute key")
	}
	// Reusing the same slice buffer with the same joined text but shifted span
	// boundaries must recompute styles/key/colorHash.
	sc.inline = append(sc.inline[:0], Span{Text: "ab", Color: RGB(1, 2, 3)}, Span{Text: "cd", Color: RGB(4, 5, 6)})
	sc.join(sc.inline)
	sc.update(sc.inline)
	hBefore := sc.colorHash
	sc.inline[0].Text = "a"
	sc.inline[1].Text = "bcd"
	sc.join(sc.inline)
	sc.update(sc.inline)
	if sc.colorHash == hBefore {
		t.Fatal("expected shifted span boundaries with identical joined text to recompute colorHash")
	}
}

func makeBenchSpans(n int) []Span {
	out := make([]Span, n)
	for i := range n {
		out[i] = Span{
			Text:   fmt.Sprintf("token_%02d_中文 ", i),
			Color:  RGB(uint8(40+i*3), uint8(80+i*2), 180),
			Weight: 400 + (i%2)*300,
		}
	}
	return out
}

func BenchmarkSpanCacheUpdateImmutable(b *testing.B) {
	var sc spanCache
	spans := makeBenchSpans(40)
	sc.join(spans)
	sc.update(spans)
	b.ReportAllocs()
	for b.Loop() {
		sc.update(spans)
	}
}

func BenchmarkSpanCacheUpdateFresh(b *testing.B) {
	var sc spanCache
	spans := makeBenchSpans(40)
	sc.join(spans)
	sc.update(spans)
	alt := make([]Span, len(spans))
	copy(alt, spans)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		if i&1 == 0 {
			sc.update(spans)
		} else {
			sc.update(alt)
		}
		i++
	}
}

func BenchmarkCachedGlyphsPaintBaselineShift(b *testing.B) {
	spans := []Span{
		{Text: "Use "},
		{Text: "cachedGlyphs", Font: "monospace", Size: 12, BaselineShift: -0.5, Background: RGBA(80, 80, 80, 0.2), Radius: 3},
		{Text: " with "},
		{Text: "BaselineShift", Font: "monospace", Size: 12, BaselineShift: -0.5, Background: RGBA(80, 80, 80, 0.2), Radius: 3},
		{Text: " in rich markdown paragraphs without invalidating the glyph cache."},
	}
	tt := coreNewTester(func(c *context) {
		coreRichText(c, spans...).FontSize(14).TextColor(RGB(20, 20, 20))
	}, 600, 120)
	tt.Frame()
	tt.Frame()
	w, h, scale := tt.h.size()
	b.ReportAllocs()
	for b.Loop() {
		tt.rt.paint(tt.rt.c.root, w, h, scale)
	}
}

func TestCachedGlyphsFractionalScrollBaselineShiftMatchesUncached(t *testing.T) {
	spans := []Span{
		{Text: "Run "},
		{Text: "code", Font: "monospace", Size: 12, BaselineShift: -0.5},
		{Text: " ok"},
	}
	var yOff float32
	var para *node
	tt := coreNewTester(func(c *context) {
		coreColumn(c).Children(func() {
			coreBox(c).Height(yOff)
			para = coreRichText(c, spans...).FontSize(14).TextColor(RGB(20, 20, 20))
		})
	}, 400, 120)
	// Build cachedGlyphs at yOff = 0.
	tt.Frame()
	tt.Frame()
	if para == nil || para.st.text == nil || para.st.text.glyphs == nil || !para.st.text.glyphs.chunks[0].built {
		t.Fatal("expected built cachedGlyphs")
	}
	// Sweep fractional offsets where base line deltaY may be 0 while shifted glyph snaps.
	for _, off := range []float32{0.1, 0.25, 0.4, 0.55, 0.7, 0.85, 1.0, 1.3} {
		yOff = off
		tt.Frame()
		w, h, scale := tt.h.size()
		// Capture cached glyph positions.
		tt.rt.paint(tt.rt.c.root, w, h, scale)
		got := make([]float32, len(tt.rt.scene.Glyphs))
		for i, g := range tt.rt.scene.Glyphs {
			got[i] = g.Y
		}
		// Force uncached rebuild and compare Y bit-for-bit.
		para.st.text.glyphs.chunks[0].built = false
		tt.rt.paint(tt.rt.c.root, w, h, scale)
		if len(tt.rt.scene.Glyphs) != len(got) {
			t.Fatalf("off=%v glyph count mismatch: cached=%d uncached=%d", off, len(got), len(tt.rt.scene.Glyphs))
		}
		for i, g := range tt.rt.scene.Glyphs {
			if got[i] != g.Y {
				t.Fatalf("off=%v glyph %d Y mismatch: cached=%v uncached=%v", off, i, got[i], g.Y)
			}
		}
	}
}

func TestRepaintPartsAndCacheInvalidatedOnEvictFrame(t *testing.T) {
	var textNode *node
	var cachedBox *node
	var ver uint64 = 1
	tt := coreNewTester(func(c *context) {
		cachedBox = coreBox(c).Width(200).Height(80).CacheVersion(ver).Children(func() {
			textNode = coreText(c, "cached text").FontSize(14)
		})
	}, 220, 100)
	// Warm a CacheVersion rebuild so any app fonts registered by earlier tests
	// in the package have already bumped rt.gen and textNode.st.text.gen to steady state.
	ver = 2
	tt.Frame()
	if textNode == nil || textNode.tl == nil || textNode.st.text == nil || textNode.st.text.glyphs == nil {
		t.Fatal("expected built cachedGlyphs")
	}
	buildFrame := textNode.st.text.glyphs.chunks[0].builtFrame
	if tt.rt.paintedTextFrame != buildFrame {
		t.Fatalf("paintedTextFrame at build = %d, want %d", tt.rt.paintedTextFrame, buildFrame)
	}
	// Advance to Frame T+30 (< 32) and trigger both a full paint and a CacheVersion rebuild
	// that hit the cachedGlyphs chunk from Frame T.
	for tt.rt.text.Frame() < buildFrame+30 {
		tt.rt.text.EndFrame()
	}
	hitFrame := tt.rt.text.Frame()
	ver = 3 // force CacheVersion layer rebuild while cachedGlyphs chunk from T is still hot
	tt.Frame()
	if tt.rt.paintedTextFrame != buildFrame {
		t.Fatalf("paintedTextFrame after hitting frame %d chunk = %d (must stay %d, not %d)", buildFrame, tt.rt.paintedTextFrame, buildFrame, hitFrame)
	}
	if cachedBox != nil && cachedBox.st.effectLayer != nil && cachedBox.st.effectLayer.cache != nil {
		if got := cachedBox.st.effectLayer.cache.paintedTextFrame; got != buildFrame {
			t.Fatalf("layerCache.paintedTextFrame = %d (must stay %d, not %d)", got, buildFrame, hitFrame)
		}
	}
}
