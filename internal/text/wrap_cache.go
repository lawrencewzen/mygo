package text

import (
	"hash/maphash"
	"math"
	"slices"
	"unicode"
	"unsafe"

	"github.com/go-text/typesetting/segmenter"
)

// Width-independent two-level shaping cache.
//
// wrap_windows.go and wrap_darwin.go already keep unwrapped lines for plain
// single-span Latin text. CJK, mixed CJK+Latin, and multi-span RichText
// previously bypassed that fast path and penetrated DirectWrite/CoreText on
// every resize width.
//
// shapedParaCache caches the unwrapped glyph sequence + UAX#14 break
// opportunities keyed strictly without Width, then performs pure-Go greedy
// line wrapping across arbitrary widths.

const (
	maxShapedParas     = 4096
	maxShapedParaBytes = 16 << 20
	maxShapedParaRunes = 16384
)

type shapedParaKey struct {
	style     Style
	lang      string
	textHash  uint64
	spansHash uint64
	textLen   int
	spansLen  int
}

type shapedPara struct {
	runes  []rune
	spans  []Span
	glyphs []Glyph
	// pens has len(glyphs)+1 entries with cumulative logical advance.
	pens []float64
	// breakBefore[k] reports whether a line may break before glyph k.
	breakBefore []bool
	// isSpace[k] reports whether glyph k is trimmable ASCII space.
	isSpace []bool
	// spanIdx[k] is the span index for glyph k when len(spans) > 0.
	spanIdx []int
	// fonts holds the distinct *Font pointers referenced by glyphs, for fast
	// eviction when fonts are evicted via LRU.
	fonts []*Font
	// bytes is the approximate retained memory size.
	bytes int
	// failed marks paragraphs where native shaping cannot be re-wrapped in
	// pure Go, still storing runes/spans to guard against hash collisions.
	failed bool
	// padPrefix holds cumulative internal span-transition padding when padded.
	padPrefix []float64
}

type shapedParaCache struct {
	seed   maphash.Seed
	lru    lruMap[shapedParaKey, *shapedPara]
	bytes  int
	seg    segmenter.Segmenter
	breaks []bool
	// hits / misses are exposed for tests and benchmarks.
	hits, misses uint64
}

func newShapedParaCache() *shapedParaCache {
	return &shapedParaCache{
		seed: maphash.MakeSeed(),
		lru:  newLRUMap[shapedParaKey, *shapedPara](maxShapedParas),
	}
}

func (c *shapedParaCache) clear() {
	c.lru.clear()
	c.bytes = 0
}

func (c *shapedParaCache) dropFonts(evicted map[*Font]struct{}) {
	if len(evicted) == 0 || c.lru.len() == 0 {
		return
	}
	c.lru.deleteIf(func(_ shapedParaKey, sp *shapedPara) bool {
		if sp == nil {
			return false
		}
		for _, f := range sp.fonts {
			if _, ok := evicted[f]; ok {
				c.bytes -= sp.bytes
				return true
			}
		}
		return false
	})
}

func (c *shapedParaCache) put(k shapedParaKey, sp *shapedPara) {
	if sp != nil && sp.bytes > maxShapedParaBytes/4 {
		return
	}
	if old, ok := c.lru.delete(k); ok && old != nil {
		c.bytes -= old.bytes
	}
	addBytes := 0
	if sp != nil {
		addBytes = sp.bytes
	}
	for c.lru.len() > 0 && c.bytes+addBytes > maxShapedParaBytes {
		if _, old, ok := c.lru.evictOldest(); ok && old != nil {
			c.bytes -= old.bytes
		}
	}
	if _, old, evicted := c.lru.put(k, sp); evicted && old != nil {
		c.bytes -= old.bytes
	}
	c.bytes += addBytes
}

func (c *shapedParaCache) makeKey(runes []rune, style Style, spans []Span) shapedParaKey {
	var sh uint64
	if len(spans) > 0 {
		var h maphash.Hash
		h.SetSeed(c.seed)
		for i := range spans {
			sp := &spans[i]
			var buf [48]byte
			putU64 := func(off int, v uint64) {
				buf[off] = byte(v)
				buf[off+1] = byte(v >> 8)
				buf[off+2] = byte(v >> 16)
				buf[off+3] = byte(v >> 24)
				buf[off+4] = byte(v >> 32)
				buf[off+5] = byte(v >> 40)
				buf[off+6] = byte(v >> 48)
				buf[off+7] = byte(v >> 56)
			}
			putU64(0, uint64(sp.End))
			putU64(8, uint64(math.Float32bits(sp.Size))|uint64(sp.Weight)<<32)
			var flags uint64
			if sp.Italic {
				flags |= 1
			}
			if sp.SpacingSet {
				flags |= 2
			}
			putU64(16, flags|uint64(math.Float32bits(sp.LetterSpacing))<<32)
			putU64(24, uint64(math.Float32bits(sp.BaselineShift))|uint64(math.Float32bits(sp.PaddingX))<<32)
			putU64(32, uint64(math.Float32bits(sp.PaddingStart))|uint64(math.Float32bits(sp.ObjectWidth))<<32)
			putU64(40, uint64(math.Float32bits(sp.ObjectHeight))|uint64(math.Float32bits(sp.ObjectDescent))<<32)
			h.Write(buf[:])
			h.WriteString(sp.Family)
			h.WriteByte(0)
			h.WriteString(sp.Lang)
			h.WriteByte(0)
			h.WriteString(sp.Features)
			h.WriteByte(0)
		}
		sh = h.Sum64()
	}
	return shapedParaKey{
		style:     style,
		lang:      style.Lang,
		textHash:  textHash(c.seed, runes),
		spansHash: sh,
		textLen:   len(runes),
		spansLen:  len(spans),
	}
}

