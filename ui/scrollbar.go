package ui

import "time"

// Scrollbar is the scroll bar of a view that scrolls itself rather than
// through a scroll container, as a code editor or a terminal does, laid
// out and painted as a scroll container's are, so that every bar of an app
// looks alike and follows the theme (Theme.Scrollbar, ScrollbarWidth and
// ScrollbarStyle).
//
// The view paints the bar with Painter.Scrollbar while it shows it: a
// scroll container's show while the pointer is over the container or
// drags a thumb, and maps a drag of the thumb to an offset with Thumb and
// OffsetAt.
//
//	bar := ui.Scrollbar{Box: r, View: viewH, Content: contentH, Offset: scrollY}
//	if hovered || dragging {
//		p.Scrollbar(bar, ui.ScrollbarState{Hovered: hovered, Dragging: dragging})
//	}
type Scrollbar struct {
	// Box is the view the bar runs along, at its right edge, or its
	// bottom edge for a horizontal bar, in the coordinates the bar is
	// painted or hit tested in.
	Box Rect
	// Horizontal makes the bar run along the bottom, scrolling sideways.
	Horizontal bool
	// View is the length of the content the view shows, Content the
	// length of all of it, and Offset how far it is scrolled, in any
	// unit, as rows of a terminal's scrollback: the bar shows nothing
	// unless Content is longer than View.
	View, Content, Offset float32
	// Style is how the bar looks: its track and thumb colors, widths,
	// corners and shortest thumb. Its zero fields follow the theme, as
	// Theme.ScrollbarStyle does; a view that paints its own bar sets it
	// to the style it resolves, so that Thumb and OffsetAt lay out the
	// same thumb Painter.Scrollbar paints.
	Style ScrollbarStyle
}

// ScrollbarStyle is how scroll bars look: the widths of their bars and
// thumbs, how round their corners are, the shortest thumb, and the colors
// of their tracks and thumbs at rest, hovered and dragged. A zero field
// follows the theme: Theme.ScrollbarStyle, and Theme.Scrollbar and
// Theme.ScrollbarWidth for the thumb's color and width.
//
// Set it in a theme for every scroll bar of the app, on a scroll container
// (Element.ScrollbarStyle) for that container's, or on a view that paints
// its own bar (Scrollbar.Style), as the code editor's State.Scrollbar
// does.
//
//	// As VS Code's editor: a 14 DIP square thumb in a 14 DIP bar, flush
//	// with its ends.
//	t.ScrollbarStyle = ui.ScrollbarStyle{
//		TrackWidth: 14, ThumbWidth: 14, Square: true, Flush: true, MinLength: 20,
//		Thumb: ui.RGBA(121, 121, 121, 0.4),
//		Hover: ui.RGBA(100, 100, 100, 0.7),
//		Active: ui.RGBA(191, 191, 191, 0.4),
//	}
type ScrollbarStyle struct {
	// TrackWidth is the width of the bar's track and hit area, in DIPs. 0 is
	// ThumbWidth + 6, the thumb with 3 DIPs on either side.
	TrackWidth float32
	// ThumbWidth is the width of the thumb, in DIPs. 0 is the theme's
	// ScrollbarWidth, 6 by default.
	ThumbWidth float32
	// Radius rounds the thumb's corners, in DIPs. 0 is half ThumbWidth,
	// unless Square.
	Radius float32
	// Square leaves the thumb's corners square, as VS Code's scroll bar
	// does. A Radius set with it rounds them instead.
	Square bool
	// Flush leaves no gap between the thumb and the ends of its track, as
	// VS Code's scroll bar; otherwise it keeps 2 DIPs clear at each end.
	Flush bool
	// MinLength is the shortest the thumb gets, in DIPs. 0 is 24.
	MinLength float32
	// Track fills the bar behind the thumb; zero paints none.
	Track Color
	// Thumb colors the thumb at rest, Hover while the pointer is over the
	// bar, and Active while it is dragged. Zero Thumb takes the theme's
	// Scrollbar; zero Hover and Active take Thumb.
	Thumb, Hover, Active Color
	// EdgeInset, when > 0, anchors the thumb EdgeInset DIPs from the outer
	// edge of the track (right edge for vertical LTR, left edge for vertical
	// RTL, bottom edge for horizontal) instead of centering in TrackWidth.
	EdgeInset float32
	// HoverThumbWidth, when > 0, widens the thumb to HoverThumbWidth
	// (clamped to TrackWidth) when hovered over the bar or dragged,
	// expanding inward so the outer EdgeInset stays fixed. Zero keeps the
	// legacy drag-only +2 growth.
	HoverThumbWidth float32
	// LengthScale compresses linear thumb length (inner * view/content *
	// LengthScale). Zero means 1.
	LengthScale float32
	// MaxLength caps thumb length in DIPs. Zero means uncapped.
	MaxLength float32
	// MaxLengthRatio caps thumb length as a fraction of the inner track
	// length. Zero means uncapped.
	MaxLengthRatio float32
	// ScrollOnly hides scroll bars on ordinary container hover, waking them
	// only on scroll activity, holding while the pointer hovers a visible
	// bar or drags it, and fading in and out smoothly.
	ScrollOnly bool
	// FadeIn, Hold, and FadeOut set the timing cadence for ScrollOnly bars.
	// When ScrollOnly is true and zero, they default to 120ms, 700ms, and
	// 350ms.
	FadeIn, Hold, FadeOut time.Duration
}

