package markdown

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// TestRevealIdleResetNoFirstFrameDump verifies that waiting idle after a chunk
// finishes revealing does not bill idle network time into dt when the next
// chunk arrives (which previously dumped 55-80% of the chunk in a single frame).
func TestRevealIdleResetNoFirstFrameDump(t *testing.T) {
	chunk := strings.Repeat("字", 30) // 90 UTF-8 bytes
	text := chunk
	var st *viewState
	opts := &Options{
		Reveal: &Reveal{
			Unit:    ByWord,
			CatchUp: 220 * time.Millisecond,
			Fade:    145 * time.Millisecond,
		},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		el := Stream(c, text, opts)
		st = *ui.Local(el, stateKey{}, newState)
	}, 600, 400)

	// Drain chunk 1 completely + let fade finish, then sit idle 75ms (< old 100ms maxDT).
	for range 40 {
		tt.Advance(16 * time.Millisecond)
		if st.reveal.shown >= len(text) && !st.reveal.fading() {
			break
		}
	}
	if st.reveal.shown != len(text) {
		t.Fatalf("chunk 1 did not finish revealing: shown=%d len=%d", st.reveal.shown, len(text))
	}
	tt.Advance(75 * time.Millisecond)

	// Chunk 2 arrives after 75ms idle wait.
	before := st.reveal.shown
	text += chunk
	tt.Frame()
	firstFrameBytes := st.reveal.shown - before
	if firstFrameBytes > 24 {
		t.Fatalf("first frame after idle dumped %d bytes (want <= 24); idle dt leaked into reveal", firstFrameBytes)
	}
}

// TestRevealBurstyCadenceSmoothness verifies that bursty upstream delivery
// (e.g. 20-30 CJK chars every 300-400ms) paces smoothly without repeated
// long stop-start stalls or single-frame dumps.
func TestRevealBurstyCadenceSmoothness(t *testing.T) {
	cases := []struct {
		name         string
		chunkChars   int
		interval     time.Duration
		chunks       int
		maxAllowedMs float64
		maxBurstB    int
	}{
		{"cjk_20chars_300ms", 20, 300 * time.Millisecond, 8, 85, 24},
		{"cjk_30chars_400ms", 30, 400 * time.Millisecond, 8, 85, 24},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			unit := strings.Repeat("测", tc.chunkChars)
			text := unit
			streaming := true
			var st *viewState
			opts := &Options{
				Reveal: &Reveal{
					Unit:    ByWord,
					CatchUp: 220 * time.Millisecond,
					Fade:    145 * time.Millisecond,
				},
			}
			tt := ui.NewTester(func(c *ui.Context) {
				var el ui.Element
				if streaming {
					el = Stream(c, text, opts)
				} else {
					el = View(c, text, opts)
				}
				st = *ui.Local(el, stateKey{}, newState)
			}, 600, 400)

			const step = 16 * time.Millisecond
			prevShown := st.reveal.shown
			lastAdvanceAt := tt.Now()
			var maxGap time.Duration
			maxBurst := 0
			steadyStart := tt.Now().Add(tc.interval) // skip initial cold-start chunk
			nextChunkAt := tt.Now().Add(tc.interval)
			sent := 1

			for sent < tc.chunks {
				tt.Advance(step)
				now := tt.Now()
				if !now.Before(nextChunkAt) {
					text += unit
					sent++
					nextChunkAt = nextChunkAt.Add(tc.interval)
					tt.Frame()
				}
				if st.reveal.shown > prevShown {
					burst := st.reveal.shown - prevShown
					if !now.Before(steadyStart) {
						if gap := now.Sub(lastAdvanceAt); gap > maxGap {
							maxGap = gap
						}
						if burst > maxBurst {
							maxBurst = burst
						}
					}
					prevShown = st.reveal.shown
					lastAdvanceAt = now
				}
			}
			// Finish stream and verify tail drains promptly.
			streaming = false
			doneAt := tt.Now()
			tt.Frame()
			for range 60 {
				if st.reveal.revealed() {
					break
				}
				tt.Advance(step)
			}
			if !st.reveal.revealed() {
				t.Fatalf("stream never finished revealing: shown=%d/%d", st.reveal.shown, len(text))
			}
			if tailDur := tt.Now().Sub(doneAt); tailDur > 750*time.Millisecond {
				t.Fatalf("tail drain took too long after completion: %v", tailDur)
			}
			if float64(maxGap.Milliseconds()) > tc.maxAllowedMs {
				t.Fatalf("steady-state reveal stalled for %v (max allowed %.0fms)", maxGap, tc.maxAllowedMs)
			}
			if maxBurst > tc.maxBurstB {
				t.Fatalf("steady-state single-frame burst %dB exceeds %dB", maxBurst, tc.maxBurstB)
			}
		})
	}
}