// isCJKRune reports whether r is a Han ideograph, Kana, Hangul syllable, or
// CJK punctuation/fullwidth form.
func isCJKRune(r rune) bool {
	return (r >= 0x2E80 && r <= 0x2FFF) || // CJK Radicals / Kangxi
		(r >= 0x3000 && r <= 0x30FF) || // CJK Symbols, Hiragana, Katakana
		(r >= 0x3400 && r <= 0x4DBF) || // CJK Ext A
		(r >= 0x4E00 && r <= 0x9FFF) || // CJK Unified Ideographs
		(r >= 0xAC00 && r <= 0xD7AF) || // Hangul Syllables
		(r >= 0xF900 && r <= 0xFAFF) || // CJK Compatibility Ideographs
		(r >= 0xFF00 && r <= 0xFFEF) || // Fullwidth forms
		(r >= 0x20000 && r <= 0x2FFFF) // CJK Ext B-F
}

// isSimpleWrapRune reports whether r can safely participate in pure-Go line
// wrapping from a single unwrapped shaping pass (no RTL/BiDi, no Indic/SE-Asian
// complex shaping, no combining/spacing marks, no format/control characters).
func isSimpleWrapRune(r rune) bool {
	switch {
	case r < 0x20 || r == 0x7F || r == 0x85 || r == 0x2028 || r == 0x2029:
		return false
	case r >= 0x0590 && r <= 0x08FF: // Hebrew, Arabic, Syriac, Thaana, etc.
		return false
	case r >= 0x0900 && r <= 0x109F: // Indic, Myanmar, etc.
		return false
	case r >= 0x1780 && r <= 0x17FF: // Khmer
		return false
	case r >= 0x200B && r <= 0x200F: // ZWSP/ZWNJ/ZWJ/LRM/RLM
		return false
	case r >= 0x202A && r <= 0x202E: // BiDi embeddings/overrides
		return false
	case r >= 0x2066 && r <= 0x2069: // BiDi isolates
		return false
	case r >= 0xFB1D && r <= 0xFEFF: // Presentation forms, variation selectors, BOM
		return false
	case r >= 0xFE00 && r <= 0xFE0F:
		return false
	case r > 0xFFFF && !isCJKRune(r): // skip emoji/ZWJ sequences safely
		return false
	}
	if r >= 0x0300 && r <= 0x036F { // combining diacriticals
		return false
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Cf, r) {
		return false
	}
	return true
}

// canWrapFromShaped reports whether text can use the width-independent
// two-level shaping cache. Plain single-span Latin stays on the backends'
// fuzz-verified wrapWhole/wrapKept paths.
func canWrapFromShaped(runes []rune, style Style, spans []Span, rtl, wholeWords bool, hy *hyphens) bool {
	if len(runes) == 0 || len(runes) > maxShapedParaRunes {
		return false
	}
	if rtl || hy != nil || style.tabStop > 0 || style.Features != "" || keepsAnyWords(style.Lang, spans) {
		return false
	}
	// Let backends' exact-verified wrapWhole/wrapKept handle plain single-span Latin.
	if len(spans) == 0 && !wholeWords && style.LetterSpacing == 0 && plainLatin(runes) && !languageShapes(runes, style.Lang) {
		return false
	}
	for _, sp := range spans {
		if sp.ObjectWidth > 0 || sp.Features != "" {
			return false
		}
	}
	for _, r := range runes {
		if !isSimpleWrapRune(r) {
			return false
		}
	}
	return true
}

