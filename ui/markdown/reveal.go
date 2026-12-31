package markdown

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/internal/text"
	"github.com/egoist/mygo/ui"
)

// Reveal is how Stream shows text as it comes: rather than in the bursts
// a network delivers, at an even pace that catches up with what came
// within CatchUp, a unit at a time, each fading in, as the chat apps show
// replies.
type Reveal struct {
	// Unit is what shows at a time: a word by default.
	Unit RevealUnit
	// CatchUp is how long text that came waits at most before it shows:
	// 250 ms when zero. Text comes in faster the more there is waiting.
	CatchUp time.Duration
	// Fade is how long text takes to fade in: 300 ms when zero, none when
	// negative, nor when the desktop asks for less motion.
	Fade time.Duration
	// MaxFPS caps how often reveal and fade redraws run while streaming:
	// 0 uses c.AnimationFrame() at display refresh rate; >0 paces redraws
	// with c.After(time.Second/time.Duration(MaxFPS)), while still rendering
	// immediately when new source text arrives.
	MaxFPS int
}

// RevealUnit is what Reveal shows at a time.
type RevealUnit uint8

const (
	// ByWord shows a word and the spaces after it at a time. In Chinese
	// and Japanese, written without spaces, each ideograph and kana is a
	// word.
	ByWord RevealUnit = iota
	// ByCharacter shows a character at a time.
	ByCharacter
	// BySentence shows a sentence at a time, once it is complete: up to
	// a period, a question or exclamation mark followed by a space, an
	// ideographic full stop, or the end of a line.
	BySentence
	// ByLine shows a line at a time, once it is complete.
	ByLine
	// ByParagraph shows a paragraph, a block between blank lines, at a
	// time, once it is complete.
	ByParagraph
	// AtOnce shows text as it comes, without pacing.
	AtOnce
)

// DefaultReveal is the Reveal of Stream without Options.Reveal.
var DefaultReveal = Reveal{}

// revealState is how much of the source a view shows, and since when
// what it shows came in.
type revealState struct {
	// revealing tells a stream being revealed, or done with text left to
	// reveal.
	revealing    bool
	src          string
	shown        int
	carry        float64
	burstBacklog int
	last         time.Time
	lastArrival  time.Time
	ewmaGap      float64
	ewmaRate     float64
	marks        []revealMark
	fade         time.Duration
}

// revealMark notes that the source from at on showed at time t.
type revealMark struct {
	at int
	t  time.Time
}

const (
	revealMinRate       = 60.0 // bytes/sec floor (~20 CJK chars/s or ~60 ASCII chars/s)
	revealFinishCatchUp = 180 * time.Millisecond
	revealMaxHorizon    = 550 * time.Millisecond
	revealMaxGapSample  = 1200 * time.Millisecond
	revealMaxDT         = 50 * time.Millisecond
)

func findNearestAnchor(window string, windowStart, prevShown int, prevSrc string, cp, minAnchor int) (int, bool) {
	rem := prevShown - cp
	if rem < minAnchor || len(window) < minAnchor {
		return 0, false
	}
	bestLen := min(rem, 32)
	for anchorLen := bestLen; anchorLen >= minAnchor; anchorLen-- {
		start := prevShown - anchorLen
		if !utf8.RuneStart(prevSrc[start]) {
			continue
		}
		anchor := prevSrc[start:prevShown]
		bestMapped := -1
		bestDist := 0
		for off := 0; off+anchorLen <= len(window); {
			idx := strings.Index(window[off:], anchor)
			if idx < 0 {
				break
			}
			mapped := windowStart + off + idx + anchorLen
			dist := mapped - prevShown
			if dist < 0 {
				dist = -dist
			}
			if bestMapped < 0 || dist < bestDist {
				bestMapped = mapped
				bestDist = dist
			}
			off += idx + 1
		}
		if bestMapped >= 0 {
			return bestMapped, true
		}
	}
	return 0, false
}