// TestRevealLocalizedStreamingEditDoesNotSnapTail verifies that an in-place
// localized rewrite during active streaming (such as a file reference rewriting
// into a markdown link) adjusts shown smoothly without snapping buffered tail text.
func TestRevealLocalizedStreamingEditDoesNotSnapTail(t *testing.T) {
	text := "Updated desktop/app/internal/threadview/thread_rows.go"
	var st *viewState
	opts := &Options{
		Reveal: &Reveal{
			Unit:    ByWord,
			CatchUp: 220 * time.Millisecond,
			Fade:    145 * time.Millisecond,
		},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		el := Stream(c, text, opts)
		st = *ui.Local(el, stateKey{}, newState)
	}, 600, 400)

	for range 30 {
		tt.Advance(16 * time.Millisecond)
		if st.reveal.shown >= len(text) {
			break
		}
	}
	if st.reveal.shown != len(text) {
		t.Fatalf("initial path did not finish revealing: %d/%d", st.reveal.shown, len(text))
	}

	// File reference rewrites in-place while a large chunk of new prose arrives.
	rewrittenPrefix := "Updated [thread_rows.go](selun-file:desktop/app/internal/threadview/thread_rows.go?scope=workspace)"
	tail := " and here are many additional words that should continue revealing smoothly word by word without snapping all at once."
	text = rewrittenPrefix + tail
	tt.Frame()

	if st.reveal.shown >= len(text) {
		t.Fatalf("localized file-ref rewrite snapped entire buffered tail: shown=%d len=%d", st.reveal.shown, len(text))
	}
	if st.reveal.shown < len(rewrittenPrefix) {
		t.Fatalf("expected rewritten prefix to stay revealed: shown=%d prefix=%d", st.reveal.shown, len(rewrittenPrefix))
	}

	// Also verify Case 1b: rewrite happens strictly BEFORE shown (with already-revealed text after it).
	text2 := "Check a/main.go and keep reading"
	var st2 *viewState
	tt2 := ui.NewTester(func(c *ui.Context) {
		el := Stream(c, text2, opts)
		st2 = *ui.Local(el, stateKey{}, newState)
	}, 600, 400)
	for range 30 {
		tt2.Advance(16 * time.Millisecond)
		if st2.reveal.shown >= len(text2) {
			break
		}
	}
	rewritten2 := "Check [main.go](selun-file:a/main.go?scope=workspace) and keep reading"
	extra2 := " plenty more newly arrived streaming text that must still pace smoothly."
	text2 = rewritten2 + extra2
	tt2.Frame()
	if st2.reveal.shown >= len(text2) {
		t.Fatalf("pre-frontier rewrite snapped buffered tail: shown=%d len=%d", st2.reveal.shown, len(text2))
	}
	if st2.reveal.shown < len(rewritten2) {
		t.Fatalf("pre-frontier rewrite lost revealed tail after link: shown=%d want>=%d", st2.reveal.shown, len(rewritten2))
	}
}