// wrapFromShaped wraps runes from the width-independent shapedParaCache if
// eligible, returning nil to fall back to the native engine's shaper.
func (s *System) wrapFromShaped(runes []rune, style Style, spans []Span, width, indent float32, rtl, wholeWords bool, hy *hyphens) []shapedLine {
	if width <= 0 {
		return nil
	}
	e := s.engine()
	// Only activate on native shaping engines (DirectWrite, CoreText, etc.),
	// leaving stubEngine test mocks untouched.
	if _, ok := e.(shapingKeeper); !ok {
		return nil
	}
	if !canWrapFromShaped(runes, style, spans, rtl, wholeWords, hy) {
		return nil
	}
	if s.shapedParas == nil {
		s.shapedParas = newShapedParaCache()
	}
	c := s.shapedParas
	key := c.makeKey(runes, style, spans)
	sp, ok := c.lru.get(key)
	if !ok || !slices.Equal(sp.runes, runes) || !slices.Equal(sp.spans, spans) {
		c.misses++
		sp = c.build(e, runes, style, spans)
		if sp == nil {
			// Negative cache keeps runes/spans so hash collisions never alias.
			sp = &shapedPara{
				runes:  slices.Clone(runes),
				spans:  slices.Clone(spans),
				failed: true,
				bytes:  int(unsafe.Sizeof(shapedPara{})) + len(runes)*4 + len(spans)*int(unsafe.Sizeof(Span{})),
			}
		}
		c.put(key, sp)
	} else {
		c.hits++
	}
	if sp == nil || sp.failed {
		return nil
	}
	return c.wrap(e, sp, width, indent, wholeWords)
}

func (c *shapedParaCache) build(e engine, runes []rune, style Style, spans []Span) *shapedPara {
	lines := e.shape(runes, style, spans, 0, false, false)
	if len(lines) != 1 || len(lines[0].runs) == 0 {
		return nil
	}
	totalGlyphs := 0
	for _, run := range lines[0].runs {
		totalGlyphs += len(run.glyphs)
	}
	if totalGlyphs == 0 {
		return nil
	}
	glyphs := make([]Glyph, 0, totalGlyphs)
	pens := make([]float64, totalGlyphs+1)
	isSpace := make([]bool, totalGlyphs)
	var spanIdx []int
	if len(spans) > 0 {
		spanIdx = make([]int, totalGlyphs)
	}
	var fonts []*Font
	prevCluster := -1
	pen := float64(0)
	prevEnd := float32(0)
	for _, run := range lines[0].runs {
		for _, g := range run.glyphs {
			if g.RTL || g.Y != 0 || g.Font == nil || g.Object {
				return nil
			}
			if g.Cluster < 0 || g.Cluster >= len(runes) || g.Cluster < prevCluster {
				return nil
			}
			// Bail out to native shaping if a glyph has a genuine GPOS/optical
			// X offset (comparing locally against prevEnd avoids float32 drift
			// on long lines).
			if len(glyphs) > 0 && math.Abs(float64(g.X-prevEnd)) > 1e-2 {
				return nil
			}
			prevEnd = g.X + g.Advance
			prevCluster = g.Cluster
			idx := len(glyphs)
			glyphs = append(glyphs, g)
			pens[idx] = pen
			pen += float64(g.Advance)
			isSpace[idx] = hangs(runes[g.Cluster])
			if spanIdx != nil {
				spanIdx[idx] = spanIndex(spans, g.Cluster)
			}
			if !slices.Contains(fonts, g.Font) {
				fonts = append(fonts, g.Font)
			}
		}
	}
	pens[len(glyphs)] = pen

	// Precompute cumulative internal span-transition padding in O(N) when padded.
	var padPrefix []float64
	if spanIdx != nil && padded(spans) {
		padPrefix = make([]float64, len(glyphs))
		for i := 1; i < len(glyphs); i++ {
			padPrefix[i] = padPrefix[i-1]
			if spanIdx[i] != spanIdx[i-1] {
				padPrefix[i] += float64(padEnd(spans, spanIdx[i-1]) + padBegin(spans, spanIdx[i]))
			}
		}
	}

	// Compute UAX#14 break opportunities once for the entire paragraph.
	c.breaks = lineBreaks(&c.seg, c.breaks, runes)
	breakBefore := make([]bool, len(glyphs))
	for i := 1; i < len(glyphs); i++ {
		cl := glyphs[i].Cluster
		if cl > glyphs[i-1].Cluster && cl < len(c.breaks) && c.breaks[cl] {
			breakBefore[i] = true
		}
	}

	bytes := int(unsafe.Sizeof(shapedPara{})) +
		len(runes)*4 +
		len(spans)*int(unsafe.Sizeof(Span{})) +
		len(glyphs)*int(unsafe.Sizeof(Glyph{})) +
		len(pens)*8 +
		len(breakBefore) +
		len(isSpace) +
		len(spanIdx)*int(unsafe.Sizeof(int(0))) +
		len(fonts)*int(unsafe.Sizeof((*Font)(nil))) +
		len(padPrefix)*8
	return &shapedPara{
		runes:       slices.Clone(runes),
		spans:       slices.Clone(spans),
		glyphs:      glyphs,
		pens:        pens,
		breakBefore: breakBefore,
		isSpace:     isSpace,
		spanIdx:     spanIdx,
		fonts:       fonts,
		bytes:       bytes,
		padPrefix:   padPrefix,
	}
}