// remapStreamingEdit checks whether a non-prefix change in an active stream is
// a localized in-place rewrite (such as a file reference turning into a link or
// a completed line normalizing an emoji/formula) rather than a document
// replacement. When it is, it returns the adjusted shown offset in src so
// newly buffered text after the edit still reveals smoothly.
func remapStreamingEdit(prevSrc string, prevShown int, src string) (newShown int, cp int, ok bool) {
	if prevShown <= 0 || prevShown > len(prevSrc) || len(src) == 0 {
		return 0, 0, false
	}
	limit := min(prevShown, len(src))
	for cp < limit && prevSrc[cp] == src[cp] {
		cp++
	}
	for cp > 0 && ((cp < len(prevSrc) && !utf8.RuneStart(prevSrc[cp])) || (cp < len(src) && !utf8.RuneStart(src[cp]))) {
		cp--
	}

	// Case 1: rewrite turned a token at cp into a markdown link [label](dest).
	// Prefer locating the unchanged suffix near prevShown after linkEnd; only
	// fall back to snapping at afterLink when prevShown ended inside/at the
	// rewritten token itself on the same line.
	if cp < len(src) && src[cp] == '[' {
		if linkEnd := matchMarkdownLinkEnd(src[cp:min(len(src), cp+512)]); linkEnd > 0 {
			afterLink := cp + linkEnd
			minAnchor := 6
			if cp == 0 {
				minAnchor = 12
			}
			if afterLink < len(src) {
				searchEnd := min(len(src), max(afterLink, prevShown+linkEnd)+512)
				if mapped, found := findNearestAnchor(src[afterLink:searchEnd], afterLink, prevShown, prevSrc, cp, minAnchor); found {
					return mapped, cp, true
				}
			}
			if cp > 0 && prevShown-cp <= linkEnd+32 && strings.IndexByte(prevSrc[cp:prevShown], '\n') < 0 {
				return afterLink, cp, true
			}
		}
	}

	// Case 2: general rewrite strictly before prevShown with a shared prefix;
	// locate the unchanged suffix of prevSrc[:prevShown] nearest to prevShown.
	if cp > 0 && len(src)+32 >= len(prevSrc) {
		searchEnd := min(len(src), prevShown+512)
		if searchEnd > cp {
			if mapped, found := findNearestAnchor(src[cp:searchEnd], cp, prevShown, prevSrc, cp, 6); found {
				return mapped, cp, true
			}
		}
	}

	// Case 3: short frontier token rewrite (e.g. keycap/math normalized on newline)
	// with additional streaming text appended after it.
	if cp > 0 && prevShown-cp <= 16 && len(src) > prevShown {
		searchEnd := min(len(src), cp+64)
		win := src[cp:searchEnd]
		sp := strings.IndexByte(win, ' ')
		nl := strings.IndexByte(win, '\n')
		idx := -1
		switch {
		case sp >= 0 && nl >= 0:
			idx = min(sp, nl)
		case sp >= 0:
			idx = sp
		case nl >= 0:
			idx = nl
		}
		if idx >= 0 {
			return cp + idx + 1, cp, true
		}
	}

	return 0, 0, false
}

func matchMarkdownLinkEnd(s string) int {
	if len(s) < 4 || s[0] != '[' {
		return 0
	}
	depth := 1
	closeBracket := -1
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				closeBracket = i
			}
		}
		if closeBracket >= 0 {
			break
		}
	}
	if closeBracket < 0 || closeBracket+1 >= len(s) || s[closeBracket+1] != '(' {
		return 0
	}
	pDepth := 1
	for i := closeBracket + 2; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		switch s[i] {
		case '(':
			pDepth++
		case ')':
			pDepth--
			if pDepth == 0 {
				return i + 1
			}
		case '\n':
			return 0
		}
	}
	return 0
}

