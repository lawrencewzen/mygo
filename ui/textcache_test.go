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
	// Mutating text + join bumps textVer and invalidates fast path.
	spans[0].Text = "goodbye "
	sc.join(spans)
	sc.update(spans)
	if sc.key == key1 || sc.colorHash == hash1 {
		t.Fatal("expected join textVer bump to invalidate fast path")
	}
	// Aliasing sc.inline must always bypass the fast path.
	sc.inline = append(sc.inline[:0], Span{Text: "a", Color: RGB(1, 2, 3)})
	sc.update(sc.inline)
	hBefore := sc.colorHash
	sc.inline[0].Color = RGB(200, 100, 50)
	sc.update(sc.inline)
	if sc.colorHash == hBefore {
		t.Fatal("expected inline alias mutation to recompute colorHash")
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
