package windows

import (
	"math"

	"github.com/egoist/mygo/internal/platform"
)

// This file has no build constraint: embedded WebView geometry dirty checking
// and suspend/resume state transitions are pure state logic, tested on every
// platform.

// webViewDirtyFlags records which DirectComposition visual properties or
// WebView2 controller calls must be issued for an embedded WebView.
type webViewDirtyFlags uint8

const (
	dirtyClipVisual webViewDirtyFlags = 1 << iota // IDCompositionVisual::SetClip + SetTransform on clipVis
	dirtyOpacity                                  // IDCompositionEffectGroup::SetOpacity / SetEffect on clipVis
	dirtyWebVisual                                // IDCompositionVisual::SetTransform on webVis + pageAt/pageScale
	dirtyCorners                                  // IDCompositionRectangleClip updates on webVis
	dirtyBounds                                   // ICoreWebView2Controller::put_Bounds
	dirtyVisible                                  // ICoreWebView2Controller::put_IsVisible
	dirtyZOrder                                   // parent visual stack order changed
)

const dirtyDCompMask = dirtyClipVisual | dirtyOpacity | dirtyWebVisual | dirtyCorners

// hasDComp reports whether any DirectComposition visual property changed and
// requires IDCompositionDevice::Commit().
func (f webViewDirtyFlags) hasDComp() bool { return f&dirtyDCompMask != 0 }

// webViewCommitState caches the last state committed to DirectComposition and
// the WebView2 controller for one embedded WebView.
type webViewCommitState struct {
	Frame      platform.RectF
	Clip       platform.RectF
	Width      float64
	Height     float64
	Radii      [4]float64
	Opacity    float64
	Shown      bool
	HostHidden bool
	DPI        int
	ZOrder     int
	HasCtl     bool

	// Pixel-space derived values of the last DComp/bounds commit.
	clipX, clipY, clipW, clipH float32
	webX, webY, scaleX, scaleY float32
	pageAt                     [2]float32
	cornerW, cornerH           float32
	radiiPx                    [4]float32
	opacityF32                 float32
	bounds                     [4]int32 // left, top, right, bottom

	// Valid is true after the first commit attempt.
	// GeometryValid is true after at least one shown geometry commit so hidden
	// views keep their last committed geometry until they move while shown.
	// BoundsValid is true only after putBounds has actually been called with
	// a valid controller while shown.
	Valid         bool
	GeometryValid bool
	BoundsValid   bool
}

// webViewCommitInput describes the desired state for an embedded WebView.
type webViewCommitInput struct {
	Placement  platform.WebViewPlacement
	Shown      bool
	HostHidden bool
	DPI        int
	ZOrder     int
	HasCtl     bool
}

// canSkipHiddenPlace reports whether a hidden WebView can skip placeEmbedded
// entirely without missing a visibility or controller-ready transition.
func (s *webViewCommitState) canSkipHiddenPlace(shown, hasCtl bool) bool {
	return !shown && s.Valid && !s.Shown && s.HasCtl == hasCtl
}

// webViewPixelGeometry computes the rounded pixel-space geometry that
// placeEmbedded commits to DirectComposition and ICoreWebView2Controller.
type webViewPixelGeometry struct {
	clipX, clipY, clipW, clipH float32
	webX, webY, scaleX, scaleY float32
	pageAt                     [2]float32
	cornerW, cornerH           float32
	radiiPx                    [4]float32
	opacityF32                 float32
	bounds                     [4]int32
}

func computeWebViewPixelGeometry(p platform.WebViewPlacement, dpi int) webViewPixelGeometry {
	k := float64(dpi) / 96
	px := func(v float64) float32 { return float32(math.Round(v * k)) }
	f, c := p.Frame, p.Clip
	cx, cy := px(c.X), px(c.Y)
	fx, fy := px(f.X), px(f.Y)
	cw, ch := px(c.X+c.W)-cx, px(c.Y+c.H)-cy
	width, height := px(f.X+f.W)-fx, px(f.Y+f.H)-fy
	at, scale := [2]float32{fx, fy}, [2]float32{1, 1}
	if sx, sy := p.Scale(); sx != 1 || sy != 1 {
		pw, ph := p.Size()
		width, height = max(px(pw), 1), max(px(ph), 1)
		at = [2]float32{float32(f.X * k), float32(f.Y * k)}
		scale = [2]float32{float32(f.W*k) / width, float32(f.H*k) / height}
	}
	var radii [4]float32
	for i, r := range p.Radii {
		radii[i] = float32(r * k)
	}
	op := float32(p.Opacity)
	if p.Opacity >= 1 {
		op = 1
	}
	return webViewPixelGeometry{
		clipX:      cx,
		clipY:      cy,
		clipW:      cw,
		clipH:      ch,
		webX:       at[0] - cx,
		webY:       at[1] - cy,
		scaleX:     scale[0],
		scaleY:     scale[1],
		pageAt:     at,
		cornerW:    width,
		cornerH:    height,
		radiiPx:    radii,
		opacityF32: op,
		bounds:     [4]int32{int32(fx), int32(fy), int32(fx + width), int32(fy + height)},
	}
}