// Resolve returns s with its zero fields filled from t, as Painter.Scrollbar
// and scroll containers paint it: TrackWidth is ThumbWidth + 6, ThumbWidth
// the theme's ScrollbarWidth, Radius half ThumbWidth (or 0 with Square),
// MinLength 24, Thumb the theme's Scrollbar, and Hover and Active Thumb. A
// nil t is a zero theme.
func (s ScrollbarStyle) Resolve(t *Theme) ScrollbarStyle {
	if t == nil {
		t = &Theme{}
	}
	// The theme's style comes first; s overrides what it sets.
	base := t.ScrollbarStyle
	if s.TrackWidth > 0 {
		base.TrackWidth = s.TrackWidth
	}
	if s.ThumbWidth > 0 {
		base.ThumbWidth = s.ThumbWidth
	}
	if s.Square {
		base.Square, base.Radius = true, 0
	}
	if s.Radius != 0 {
		base.Radius, base.Square = s.Radius, false
	}
	if s.Flush {
		base.Flush = true
	}
	if s.MinLength > 0 {
		base.MinLength = s.MinLength
	}
	if s.Track != (Color{}) {
		base.Track = s.Track
	}
	if s.Thumb != (Color{}) {
		base.Thumb = s.Thumb
	}
	if s.Hover != (Color{}) {
		base.Hover = s.Hover
	}
	if s.Active != (Color{}) {
		base.Active = s.Active
	}
	if s.EdgeInset > 0 {
		base.EdgeInset = s.EdgeInset
	}
	if s.HoverThumbWidth > 0 {
		base.HoverThumbWidth = s.HoverThumbWidth
	}
	if s.LengthScale > 0 {
		base.LengthScale = s.LengthScale
	}
	if s.MaxLength > 0 {
		base.MaxLength = s.MaxLength
	}
	if s.MaxLengthRatio > 0 {
		base.MaxLengthRatio = s.MaxLengthRatio
	}
	if s.ScrollOnly {
		base.ScrollOnly = true
	}
	if s.FadeIn > 0 {
		base.FadeIn = s.FadeIn
	}
	if s.Hold > 0 {
		base.Hold = s.Hold
	}
	if s.FadeOut > 0 {
		base.FadeOut = s.FadeOut
	}
	if base.ScrollOnly {
		if base.FadeIn <= 0 {
			base.FadeIn = defaultScrollbarFadeIn
		}
		if base.Hold <= 0 {
			base.Hold = defaultScrollbarHold
		}
		if base.FadeOut <= 0 {
			base.FadeOut = defaultScrollbarFadeOut
		}
	}
	thumbWidth := base.ThumbWidth
	if thumbWidth <= 0 {
		thumbWidth = t.scrollbarWidth()
	}
	width := base.TrackWidth
	if width <= 0 {
		width = thumbWidth + 6
	}
	maxThumb := width
	if base.EdgeInset > 0 && width > base.EdgeInset {
		maxThumb = width - base.EdgeInset
	}
	thumbWidth = min(thumbWidth, maxThumb)
	hoverThumbWidth := base.HoverThumbWidth
	if hoverThumbWidth > 0 {
		hoverThumbWidth = min(hoverThumbWidth, maxThumb)
	}
	radius := base.Radius
	switch {
	case radius > 0:
	case base.Square:
		radius = 0
	default:
		radius = thumbWidth / 2
	}
	minLength := base.MinLength
	if minLength <= 0 {
		minLength = 24
	}
	thumb := base.Thumb
	if thumb == (Color{}) {
		thumb = t.Scrollbar
	}
	hover, active := base.Hover, base.Active
	if hover == (Color{}) {
		hover = thumb
	}
	if active == (Color{}) {
		active = thumb
	}
	return ScrollbarStyle{
		TrackWidth: width, ThumbWidth: thumbWidth, Radius: radius, Square: base.Square, Flush: base.Flush,
		MinLength: minLength, Track: base.Track, Thumb: thumb, Hover: hover, Active: active,
		EdgeInset: base.EdgeInset, HoverThumbWidth: hoverThumbWidth,
		LengthScale: base.LengthScale, MaxLength: base.MaxLength, MaxLengthRatio: base.MaxLengthRatio,
		ScrollOnly: base.ScrollOnly, FadeIn: base.FadeIn, Hold: base.Hold, FadeOut: base.FadeOut,
	}
}