// TestRevealFadeHookInCustomBlock verifies that Options.Block callbacks can
// read the active view's fade functions and transient flag via RevealFade.
func TestRevealFadeHookInCustomBlock(t *testing.T) {
	text := "Hello streaming custom block text with plenty of words."
	streaming := true
	var sawFade bool
	var sawRange bool
	var sawTransient bool
	var minAlpha float32 = 1.0

	opts := &Options{
		Reveal: &Reveal{
			Unit:    ByWord,
			CatchUp: 200 * time.Millisecond,
			Fade:    150 * time.Millisecond,
		},
		Block: func(c *ui.Context, d *parser.Document, i int) bool {
			b := d.Block(i)
			if b.Kind != parser.Paragraph {
				return false
			}
			at, over, transient := RevealFade(c)
			if at != nil {
				sawFade = true
				if a := at(max(b.End-1, b.Start)); a < minAlpha {
					minAlpha = a
				}
			}
			if over != nil {
				sawRange = true
			}
			if transient {
				sawTransient = true
			}
			return false
		},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		if streaming {
			Stream(c, text, opts)
		} else {
			View(c, text, opts)
		}
	}, 600, 400)
	tt.Advance(16 * time.Millisecond)

	if !sawFade || !sawRange || !sawTransient {
		t.Fatalf("RevealFade hook missing state: fade=%v range=%v transient=%v", sawFade, sawRange, sawTransient)
	}
	if minAlpha >= 1.0 {
		t.Fatalf("expected freshly revealed byte to have alpha < 1.0, got %.2f", minAlpha)
	}

	// Outside a markdown build, RevealFade must return zero values cleanly.
	var outAt func(int) float32
	var outOver func(int, int) (float32, bool)
	var outTrans bool
	ui.NewTester(func(c *ui.Context) {
		outAt, outOver, outTrans = RevealFade(c)
	}, 100, 100)
	if outAt != nil || outOver != nil || outTrans {
		t.Fatalf("expected zero values from RevealFade outside markdown build")
	}
}

// TestRevealLongTokenDebtDoesNotStall verifies that snapping over a long
// unbreakable token (e.g. a URL) caps carry debt instead of freezing subsequent
// words for >150ms.
func TestRevealLongTokenDebtDoesNotStall(t *testing.T) {
	url := "https://example.com/very/long/path/segment/with/many/characters/index.html"
	text := "a " + url + " next word here"
	var st *viewState
	opts := &Options{
		Reveal: &Reveal{
			Unit:    ByWord,
			CatchUp: 250 * time.Millisecond,
			Fade:    145 * time.Millisecond,
		},
	}
	tt := ui.NewTester(func(c *ui.Context) {
		el := Stream(c, text, opts)
		st = *ui.Local(el, stateKey{}, newState)
	}, 600, 400)

	// Feed a second tiny chunk after a slow gap so EWMA rate settles low (~60-80 B/s).
	tt.Advance(320 * time.Millisecond)
	text += " more words arriving steadily"
	tt.Frame()

	prevShown := st.reveal.shown
	stallFrames := 0
	maxStallFrames := 0
	for range 80 {
		tt.Advance(16 * time.Millisecond)
		if st.reveal.shown >= len(text) {
			break
		}
		if st.reveal.shown > prevShown {
			stallFrames = 0
			prevShown = st.reveal.shown
		} else {
			stallFrames++
			if stallFrames > maxStallFrames {
				maxStallFrames = stallFrames
			}
		}
	}
	if st.reveal.shown != len(text) {
		t.Fatalf("did not finish revealing: %d/%d", st.reveal.shown, len(text))
	}
	// Max debt is capped at ~100ms (~7 frames at 16ms).
	if maxStallFrames > 10 {
		t.Fatalf("long URL token caused excessive stall of %d frames (%v)", maxStallFrames, time.Duration(maxStallFrames)*16*time.Millisecond)
	}
}

