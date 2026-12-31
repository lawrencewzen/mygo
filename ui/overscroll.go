package ui

import (
	"math"
	"slices"
	"time"
)

// OverscrollMode controls how a vertical scroll container responds when a
// trackpad gesture reaches or pushes past its vertical ends.
type OverscrollMode uint8

const (
	// OverscrollNone stops hard at the content ends (default).
	OverscrollNone OverscrollMode = iota
	// OverscrollBounce allows damped rubber-band pulling past the top and
	// bottom ends with critically-damped spring-back on release, plus elastic
	// momentum impact rebound.
	OverscrollBounce
	// OverscrollEdge allows a brief, capped rebound when a fast momentum fling
	// arrives at the top or bottom edge, while disallowing manual over-pull.
	OverscrollEdge
)

const (
	desktopOverscrollMaxStretch = float32(56)
	desktopOverscrollSlope      = float32(0.35)
	desktopOverscrollOmega      = float32(23.0)
	desktopBounceImpactMaxPx    = float32(30)
	desktopEdgeMaxPx            = float32(14)
	desktopEdgeMinImpactVel     = float32(280)
)

// trackpadScroll tracks per-container vertical trackpad gesture state driven
// by platform scroll and momentum phases (macOS NSEvent.phase / momentumPhase).
type trackpadScroll struct {
	active       bool
	gestureMoved bool
	impactFired  bool
	impactDir    int8
	lastAt       time.Time
	velY         float32
}

// desktopRubberband maps raw past-edge travel into taut desktop overscroll
// displacement: initial slope = desktopOverscrollSlope, asymptotically capped
// at desktopOverscrollMaxStretch.
func desktopRubberband(raw float32) float32 {
	if raw == 0 {
		return 0
	}
	a := abs32(raw)
	const m = desktopOverscrollMaxStretch
	const c = desktopOverscrollSlope
	out := m * (1 - 1/(a*c/m+1))
	if raw < 0 {
		return -out
	}
	return out
}

// desktopRawFor is the inverse of desktopRubberband for catching an active
// bounce under a user's fingers without any visual jump.
func desktopRawFor(over float32) float32 {
	if over == 0 {
		return 0
	}
	const m = desktopOverscrollMaxStretch
	const c = desktopOverscrollSlope
	a := min(abs32(over), m*0.995)
	r := (m / c) * (1/(1-a/m) - 1)
	if over < 0 {
		return -r
	}
	return r
}

// desktopBandSlope is d(desktopRubberband)/d(raw) at raw.
func desktopBandSlope(raw float32) float32 {
	const m = desktopOverscrollMaxStretch
	const c = desktopOverscrollSlope
	k := abs32(raw)*c/m + 1
	return c / (k * k)
}

func (s *state) canDesktopOverscroll() bool {
	return s != nil &&
		s.overscrollMode != OverscrollNone &&
		s.flags&flagScrollY != 0 &&
		s.contentH > float64(s.h)+0.5
}

func (s *state) setDesktopOver(v float32) {
	s.over[1] = v
	if s.track != nil {
		s.track.OverY = v
	}
}

func (rt *engine) removeBouncing(id uint64) {
	for i, bid := range rt.bouncing {
		if bid == id {
			rt.bouncing = append(rt.bouncing[:i], rt.bouncing[i+1:]...)
			return
		}
	}
}

// stopDesktopBounce zeroes active vertical overscroll and removes s from
// rt.bouncing without resetting in-progress trackpad gesture tracking.
func (rt *engine) stopDesktopBounce(s *state) {
	if s == nil {
		return
	}
	had := s.over[1] != 0 || s.overRaw[1] != 0 || s.overV[1] != 0
	s.over[1] = 0
	s.overRaw[1] = 0
	s.overV[1] = 0
	if s.track != nil {
		s.track.OverY = 0
	}
	rt.removeBouncing(s.id)
	if had {
		rt.dirtyRetainedLayer(s.id)
		if !rt.inFrame {
			rt.noteScrolled(s.id)
			rt.askScrollFrame()
		}
	}
}

func (rt *engine) clearDesktopOverscroll(s *state) {
	if s == nil {
		return
	}
	had := s.over[1] != 0 || s.overRaw[1] != 0 || s.overV[1] != 0
	s.over[1] = 0
	s.overRaw[1] = 0
	s.overV[1] = 0
	s.tp.active = false
	s.tp.impactFired = false
	s.tp.impactDir = 0
	if s.track != nil {
		s.track.OverY = 0
	}
	rt.removeBouncing(s.id)
	if rt.trackpadTarget == s.id {
		rt.trackpadTarget = 0
	}
	if had {
		rt.dirtyRetainedLayer(s.id)
		if !rt.inFrame {
			rt.noteScrolled(s.id)
			rt.askScrollFrame()
		}
	}
}