const (
	defaultScrollbarFadeIn  = 120 * time.Millisecond
	defaultScrollbarHold    = 700 * time.Millisecond
	defaultScrollbarFadeOut = 350 * time.Millisecond
)

// ScrollbarFade drives the fade-in, hold, and fade-out state machine for a
// ScrollOnly scroll bar. Its zero value is hidden and ready to use.
type ScrollbarFade struct {
	lastScroll time.Time
	at         time.Time
	alpha      float32
	visible    bool
	woken      bool
	keptAlive  bool
}

// Wake wakes the scroll bar from scroll activity at now, reversing smoothly
// from its current alpha if it was fading out without resetting the
// frame-delta anchor while already fading in.
func (f *ScrollbarFade) Wake(now time.Time) {
	if !f.woken || f.at.IsZero() {
		f.at = now
	}
	f.woken = true
	if !now.IsZero() {
		f.lastScroll = now
	}
}

// Advance steps the fade state to now and returns the opacity in [0, 1],
// whether animation frames should be requested, and how long to wait before
// fading out when holding steady without keepAlive.
func (f *ScrollbarFade) Advance(now time.Time, keepAlive bool, style ScrollbarStyle) (alpha float32, animate bool, wait time.Duration) {
	if !f.woken && !keepAlive {
		f.alpha, f.visible = 0, false
		return 0, false, 0
	}
	if now.IsZero() {
		f.alpha, f.visible = 1, true
		return 1, false, 0
	}
	if f.keptAlive && !keepAlive {
		f.lastScroll = now
		f.at = now
	}
	f.keptAlive = keepAlive
	if f.lastScroll.IsZero() {
		f.lastScroll = now
	}
	if keepAlive {
		f.woken = true
		f.lastScroll = now
	}
	fadeIn, hold, fadeOut := style.FadeIn, style.Hold, style.FadeOut
	if fadeIn <= 0 {
		fadeIn = defaultScrollbarFadeIn
	}
	if hold <= 0 {
		hold = defaultScrollbarHold
	}
	if fadeOut <= 0 {
		fadeOut = defaultScrollbarFadeOut
	}
	prevAt := f.at
	var dt time.Duration
	if !prevAt.IsZero() && now.After(prevAt) {
		dt = now.Sub(prevAt)
	}
	f.at = now
	since := now.Sub(f.lastScroll)
	if since < 0 {
		since = 0
	}
	if keepAlive || since < hold {
		if dt == 0 && f.alpha == 0 {
			f.alpha = 0.05
		} else if f.alpha < 1 {
			f.alpha = min(1, f.alpha+float32(dt)/float32(fadeIn))
		}
		f.visible = f.alpha > 0.001
		if f.alpha < 1 {
			return f.alpha, true, 0
		}
		if keepAlive {
			return 1, false, 0
		}
		return 1, false, hold - since
	}
	fadeStart := f.lastScroll.Add(hold)
	fadeDT := dt
	if !prevAt.IsZero() && prevAt.Before(fadeStart) {
		fadeDT = now.Sub(fadeStart)
		if fadeDT < 0 {
			fadeDT = 0
		}
	}
	if f.alpha > 0.001 {
		if fadeDT == 0 {
			f.visible = true
			return f.alpha, true, 0
		}
		f.alpha = max(0, f.alpha-float32(fadeDT)/float32(fadeOut))
	}
	if f.alpha <= 0.001 {
		f.alpha = 0
		f.lastScroll = time.Time{}
		f.at = time.Time{}
		f.visible = false
		f.woken = false
		return 0, false, 0
	}
	f.visible = true
	return f.alpha, true, 0
}