// diff compares s against in and returns the exact set of DComp visual and
// WebView2 controller updates required, along with the pixel geometry when
// in.Shown is true.
func (s *webViewCommitState) diff(in webViewCommitInput) (webViewDirtyFlags, webViewPixelGeometry) {
	var flags webViewDirtyFlags
	var g webViewPixelGeometry

	if !in.Shown {
		if !s.Valid {
			if in.HasCtl {
				flags |= dirtyVisible
			}
			return flags, g
		}
		if s.Shown && !s.HostHidden && in.HasCtl {
			flags |= dirtyVisible
		} else if !s.HasCtl && in.HasCtl {
			flags |= dirtyVisible
		}
		if s.ZOrder != in.ZOrder {
			flags |= dirtyZOrder
		}
		return flags, g
	}

	g = computeWebViewPixelGeometry(in.Placement, in.DPI)
	visible := in.Shown && !in.HostHidden
	prevVisible := s.Valid && s.Shown && !s.HostHidden
	ctlJustReady := in.HasCtl && (!s.Valid || !s.HasCtl)

	if !s.GeometryValid {
		flags |= dirtyClipVisual | dirtyOpacity | dirtyWebVisual | dirtyCorners
		if in.HasCtl {
			flags |= dirtyBounds
		}
	} else {
		if g.clipX != s.clipX || g.clipY != s.clipY || g.clipW != s.clipW || g.clipH != s.clipH {
			flags |= dirtyClipVisual
		}
		if g.opacityF32 != s.opacityF32 {
			flags |= dirtyOpacity
		}
		if g.webX != s.webX || g.webY != s.webY || g.scaleX != s.scaleX || g.scaleY != s.scaleY {
			flags |= dirtyWebVisual
		}
		if g.cornerW != s.cornerW || g.cornerH != s.cornerH || g.radiiPx != s.radiiPx {
			flags |= dirtyCorners
		}
		if in.HasCtl && (!s.BoundsValid || g.bounds != s.bounds) {
			flags |= dirtyBounds
		}
	}
	if in.HasCtl && (!s.Valid || ctlJustReady || visible != prevVisible) {
		flags |= dirtyVisible
	}
	if !s.Valid || s.ZOrder != in.ZOrder {
		flags |= dirtyZOrder
	}
	return flags, g
}

// commit records in and g as the last committed state. When in.Shown is false,
// previously committed geometry fields are preserved so re-showing at the same
// location avoids redundant DirectComposition and put_Bounds IPC calls.
func (s *webViewCommitState) commit(in webViewCommitInput, g webViewPixelGeometry) {
	s.Valid = true
	s.Shown = in.Shown
	s.HostHidden = in.HostHidden
	s.ZOrder = in.ZOrder
	s.HasCtl = in.HasCtl
	if !in.Shown {
		return
	}
	s.GeometryValid = true
	s.Frame = in.Placement.Frame
	s.Clip = in.Placement.Clip
	s.Width = in.Placement.Width
	s.Height = in.Placement.Height
	s.Radii = in.Placement.Radii
	s.Opacity = in.Placement.Opacity
	s.DPI = in.DPI
	s.clipX, s.clipY, s.clipW, s.clipH = g.clipX, g.clipY, g.clipW, g.clipH
	s.webX, s.webY, s.scaleX, s.scaleY = g.webX, g.webY, g.scaleX, g.scaleY
	s.pageAt = g.pageAt
	s.cornerW, s.cornerH = g.cornerW, g.cornerH
	s.radiiPx = g.radiiPx
	s.opacityF32 = g.opacityF32
	if in.HasCtl {
		s.BoundsValid = true
		s.bounds = g.bounds
	}
}

// webViewSuspendState tracks ICoreWebView2_3::TrySuspend / Resume lifecycle
// and guards against stale async completion callbacks.
type webViewSuspendState struct {
	wantSuspend bool
	suspended   bool
	inFlight    bool
	gen         uint64
}

// beginSuspend records a Suspend request. It returns callCOM=true only when
// the WebView exists, is currently hidden, and is neither already suspended
// nor mid-suspend. Once TrySuspend is actually dispatched, wantSuspend is
// cleared so a runtime refusal does not trigger infinite retry loops.
func (s *webViewSuspendState) beginSuspend(visible, hasWebView bool) (callCOM bool, gen uint64) {
	if !hasWebView || visible {
		if !s.suspended && !s.inFlight {
			s.wantSuspend = true
		}
		return false, s.gen
	}
	if s.suspended || s.inFlight {
		s.wantSuspend = false
		return false, s.gen
	}
	s.wantSuspend = false
	s.gen++
	s.inFlight = true
	return true, s.gen
}

// finishSuspend handles the async TrySuspend completion callback for gen.
// Stale callbacks (superseded by a later Resume or Suspend) are ignored.
func (s *webViewSuspendState) finishSuspend(gen uint64, ok bool) {
	if gen != s.gen {
		return
	}
	s.inFlight = false
	s.suspended = ok
}

// beginResume cancels any pending suspend and returns callCOM=true when
// ICoreWebView2_3::Resume should be invoked.
func (s *webViewSuspendState) beginResume(hasWebView bool) (callCOM bool) {
	need := s.suspended || s.inFlight
	s.wantSuspend = false
	s.suspended = false
	s.inFlight = false
	s.gen++
	return hasWebView && need
}

// shouldAutoResume reports whether showing a WebView requires resuming it.
func (s *webViewSuspendState) shouldAutoResume() bool {
	return s.suspended || s.inFlight
}

// shouldDeferredSuspend reports whether a newly hidden WebView should invoke
// TrySuspend immediately because Suspend was requested while it was visible or
// before its controller existed.
func (s *webViewSuspendState) shouldDeferredSuspend(visible, hasWebView bool) bool {
	return s.wantSuspend && !visible && hasWebView && !s.suspended && !s.inFlight
}