func (rt *engine) catchDesktopBounce(s *state) {
	if s == nil {
		return
	}
	rt.removeBouncing(s.id)
	s.overV[1] = 0
	if s.overscrollMode == OverscrollBounce && s.over[1] != 0 {
		s.overRaw[1] = desktopRawFor(s.over[1])
	} else {
		s.overRaw[1] = 0
		s.setDesktopOver(0)
	}
}

func (rt *engine) startDesktopBounce(s *state, vy, maxImpactPx float32) {
	if s == nil {
		return
	}
	s.overRaw[1] = 0
	if !s.canDesktopOverscroll() || rt.preferences().ReduceMotion || rt.instant() {
		s.setDesktopOver(0)
		s.overV[1] = 0
		rt.removeBouncing(s.id)
		rt.dirtyRetainedLayer(s.id)
		if !rt.inFrame {
			rt.noteScrolled(s.id)
			rt.askScrollFrame()
		}
		return
	}
	// Never let a return-direction velocity exceed w*|x0|, which would cause
	// a critically damped spring to cross zero into the opposite edge.
	if s.over[1] != 0 && vy*s.over[1] < 0 {
		maxReturnV := desktopOverscrollOmega * abs32(s.over[1])
		if abs32(vy) > maxReturnV {
			if vy < 0 {
				vy = -maxReturnV
			} else {
				vy = maxReturnV
			}
		}
	}
	capV := maxImpactPx * desktopOverscrollOmega * float32(math.E)
	s.overV[1] = max(-capV, min(vy, capV))
	if s.over[1] == 0 && s.overV[1] == 0 {
		return
	}
	s.barFade.Wake(rt.now())
	if len(rt.bouncing) == 0 {
		rt.bounceAt = rt.now()
	}
	found := false
	for _, id := range rt.bouncing {
		if id == s.id {
			found = true
			break
		}
	}
	if !found {
		rt.bouncing = append(rt.bouncing, s.id)
	}
	if !rt.inFrame {
		rt.noteScrolled(s.id)
		rt.askScrollFrame()
	}
}

func releaseBounceVel(s *state, now time.Time, canceled, wasActive bool) float32 {
	if canceled || !wasActive || s.tp.lastAt.IsZero() || now.Sub(s.tp.lastAt) >= 50*time.Millisecond {
		return 0
	}
	// Fast fling arriving at the edge right as fingers lift (must be moving outward).
	if abs32(s.over[1]) < 6 && s.tp.gestureMoved && s.tp.velY*s.over[1] > 0 && abs32(s.tp.velY) >= desktopEdgeMinImpactVel {
		return s.tp.velY * 0.65
	}
	vy := s.tp.velY * desktopBandSlope(s.overRaw[1])
	if vy*s.over[1] > 0 {
		vy *= 0.35
	}
	return vy
}

// releaseTrackpadTarget springs back any container whose direct trackpad touch
// was active when the gesture ended elsewhere or the window lost focus.
func (rt *engine) releaseTrackpadTarget(canceled bool) {
	id := rt.trackpadTarget
	if id == 0 {
		return
	}
	rt.trackpadTarget = 0
	s := rt.states[id]
	if s == nil {
		return
	}
	wasActive := s.tp.active
	s.tp.active = false
	if s.overscrollMode == OverscrollBounce && (s.over[1] != 0 || s.overRaw[1] != 0) {
		vy := releaseBounceVel(s, rt.now(), canceled, wasActive)
		s.tp.impactFired = true
		s.tp.impactDir = signInt8(s.over[1])
		rt.startDesktopBounce(s, vy, desktopBounceImpactMaxPx)
	}
}

func (s *state) updateTrackpadVel(dy float32, now time.Time) {
	if dy == 0 {
		if !s.tp.lastAt.IsZero() && now.Sub(s.tp.lastAt) > 40*time.Millisecond {
			s.tp.velY = 0
		}
		return
	}
	var dt float32 = 0.016
	if !s.tp.lastAt.IsZero() {
		dt = float32(now.Sub(s.tp.lastAt).Seconds())
		if dt < 0.004 {
			dt = 0.004
		} else if dt > 0.05 {
			dt = 0.05
		}
	}
	s.tp.lastAt = now
	inst := dy / dt
	if s.tp.velY == 0 {
		s.tp.velY = inst
	} else {
		s.tp.velY = s.tp.velY*0.55 + inst*0.45
	}
}

func signInt8(v float32) int8 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