// Visible reports whether the last Advance had alpha > 0.001.
func (f *ScrollbarFade) Visible() bool { return f.visible }

// Alpha returns the current opacity in [0, 1].
func (f *ScrollbarFade) Alpha() float32 { return f.alpha }

// Snap forces the scroll bar immediately to full opacity (e.g. while dragging)
// so it does not spin fade-in animation frames painting identical alpha=1 frames.
func (f *ScrollbarFade) Snap() {
	f.alpha, f.visible, f.woken = 1, true, true
}

// Reset clears the fade state to hidden.
func (f *ScrollbarFade) Reset() { *f = ScrollbarFade{} }

// ScrollbarState is how a Scrollbar paints: Dragging while the pointer
// drags its thumb, which widens it, as a scroll container's; Hovered while
// the pointer is over the bar, which colors it as Hover does; Color, if
// not zero, colors it for a view whose colors are not the theme's, as a
// terminal's, in place of the style's thumb colors; Opacity in (0, 1]
// scales the track and thumb alpha (<= 0 means opaque 1.0).
type ScrollbarState struct {
	Dragging bool
	Hovered  bool
	Color    Color
	Opacity  float32
}

// Scrolls reports whether the bar has anywhere to scroll, and so shows.
func (s Scrollbar) Scrolls() bool { return s.Content > s.View+0.5 }

// along returns where the track starts along the bar, and its length.
func (s Scrollbar) along() (pos, track float32) {
	if s.Horizontal {
		return s.Box.X, max(s.Box.W, 0)
	}
	return s.Box.Y, max(s.Box.H, 0)
}

// Thumb returns where the thumb starts along the bar, as Box's X for a
// horizontal bar, else its Y, and how long it is.
func (s Scrollbar) Thumb() (start, length float32) {
	t := s.thumb(s.Style)
	return t.Y, t.H
}

// thumb returns the thumb's box along the bar, as style lays it out.
func (s Scrollbar) thumb(style ScrollbarStyle) Rect {
	pos, track := s.along()
	return scrollThumb(pos, track, s.View, max(s.Content, s.View), s.Offset, style)
}

// OffsetAt returns the offset that brings the thumb's start to start, as
// the thumb is dragged, within the content.
func (s Scrollbar) OffsetAt(start float32) float32 {
	pos, track := s.along()
	_, length := s.Thumb()
	inset := s.Style.inset()
	travel := track - 2*inset - length
	reach := s.Content - s.View
	if travel <= 0 || reach <= 0 {
		return 0
	}
	return max(0, min((start-pos-inset)/travel, 1)) * reach
}

// inset is the gap between the thumb and each end of its track.
func (s ScrollbarStyle) inset() float32 {
	if s.Flush {
		return 0
	}
	return 2
}

// trackRect returns the track's box, the width of style across.
func (s Scrollbar) trackRect(style ScrollbarStyle) Rect {
	if s.Horizontal {
		return Rect{s.Box.X, s.Box.Y + s.Box.H - style.TrackWidth, s.Box.W, style.TrackWidth}
	}
	return Rect{s.Box.X + s.Box.W - style.TrackWidth, s.Box.Y, style.TrackWidth, s.Box.H}
}

// thumbRect returns the thumb's box, the width of style.ThumbWidth across,
// anchored EdgeInset from the outer edge when EdgeInset > 0 or centered in
// the bar otherwise.
func (s Scrollbar) thumbRect(style ScrollbarStyle) Rect {
	t := s.thumb(style)
	if style.EdgeInset > 0 {
		if s.Horizontal {
			return Rect{t.Y, s.Box.Y + s.Box.H - style.EdgeInset - style.ThumbWidth, t.H, style.ThumbWidth}
		}
		return Rect{s.Box.X + s.Box.W - style.EdgeInset - style.ThumbWidth, t.Y, style.ThumbWidth, t.H}
	}
	across := (style.TrackWidth - style.ThumbWidth) / 2
	if s.Horizontal {
		return Rect{t.Y, s.Box.Y + s.Box.H - style.TrackWidth + across, t.H, style.ThumbWidth}
	}
	return Rect{s.Box.X + s.Box.W - style.TrackWidth + across, t.Y, style.ThumbWidth, t.H}
}