// step returns how much of src shows this frame, and whether more is to
// come in.
func (rs *revealState) step(c *ui.Context, src string, streaming bool, r *Reveal) (int, bool) {
	if r == nil {
		r = &DefaultReveal
	}
	now := c.Now()
	prevSrc := rs.src
	prevShown := rs.shown

	// Track upstream arrival cadence whenever new text is appended.
	if added := len(src) - len(prevSrc); added > 0 && streaming {
		if !rs.lastArrival.IsZero() {
			gap := now.Sub(rs.lastArrival)
			if gap >= time.Millisecond && gap <= revealMaxGapSample {
				gapSec := max(gap.Seconds(), 0.012)
				instRate := float64(added) / gapSec
				if rs.ewmaGap == 0 {
					rs.ewmaGap, rs.ewmaRate = gapSec, instRate
				} else {
					rs.ewmaGap = 0.7*rs.ewmaGap + 0.3*gapSec
					rs.ewmaRate = 0.7*rs.ewmaRate + 0.3*instRate
				}
			}
		}
		rs.lastArrival = now
	}

	// Text a stream left to reveal still comes in once it is done; other
	// text a finished view is given shows at once, as does an edit.
	edited := prevShown > len(src) || !strings.HasPrefix(src, prevSrc[:prevShown])
	if edited && streaming && rs.revealing {
		if mapped, cp, ok := remapStreamingEdit(prevSrc, prevShown, src); ok {
			shift := mapped - prevShown
			for idx := range rs.marks {
				if rs.marks[idx].at > cp {
					rs.marks[idx].at = min(max(rs.marks[idx].at+shift, cp), mapped)
				}
			}
			rs.shown = mapped
			prevShown = mapped
			edited = false
		}
	}
	pending := rs.revealing && prevShown < len(prevSrc) && !edited
	rs.src = src
	instant := c.Instant() || c.Preferences().ReduceMotion
	if instant || !streaming && !pending || r.Unit == AtOnce || edited {
		rs.shown, rs.last, rs.carry, rs.burstBacklog, rs.revealing = len(src), time.Time{}, 0, 0, streaming
		if !streaming || edited {
			rs.lastArrival, rs.ewmaGap, rs.ewmaRate = time.Time{}, 0, 0
		}
		if instant || r.Unit == AtOnce {
			rs.marks = rs.marks[:0]
		}
		return rs.shown, false
	}
	rs.revealing = true
	target := len(src)
	if streaming && r.Unit != ByWord && r.Unit != ByCharacter {
		// Only complete sentences, lines or paragraphs, while more is
		// coming.
		target = rs.shown
		for i := rs.shown; ; {
			e := unitEnd(src, i, len(src), r.Unit)
			if e < 0 {
				break
			}
			target, i = e, e
		}
	}
	if rs.shown >= target {
		// Starved/caught up: clear last, carry, and burstBacklog so idle network
		// wait time is never billed as animation dt when the next burst arrives.
		rs.last = time.Time{}
		rs.carry = 0
		rs.burstBacklog = 0
		return rs.shown, false
	}
	maxDT := revealMaxDT
	if r.MaxFPS > 0 {
		maxDT = max(maxDT, 2*(time.Second/time.Duration(r.MaxFPS)))
	}
	backlog := target - rs.shown
	var dt time.Duration
	if rs.last.IsZero() {
		dt = 16 * time.Millisecond
		rs.burstBacklog = backlog
	} else {
		dt = now.Sub(rs.last)
		if dt <= 0 {
			// Same-timestamp re-pass (e.g. layout/input settle pass): wait for clock to advance.
			return rs.shown, rs.shown < len(src)
		}
		if dt > maxDT {
			dt = 16 * time.Millisecond
			rs.carry = 0
			rs.burstBacklog = backlog
		}
	}
	rs.last = now
	catchUp := r.CatchUp
	if catchUp <= 0 {
		catchUp = 250 * time.Millisecond
	}
	if rs.ewmaRate == 0 && backlog > rs.burstBacklog {
		rs.burstBacklog = backlog
	}
	var rate float64
	if streaming {
		if rs.ewmaRate > 0 {
			horizon := max(catchUp.Seconds(), min(revealMaxHorizon.Seconds(), rs.ewmaGap*1.35))
			baseRate := float64(backlog) / horizon
			rate = max(baseRate, min(rs.ewmaRate*0.95, float64(backlog)/catchUp.Seconds()))
			rate = max(rate, revealMinRate)
		} else {
			// First burst (or post-long-pause burst) before a recent cadence sample:
			// drain crisply within ~catchUp based on current burst size, never total doc length.
			floor := max(120.0, (float64(rs.burstBacklog)/catchUp.Seconds())*0.6)
			rate = max(float64(backlog)/catchUp.Seconds(), floor)
		}
	} else {
		finish := min(catchUp, revealFinishCatchUp)
		rate = max(float64(backlog)/finish.Seconds(), rs.ewmaRate, 150.0)
	}
	rs.carry += rate * dt.Seconds()
	n := int(rs.carry)
	if n <= 0 {
		return rs.shown, true
	}
	next := min(rs.shown+n, target)
	next = snap(src, next, target, r.Unit)
	if next > rs.shown {
		emitted := next - rs.shown
		maxDebt := max(6.0, rate*0.10)
		rs.carry = max(rs.carry-float64(emitted), -maxDebt)
		rs.marks = append(rs.marks, revealMark{rs.shown, now})
		rs.shown = next
	}
	return rs.shown, rs.shown < len(src)
}

// snap moves offset i of src forward to the end of the unit it is in.
func snap(src string, i, target int, u RevealUnit) int {
	switch u {
	case ByWord:
		// Up to a space, or to an ideograph or a kana, each a word: past
		// the one i is at or inside, else up to the next.
		at := i
		for i > 0 && i < len(src) && !utf8.RuneStart(src[i]) {
			i--
		}
		for i < target && src[i] != ' ' && src[i] != '\n' {
			r, n := utf8.DecodeRuneInString(src[i:])
			if text.StandsAlone(r) {
				if i <= at {
					i += n
				}
				break
			}
			i += n
		}
		i = min(i, target)
		for i < target && (src[i] == ' ' || src[i] == '\n') {
			i++
		}
	case BySentence, ByLine, ByParagraph:
		if e := unitEnd(src, i, target, u); e >= 0 {
			i = e
		} else {
			i = target
		}
	}
	for i < target && !utf8.RuneStart(src[i]) {
		i++
	}
	return i
}