// rangePadO1 returns the total horizontal padding (including line start/end
// padding) for glyph range [a, b) in O(1) using precomputed prefix sums.
func (sp *shapedPara) rangePadO1(a, b int) float64 {
	if a >= b || len(sp.padPrefix) == 0 {
		return 0
	}
	return float64(padBegin(sp.spans, sp.spanIdx[a])+padEnd(sp.spans, sp.spanIdx[b-1])) + (sp.padPrefix[b-1] - sp.padPrefix[a])
}

func (c *shapedParaCache) wrap(e engine, sp *shapedPara, width, indent float32, wholeWords bool) []shapedLine {
	n := len(sp.glyphs)
	nRunes := len(sp.runes)
	pads := len(sp.padPrefix) > 0
	limit0 := float64(width) + 1e-3
	if indent > 0 {
		limit0 = float64(max(width-indent, 1)) + 1e-3
	}

	// Fast path: whole paragraph fits on a single line.
	totalPad := float64(0)
	if pads {
		totalPad = sp.rangePadO1(0, n)
	}
	if sp.pens[n]+totalPad <= limit0 {
		return []shapedLine{emitShapedLine(sp, 0, n, 0, nRunes, 0)}
	}

	var lines []shapedLine
	for start := 0; start < n; {
		limit := float64(width) + 1e-3
		if len(lines) == 0 && indent > 0 {
			limit = float64(max(width-indent, 1)) + 1e-3
		}
		pen0 := sp.pens[start]
		bestEnd := -1
		// Scan forward tracking the last valid break opportunity whose visible
		// (space-trimmed) width fits within limit.
		end := start
		for i := start; i < n; i++ {
			if i > start && sp.breakBefore[i] {
				trim := i
				for trim > start && sp.isSpace[trim-1] {
					trim--
				}
				visPad := float64(0)
				if pads {
					visPad = sp.rangePadO1(start, trim)
				}
				if sp.pens[trim]-pen0+visPad <= limit {
					bestEnd = i
				} else {
					break
				}
			}
			end = i + 1
		}
		// Check if the remainder of the paragraph fits on this final line.
		if end == n {
			trim := n
			for trim > start && sp.isSpace[trim-1] {
				trim--
			}
			visPad := float64(0)
			if pads {
				visPad = sp.rangePadO1(start, trim)
			}
			if sp.pens[trim]-pen0+visPad <= limit {
				bestEnd = n
			}
		}

		next := bestEnd
		if next <= start {
			if wholeWords {
				// Keep the long word whole: break at the next break opportunity.
				next = n
				for i := start + 1; i < n; i++ {
					if sp.breakBefore[i] {
						next = i
						break
					}
				}
			} else {
				// Emergency cluster break when a single unbreakable word exceeds limit.
				next = start + 1
				prevCl := sp.glyphs[start].Cluster
				for i := start + 1; i < n; i++ {
					cl := sp.glyphs[i].Cluster
					if cl == prevCl {
						next = i + 1
						continue
					}
					prevCl = cl
					p := float64(0)
					if pads {
						p = sp.rangePadO1(start, i+1)
					}
					if sp.pens[i+1]-pen0+p > limit {
						break
					}
					next = i + 1
				}
			}
		}
		lStart := 0
		if start > 0 {
			lStart = sp.glyphs[start].Cluster
		}
		lEnd := nRunes
		if next < n {
			lEnd = sp.glyphs[next].Cluster
		}
		lines = append(lines, emitShapedLine(sp, start, next, lStart, lEnd, pen0))
		start = next
	}
	return lines
}

func emitShapedLine(sp *shapedPara, start, end, lStart, lEnd int, pen0 float64) shapedLine {
	glyphs := make([]Glyph, end-start)
	for i := start; i < end; i++ {
		g := sp.glyphs[i]
		g.X = float32(sp.pens[i] - pen0)
		glyphs[i-start] = g
	}
	var runs []shapedRun
	runStart := 0
	for i := 1; i <= len(glyphs); i++ {
		if i == len(glyphs) || glyphs[i].Font != glyphs[runStart].Font {
			rs := lStart
			if runStart > 0 {
				rs = glyphs[runStart].Cluster
			}
			re := lEnd
			if i < len(glyphs) {
				re = glyphs[i].Cluster
			}
			runs = append(runs, shapedRun{
				font:   glyphs[runStart].Font,
				start:  rs,
				end:    re,
				glyphs: glyphs[runStart:i:i],
			})
			runStart = i
		}
	}
	return shapedLine{start: lStart, end: lEnd, runs: runs}
}