// Scrollbar paints the track and thumb of a scroll bar, as a scroll
// container's, if it has anywhere to scroll.
func (p *Painter) Scrollbar(s Scrollbar, st ScrollbarState) {
	p.scrollbarTrack(s, st.Opacity)
	p.ScrollbarThumb(s, st)
}

// ScrollbarTrack paints the track of a scroll bar, if its style has one,
// under what a view draws on the bar: a view with marks on its bar paints
// the track, then the marks, then the thumb (ScrollbarThumb).
func (p *Painter) ScrollbarTrack(s Scrollbar) {
	p.scrollbarTrack(s, 0)
}

func (p *Painter) scrollbarTrack(s Scrollbar, opacity float32) {
	if !s.Scrolls() {
		return
	}
	style := s.Style.Resolve(p.Theme())
	if style.Track.A > 0 {
		p.Fill(s.trackRect(style), scrollbarAlpha(style.Track, opacity), 0)
	}
}

// ScrollbarThumb paints the thumb of a scroll bar, as a scroll container's,
// if it has anywhere to scroll.
func (p *Painter) ScrollbarThumb(s Scrollbar, st ScrollbarState) {
	if !s.Scrolls() {
		return
	}
	style := s.Style.Resolve(p.Theme())
	c := style.Thumb
	if st.Color != (Color{}) {
		// As faint as the theme's, which High Contrast makes bolder.
		c = st.Color.Alpha(float32(style.Thumb.A) / 255)
		style.Hover, style.Active = c, c
	}
	switch {
	case st.Dragging:
		c = style.Active
	case st.Hovered:
		c = style.Hover
	}
	c = scrollbarAlpha(c, st.Opacity)
	extra, radius := scrollThumbExtra(style, st.Hovered, st.Dragging)
	p.scrollThumbFill(s.thumbRect(style), s.Horizontal, false, extra, c, radius)
}

func scrollbarAlpha(c Color, opacity float32) Color {
	if opacity <= 0 || opacity >= 1 {
		return c
	}
	c.A = uint8(float32(c.A) * opacity)
	return c
}

// scrollThumbExtra returns the inward width delta and corner radius for a
// thumb in the given hover/drag state.
func scrollThumbExtra(style ScrollbarStyle, hovered, dragging bool) (extra, radius float32) {
	radius = style.Radius
	maxThumb := style.TrackWidth
	if style.EdgeInset > 0 && style.TrackWidth > style.EdgeInset {
		maxThumb = style.TrackWidth - style.EdgeInset
	}
	if style.HoverThumbWidth > 0 {
		if hovered || dragging {
			target := min(style.HoverThumbWidth, maxThumb)
			extra = max(0, target-style.ThumbWidth)
			if extra > 0 && !style.Square && (radius == 0 || radius == style.ThumbWidth/2) {
				radius = target / 2
			}
		}
		return extra, radius
	}
	// A thumb with no room to grow changes color only while dragged, as
	// VS Code's.
	if dragging && style.ThumbWidth+2 <= maxThumb {
		return 2, radius + 1
	}
	return 0, radius
}

// scrollThumbFill paints a thumb at bar, widened inward toward the view by
// extra DIPs (leftward for vertical LTR, rightward for vertical RTL, upward
// for horizontal).
func (p *Painter) scrollThumbFill(bar Rect, horizontal, rtl bool, extra float32, c Color, radius float32) {
	if extra != 0 {
		if horizontal {
			bar.Y, bar.H = bar.Y-extra, bar.H+extra
		} else if rtl {
			bar.W += extra
		} else {
			bar.X, bar.W = bar.X-extra, bar.W+extra
		}
	}
	half := bar.W / 2
	if horizontal {
		half = bar.H / 2
	}
	radius = min(max(radius, 0), half)
	p.fill(bar, [4]float32{radius, radius, radius, radius}, c, 0, Color{})
}