// unitEnd returns where the first sentence, line or paragraph of src
// ending after i and by limit ends, or -1.
func unitEnd(src string, i, limit int, u RevealUnit) int {
	switch u {
	case ByLine:
		if k := strings.IndexByte(src[i:limit], '\n'); k >= 0 {
			return i + k + 1
		}
	case ByParagraph:
		if k := strings.Index(src[i:limit], "\n\n"); k >= 0 {
			return i + k + 2
		}
	case BySentence:
		for j := i; j < limit; {
			r, n := utf8.DecodeRuneInString(src[j:limit])
			j += n
			switch r {
			case '\n':
				return j
			case '.', '!', '?', '…':
				// Closing quotes and brackets go with it, then a space.
				for j < limit && strings.IndexByte(`"')]*_`, src[j]) >= 0 {
					j++
				}
				if j < limit && (src[j] == ' ' || src[j] == '\n') {
					return j + 1
				}
			case '。', '！', '？':
				return j
			}
		}
	}
	return -1
}

// fader returns the opacity of text at a source offset as it fades in,
// or nil when nothing fades.
func (rs *revealState) fader(c *ui.Context, r *Reveal) func(src int) float32 {
	return rs.fadeAt(c.Now(), c.Preferences().ReduceMotion, r)
}

func (rs *revealState) fadeRange(c *ui.Context, r *Reveal) func(src, end int) (float32, bool) {
	return rs.fadeRangeAt(c.Now(), c.Preferences().ReduceMotion, r)
}

func (rs *revealState) fadeRangeAt(now time.Time, reduceMotion bool, r *Reveal) func(src, end int) (float32, bool) {
	if len(rs.marks) == 0 || reduceMotion || (r != nil && r.Fade < 0) {
		return nil
	}
	fade := rs.fade
	if fade <= 0 {
		fade = 300 * time.Millisecond
	}
	marks := rs.marks
	alphaAt := func(mark revealMark) float32 {
		age := now.Sub(mark.t)
		a := float32(age) / float32(fade)
		return min(1, float32(int(easeOut(a)*16))/16)
	}
	return func(src, end int) (float32, bool) {
		if end <= marks[0].at {
			return 1, true
		}
		if src >= marks[len(marks)-1].at {
			return alphaAt(marks[len(marks)-1]), true
		}
		lo, hi := 0, len(marks)
		for lo < hi {
			m := (lo + hi) / 2
			if marks[m].at <= src {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if lo == 0 || (lo < len(marks) && end > marks[lo].at) {
			return 0, false
		}
		return alphaAt(marks[lo-1]), true
	}
}

func (rs *revealState) fadeAt(now time.Time, reduceMotion bool, r *Reveal) func(src int) float32 {
	if r == nil {
		r = &DefaultReveal
	}
	fade := r.Fade
	if fade == 0 {
		fade = 300 * time.Millisecond
	}
	// Marks done fading are gone.
	k := 0
	for k < len(rs.marks) && (fade < 0 || now.Sub(rs.marks[k].t) >= fade) {
		k++
	}
	rs.marks = append(rs.marks[:0], rs.marks[k:]...)
	if len(rs.marks) == 0 || fade < 0 || reduceMotion {
		rs.marks = rs.marks[:0]
		return nil
	}
	rs.fade = fade
	marks := rs.marks
	return func(src int) float32 {
		if src < marks[0].at {
			return 1
		}
		// The last mark at or before src.
		lo, hi := 0, len(marks)
		for lo < hi {
			m := (lo + hi) / 2
			if marks[m].at <= src {
				lo = m + 1
			} else {
				hi = m
			}
		}
		age := now.Sub(marks[lo-1].t)
		a := float32(age) / float32(fade)
		// Quantized, so that the spans of text alike stay one.
		return min(1, float32(int(easeOut(a)*16))/16)
	}
}

func easeOut(t float32) float32 {
	t = min(max(t, 0), 1)
	u := 1 - t
	return 1 - u*u*u
}

// fading reports whether text still fades in.
func (rs *revealState) fading() bool { return len(rs.marks) > 0 }

// revealed reports whether all of the source shows, done fading in.
func (rs *revealState) revealed() bool { return rs.shown >= len(rs.src) && !rs.fading() }
