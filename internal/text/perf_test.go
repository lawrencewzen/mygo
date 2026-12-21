package text

import (
	"fmt"
	"strings"
	"testing"
)

func TestExactWidthPreserved(t *testing.T) {
	s := newSystem()
	p := Params{Text: "hello world", Width: 300.25, Style: Style{Size: 13}}
	l := s.Layout(p)
	if l.Params.Width != 300.25 {
		t.Fatalf("Layout altered Width: got %v, want 300.25", l.Params.Width)
	}
	if isSimpleWrapRune('\u2060') {
		t.Error("expected Cf rune U+2060 to be rejected by isSimpleWrapRune")
	}
	if isSimpleWrapRune('\u0903') {
		t.Error("expected Mc/Indic rune U+0903 to be rejected by isSimpleWrapRune")
	}
	if !hangs('\u3000') {
		t.Error("expected fullwidth space U+3000 to be treated as hanging whitespace")
	}
}

func TestLRUMapEviction(t *testing.T) {
	c := newLRUMap[int, string](3)
	c.put(1, "a")
	c.put(2, "b")
	c.put(3, "c")
	// Touch 1 so 2 becomes oldest.
	if v, ok := c.get(1); !ok || v != "a" {
		t.Fatalf("get(1) = %q, %v", v, ok)
	}
	ek, ev, evicted := c.put(4, "d")
	if !evicted || ek != 2 || ev != "b" {
		t.Fatalf("evicted (%d, %q, %v), want (2, \"b\", true)", ek, ev, evicted)
	}
	if _, ok := c.get(2); ok {
		t.Fatal("evicted key 2 still present")
	}
	if c.len() != 3 {
		t.Fatalf("len = %d, want 3", c.len())
	}
}

func TestFontLRUEvictionNoCliff(t *testing.T) {
	s := newSystem()
	ev, hasLRU := s.engine().(fontEvictor)
	if !hasLRU {
		t.Skip("engine does not implement fontEvictor")
	}
	_ = ev
	f := s.engine().(fontForgetter)
	genBefore := s.AtlasGen()
	hot := s.Layout(Params{Text: "hot", Style: Style{Size: 13}})
	for i := range maxFonts + 100 {
		s.Layout(Params{Text: "x", Style: Style{Size: 20 + float32(i)/10}})
		// Keep hot font touched every iteration.
		s.Layout(Params{Text: "hot", Style: Style{Size: 13}})
		if i%64 == 0 {
			s.EndFrame()
		}
	}
	s.EndFrame()
	if n := f.fontCount(); n > maxFonts || n == 0 {
		t.Fatalf("fontCount = %d, want 1..%d", n, maxFonts)
	}
	if s.AtlasGen() != genBefore {
		t.Fatalf("LRU font eviction bumped AtlasGen %d -> %d", genBefore, s.AtlasGen())
	}
	if got := s.Layout(Params{Text: "hot", Style: Style{Size: 13}}); got != hot {
		t.Fatal("hot font layout was evicted despite LRU")
	}
}

func TestAtlasInPlaceEvictionNoGenBump(t *testing.T) {
	s := newSystem()
	// Advance past minGlyphEvictAge so initial glyphs are eligible for recycling.
	l := s.Layout(Params{Text: "HelloWorld1234567890", Style: Style{Size: 18}})
	for _, g := range l.Lines[0].Glyphs {
		s.Glyph(g.Font, g.ID, 2, 0, 0, false)
	}
	for range minGlyphEvictAge + 2 {
		s.EndFrame()
	}
	genBefore := s.AtlasGen()
	if !s.evictOldGlyphs(false, s.MaskAtlas, 1) {
		t.Fatal("expected evictOldGlyphs to recycle stale mask glyphs")
	}
	if s.AtlasGen() != genBefore {
		t.Fatalf("in-place eviction bumped AtlasGen %d -> %d", genBefore, s.AtlasGen())
	}
	if s.EvictFrame() == 0 {
		t.Fatal("expected EvictFrame > 0 after in-place eviction")
	}
	// Deferred free queue must promote slots only after 2 EndFrame calls.
	if s.MaskAtlas.FreeCount() != 0 {
		t.Fatalf("expected 0 immediately reusable slots, got %d", s.MaskAtlas.FreeCount())
	}
	s.EndFrame()
	s.EndFrame()
	if s.MaskAtlas.FreeCount() == 0 {
		t.Fatal("expected freed slots promoted into MaskAtlas after 2 frames")
	}
}