// TestRevealEditRemapEdgeCases covers PR review regressions:
//  1. Pre-frontier link rewrite >512B behind shown does not roll shown backward.
//  2. Duplicate earlier lines do not pull shown backward on localized edits.
//  3. Unrelated document replacement (cp == 0 or non-matching link) is not
//     misclassified as a localized streaming edit.
//  4. Slow chunks (>revealMaxGapSample) on a long doc do not scale rate by total target length.
func TestRevealEditRemapEdgeCases(t *testing.T) {
	t.Run("far_pre_frontier_link_rewrite_preserves_shown", func(t *testing.T) {
		body := strings.Repeat("repeated prose line for spacing.\n", 22) // >700B
		prevSrc := "See a/main.go and " + body + "unique tail marker end."
		rewritten := "See [main.go](selun-file:a/main.go?scope=workspace) and " + body + "unique tail marker end."
		src := rewritten + " brand new streaming suffix words."
		mapped, cp, ok := remapStreamingEdit(prevSrc, len(prevSrc), src)
		if !ok {
			t.Fatal("expected far pre-frontier link rewrite to remap")
		}
		if cp != 4 {
			t.Fatalf("cp = %d, want 4", cp)
		}
		if mapped != len(rewritten) {
			t.Fatalf("mapped = %d, want %d (must not roll back to afterLink)", mapped, len(rewritten))
		}
	})

	t.Run("duplicate_lines_anchor_picks_nearest_to_prevShown", func(t *testing.T) {
		dup := "| a | b | c |\n| --- | --- | --- |\n"
		prevSrc := "Head a/x.go\n" + dup + "middle section\n" + dup
		rewritten := "Head [x.go](selun-file:a/x.go)\n" + dup + "middle section\n" + dup
		src := rewritten + "more rows"
		mapped, _, ok := remapStreamingEdit(prevSrc, len(prevSrc), src)
		if !ok {
			t.Fatal("expected duplicate-line rewrite to remap")
		}
		if mapped != len(rewritten) {
			t.Fatalf("mapped = %d, want %d (pulled back to earlier duplicate)", mapped, len(rewritten))
		}
	})

	t.Run("unrelated_document_replacement_returns_false", func(t *testing.T) {
		// Case A: cp == 0 with coincidentally shared short CJK suffix.
		prev := "这是旧文档的内容，好的"
		next := "全新不同的回复开始，好的，后面还有很多新文字"
		if mapped, _, ok := remapStreamingEdit(prev, len(prev), next); ok {
			t.Fatalf("zero-prefix document replacement misclassified as edit: mapped=%d", mapped)
		}

		// Case B: shared heading prefix, but completely new body starting with a link.
		prev2 := "# Summary\n\n" + strings.Repeat("old body text line\n", 10)
		next2 := "# Summary\n\n[NewDoc](https://example.com) completely different text here"
		if mapped, _, ok := remapStreamingEdit(prev2, len(prev2), next2); ok {
			t.Fatalf("shared-prefix document replacement misclassified as link rewrite: mapped=%d", mapped)
		}
	})

	t.Run("slow_chunk_after_long_pause_does_not_dump_by_total_length", func(t *testing.T) {
		text := strings.Repeat("initial long document prose words here. ", 45) // 1800B
		var st *viewState
		opts := &Options{
			Reveal: &Reveal{
				Unit:    ByWord,
				CatchUp: 250 * time.Millisecond,
				Fade:    145 * time.Millisecond,
			},
		}
		tt := ui.NewTester(func(c *ui.Context) {
			el := Stream(c, text, opts)
			st = *ui.Local(el, stateKey{}, newState)
		}, 600, 400)

		// Finish revealing the initial 1800B document.
		for range 80 {
			tt.Advance(16 * time.Millisecond)
			if st.reveal.shown >= len(text) {
				break
			}
		}
		if st.reveal.shown != len(text) {
			t.Fatalf("initial text did not finish: %d/%d", st.reveal.shown, len(text))
		}
		// Pause longer than revealMaxGapSample so ewmaRate stays 0.
		tt.Advance(2 * time.Second)
		baseLen := len(text)
		chunk := "This sixty byte slow chunk should pace smoothly across frames."
		text += chunk
		tt.Frame()

		firstFrameDelta := st.reveal.shown - baseLen
		if firstFrameDelta >= len(chunk) {
			t.Fatalf("slow chunk after long pause dumped in single frame: %d/%d bytes (ewmaRate=%.1f)", firstFrameDelta, len(chunk), st.reveal.ewmaRate)
		}
	})
}