// scrollTrackpadVertical drives vertical trackpad scrolling with native
// NSEvent phase-accurate overscroll and momentum impact bounce on container s.
// Returns true if the event was handled by s.
func (rt *engine) scrollTrackpadVertical(s *state, dx, dy float32, phase, momentumPhase ScrollPhase) bool {
	if s == nil || s.overscrollMode == OverscrollNone || s.flags&flagScrollY == 0 {
		return false
	}
	// Content fits within viewport or ReduceMotion is enabled: no overscroll.
	if !s.canDesktopOverscroll() || rt.preferences().ReduceMotion {
		if s.over[1] != 0 || s.overRaw[1] != 0 || s.overV[1] != 0 {
			rt.clearDesktopOverscroll(s)
		}
		return false
	}

	now := rt.now()

	// Horizontal component scrolls normally without horizontal overscroll.
	movedX := false
	if dx != 0 && s.flags&flagScrollX != 0 {
		movedX = scrollBy(s, dx, 0)
	}

	// 1. Direct finger touch phases (NSEvent.phase)
	switch phase {
	case ScrollPhaseMayBegin:
		s.tp.gestureMoved = false
		s.tp.impactFired = false
		s.tp.impactDir = 0
		s.tp.velY = 0
		s.tp.lastAt = time.Time{}
		if s.overscrollMode == OverscrollBounce && s.over[1] != 0 {
			if rt.trackpadTarget != 0 && rt.trackpadTarget != s.id {
				rt.releaseTrackpadTarget(false)
			}
			s.tp.active = true
			rt.trackpadTarget = s.id
			rt.catchDesktopBounce(s)
			rt.noteScrolled(s.id)
			rt.askScrollFrame()
			return true
		}
		return movedX

	case ScrollPhaseBegan, ScrollPhaseChanged:
		if s.overscrollMode == OverscrollBounce {
			s.wheel = nil
			if s.track != nil {
				s.track.glide = nil
			}
			if phase == ScrollPhaseBegan || !s.tp.active {
				if rt.trackpadTarget != 0 && rt.trackpadTarget != s.id {
					rt.releaseTrackpadTarget(false)
				}
				s.tp.active = true
				rt.trackpadTarget = s.id
				s.tp.gestureMoved = false
				s.tp.impactFired = false
				s.tp.impactDir = 0
				s.tp.velY = 0
				s.tp.lastAt = time.Time{}
				if s.over[1] != 0 {
					rt.catchDesktopBounce(s)
				}
			}
			s.updateTrackpadVel(dy, now)
			if dy == 0 {
				if movedX {
					s.barFade.Wake(now)
					rt.noteScrolled(s.id)
					rt.askScrollFrame()
					return true
				}
				return s.over[1] != 0
			}
			// Unwind existing overscroll first before scrolling content.
			if s.overRaw[1] != 0 {
				n := s.overRaw[1] + dy
				if n*s.overRaw[1] > 0 {
					s.overRaw[1] = n
					s.setDesktopOver(desktopRubberband(n))
					s.barFade.Wake(now)
					rt.noteScrolled(s.id)
					rt.askScrollFrame()
					return true
				}
				dy = n
				s.overRaw[1] = 0
				s.setDesktopOver(0)
			}
			y0 := s.scrollY
			movedY := scrollBy(s, 0, dy)
			went := float32(s.scrollY - y0)
			left := dy - went
			if abs32(went) > 1e-3 {
				s.tp.gestureMoved = true
			}
			if abs32(left) > 1e-3 {
				s.overRaw[1] = left
				s.setDesktopOver(desktopRubberband(left))
				movedY = true
			}
			if movedY || movedX || s.over[1] != s.laidOverY {
				s.barFade.Wake(now)
				if s.snap != nil && s.over[1] == 0 {
					s.snap.scrolled(rt, s, snapSettle)
					rt.requestFrame()
					return true
				}
				rt.noteScrolled(s.id)
				rt.askScrollFrame()
				return true
			}
			return false
		}

		// OverscrollEdge: manual finger drag never over-pulls past edges and
		// never steals rt.trackpadTarget from an outer OverscrollBounce container.
		if phase == ScrollPhaseBegan {
			s.tp.active = false
			s.tp.gestureMoved = false
			s.tp.impactFired = false
			s.tp.impactDir = 0
			s.tp.velY = 0
			s.tp.lastAt = time.Time{}
		}
		if dy == 0 {
			if movedX {
				s.barFade.Wake(now)
				rt.noteScrolled(s.id)
				rt.askScrollFrame()
				return true
			}
			return false
		}
		if s.over[1] != 0 && dy*s.over[1] < 0 {
			rt.stopDesktopBounce(s)
		} else if s.over[1] != 0 && dy*s.over[1] > 0 {
			return true
		}
		y0 := s.scrollY
		movedY := scrollBy(s, 0, dy)
		if abs32(float32(s.scrollY-y0)) > 1e-3 {
			s.wheel = nil
			if s.track != nil {
				s.track.glide = nil
			}
			if !s.tp.active {
				s.tp.active = true
				s.tp.lastAt = time.Time{}
				s.tp.velY = 0
			}
			s.tp.gestureMoved = true
			s.updateTrackpadVel(dy, now)
		}
		if movedY || movedX {
			s.barFade.Wake(now)
			if s.snap != nil {
				s.snap.scrolled(rt, s, snapSettle)
				rt.requestFrame()
				return true
			}
			rt.noteScrolled(s.id)
			rt.askScrollFrame()
			return true
		}
		return false

	case ScrollPhaseEnded, ScrollPhaseCancelled:
		canceled := phase == ScrollPhaseCancelled
		wasActive := s.tp.active
		s.tp.active = false
		if rt.trackpadTarget == s.id {
			rt.trackpadTarget = 0
		}
		if s.overscrollMode == OverscrollBounce && (s.over[1] != 0 || s.overRaw[1] != 0) {
			vy := releaseBounceVel(s, now, canceled, wasActive)
			s.tp.impactFired = true
			s.tp.impactDir = signInt8(s.over[1])
			rt.startDesktopBounce(s, vy, desktopBounceImpactMaxPx)
			return true
		}
		if canceled {
			s.tp.gestureMoved = false
			s.tp.impactFired = false
			s.tp.impactDir = 0
			s.tp.velY = 0
		}
		return movedX
	}

	// 2. Inertial momentum phases (NSEvent.momentumPhase)
	switch momentumPhase {
	case ScrollPhaseBegan, ScrollPhaseChanged:
		s.wheel = nil
		if s.track != nil {
			s.track.glide = nil
		}
		if s.tp.impactFired && dy*float32(s.tp.impactDir) > 0 {
			return true
		}
		if dy == 0 {
			if movedX {
				s.barFade.Wake(now)
				rt.noteScrolled(s.id)
				rt.askScrollFrame()
				return true
			}
			return false
		}
		if s.over[1] != 0 && dy*s.over[1] < 0 {
			rt.stopDesktopBounce(s)
		}
		y0 := s.scrollY
		movedY := scrollBy(s, 0, dy)
		went := float32(s.scrollY - y0)
		left := dy - went
		if abs32(went) > 1e-3 {
			s.tp.gestureMoved = true
			s.updateTrackpadVel(dy, now)
		} else if s.tp.gestureMoved {
			s.updateTrackpadVel(dy, now)
		}
		if abs32(left) > 1e-3 {
			if s.tp.gestureMoved && !s.tp.impactFired && s.canDesktopOverscroll() {
				impactVel := s.tp.velY
				if impactVel*left <= 0 || abs32(impactVel) < abs32(left)/0.016 {
					impactVel = left / 0.016
				}
				s.tp.impactFired = true
				s.tp.impactDir = signInt8(left)
				if abs32(impactVel) >= desktopEdgeMinImpactVel {
					if s.overscrollMode == OverscrollEdge {
						rt.startDesktopBounce(s, impactVel*0.45, desktopEdgeMaxPx)
					} else {
						rt.startDesktopBounce(s, impactVel*0.65, desktopBounceImpactMaxPx)
					}
					return true
				}
			} else if s.tp.gestureMoved {
				s.tp.impactFired = true
				s.tp.impactDir = signInt8(left)
			}
		}
		if movedY || movedX {
			s.barFade.Wake(now)
			if s.snap != nil {
				s.snap.scrolled(rt, s, snapSettle)
				rt.requestFrame()
				return true
			}
			rt.noteScrolled(s.id)
			rt.askScrollFrame()
			return true
		}
		return false

	case ScrollPhaseEnded, ScrollPhaseCancelled:
		s.tp.gestureMoved = false
		s.tp.impactFired = false
		s.tp.impactDir = 0
		s.tp.velY = 0
		if s.over[1] != 0 && !s.tp.active && !slices.Contains(rt.bouncing, s.id) {
			rt.startDesktopBounce(s, 0, desktopBounceImpactMaxPx)
			return true
		}
		return movedX
	}

	return false
}

// stepBounces advances all active overscroll bounce springs to now.
// When fast is true (tryScrollRepaint path), desktop vertical bounces do not
// force rt.animating so they ride the zero-rebuild scroll repaint loop.
func (rt *engine) stepBounces(now time.Time, fast bool) {
	dt := float32(now.Sub(rt.bounceAt).Seconds())
	rt.bounceAt = now
	if len(rt.bouncing) == 0 {
		return
	}
	if dt > 0 {
		rt.bounceStep(min(dt, 0.05), fast)
	} else if !fast {
		for _, id := range rt.bouncing {
			if s := rt.states[id]; s != nil && !(s.overscrollMode != OverscrollNone && overscrollKind == overscrollNone) {
				rt.animating = true
				break
			}
		}
	}
}