func TestWrapFromShapedCJKAndRichText(t *testing.T) {
	s := newSystem()
	if _, ok := s.engine().(shapingKeeper); !ok {
		t.Skip("requires native shaping engine")
	}
	// Case 1: Pure Chinese
	cjk := "窗口布局渲染滚动更新阴影光标内存线程信号位图笔画栏目编辑器内核高性能排版引擎测试"
	// Case 2: Mixed CJK + English
	mixed := "这是 MyGo 文本引擎的宽度无关 Shaping 缓存测试，支持 multi-pane drag resize 快速重折！"
	// Case 3: Multi-span RichText (bold + inline code + BaselineShift)
	richText := "请检查 internal/text/wrap_cache.go 中的 shapedParaCache 实现以及中文混排折行效果。"
	richSpans := EncodeSpans([]Span{
		{End: 4},
		{End: 31, Family: "monospace", Size: 12, BaselineShift: -0.5, PaddingX: 3},
		{End: 35},
		{End: 50, Weight: 700},
		{End: len([]rune(richText))},
	})

	cases := []struct {
		name  string
		text  string
		spans string
		lang  string
	}{
		{"cjk", cjk, "", "zh-Hans"},
		{"mixed", mixed, "", "zh-Hans"},
		{"richtext", richText, richSpans, "zh-Hans"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s.shapedParas = nil
			widths := []float32{220, 160, 300, 140, 260}
			for _, w := range widths {
				l := s.Layout(Params{Text: tc.text, Spans: tc.spans, Width: w, Style: Style{Size: 13, Lang: tc.lang}})
				if len(l.Lines) == 0 {
					t.Fatalf("width %v produced 0 lines", w)
				}
				// Verify every rune is covered once in order.
				end := 0
				for i, line := range l.Lines {
					if line.Start != end {
						t.Fatalf("width %v line %d starts at %d, want %d", w, i, line.Start, end)
					}
					if line.End < line.Start {
						t.Fatalf("width %v line %d invalid range [%d,%d)", w, i, line.Start, line.End)
					}
					end = line.End
				}
				if end != len(l.Runes) {
					t.Fatalf("width %v covered %d/%d runes", w, end, len(l.Runes))
				}
			}
			if s.shapedParas == nil || s.shapedParas.misses != 1 || s.shapedParas.hits != uint64(len(widths)-1) {
				var hits, misses uint64
				if s.shapedParas != nil {
					hits, misses = s.shapedParas.hits, s.shapedParas.misses
				}
				t.Fatalf("shapedParas hits=%d misses=%d, want hits=%d misses=1", hits, misses, len(widths)-1)
			}
		})
	}
}

func BenchmarkLayoutResizeMixedCJK(b *testing.B) {
	s := newSystem()
	words := strings.Fields("窗口 window 按钮 button 布局 layout 渲染 render 滚动 scroll 更新 update 阴影 shadow 光标 cursor 内存 memory 线程 thread")
	var paragraphs []string
	for i := range 40 {
		var p strings.Builder
		for j := range 60 {
			p.WriteString(words[(i*7+j*j*3+j)%len(words)])
			if j%3 == 0 {
				p.WriteByte(' ')
			}
		}
		paragraphs = append(paragraphs, p.String())
	}
	width := float32(450)
	b.ReportAllocs()
	for b.Loop() {
		if width++; width > 750 {
			width = 450
		}
		for _, p := range paragraphs {
			s.Layout(Params{Text: p, Width: width, Style: Style{Size: 13, Lang: "zh-Hans"}})
		}
		s.EndFrame()
	}
}

func BenchmarkLayoutResizeRichText(b *testing.B) {
	s := newSystem()
	type item struct {
		text  string
		spans string
	}
	var items []item
	for i := range 40 {
		t := fmt.Sprintf("段落 %d：调用 internal/text/wrap_cache.go 中的 shapedParaCache 完成中文与 English 混排的多宽重折优化，避免穿透原生 Shaping 引擎。", i)
		n := len([]rune(t))
		sp := EncodeSpans([]Span{
			{End: 8, Weight: 700},
			{End: 38, Family: "monospace", Size: 12, BaselineShift: -0.5, PaddingX: 2},
			{End: 42},
			{End: 58, Weight: 600},
			{End: n},
		})
		items = append(items, item{t, sp})
	}
	width := float32(450)
	b.ReportAllocs()
	for b.Loop() {
		if width++; width > 750 {
			width = 450
		}
		for _, it := range items {
			s.Layout(Params{Text: it.text, Spans: it.spans, Width: width, Style: Style{Size: 13, Lang: "zh-Hans"}})
		}
		s.EndFrame()
	}
}
