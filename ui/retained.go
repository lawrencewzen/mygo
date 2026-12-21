package ui

import (
	"slices"
	"time"

	"github.com/egoist/mygo/internal/scene"
)

// LayerSpec configures a retained subtree layer (RetainLayer).
type LayerSpec struct {
	// Rev is the caller's content revision. A non-zero Rev matching the
	// previous frame (along with size, scale, theme, and text atlas
	// generation) allows RetainLayer to reuse the retained subtree and
	// offscreen GPU texture, skipping buildFn, layout, and paint.
	Rev uint64
	// W and H are explicit layer dimensions in DIPs. When both are > 0,
	// the layer element is sized to W×H and acts as a strict relayout
	// boundary.
	W, H float32
	// OpaqueBG, when A == 255, clears the offscreen canvas to OpaqueBG and
	// paints with opaque=true so Windows ClearType subpixel antialiasing is
	// preserved inside the layer. The offscreen layer is clipped tightly to
	// the element's snapped box so opaque background pixels never bleed onto
	// neighboring panes or dividers.
	OpaqueBG Color
	// Hole enables pass-through mode for panels hosting native surfaces
	// (such as WebView2 or WPS HWNDs). The layer still acts as a relayout
	// boundary, but does not bake OpHole into an offscreen texture.
	Hole bool
}

// retainedEntry holds the cross-frame cache for a single RetainLayer.
type retainedEntry struct {
	id          uint64
	activeFrame uint64 // rt.frame on which this entry was built as a RetainLayer
	valid       bool   // true once at least one MISS frame has been painted
	hit         bool   // true when the current frame skipped buildFn/layout/paint

	// Cache key captured on the last MISS frame.
	rev              uint64
	w, h             float32
	scale            float32
	opaqueBG         Color
	theme            Theme
	atlasGen         uint64
	paintedTextFrame uint64
	textGen          uint64
	textParams       scene.TextParams

	// Geometry and cached offscreen canvas.
	canvas        *Canvas
	lastArea      Rect
	lastX         float32
	lastY         float32
	lastClip      Rect
	lastWorld     scene.Affine
	ox, oy        float32 // world origin that entry.hits are relative to
	hadAnim       bool
	wakeAt        time.Time
	dirty         bool
	lookDirty     bool
	dirtyFrame    uint64
	focusedWindow bool

	// Flags describing what the retained subtree contained on last MISS.
	hasHole           bool
	hasOverlay        bool
	hasWindowShortcut bool
	hasFocus          bool
	hasSelectable     bool
	hasTextInput      bool

	// Retained subtree metadata for HIT replay & pruning protection.
	states      []*state
	keptIDs     []uint64
	children    []*retainedEntry
	hits        []hit
	focusOrder  []uint64
	focusScopes []focusScope
	labels      []labelNode
	regs        []shortcutReg
	texts       []*state
	groups      []groupEntry

	// Slice markers used during commitElement on MISS.
	hitStart   int
	focusStart int
	labelStart int
	webStart   int
	glassStart int

	// Pre-bound layerKeeper values so assigning e.cache allocates 0 bytes.
	hitKeeper  retainedKeeper
	missKeeper retainedKeeper
}

type groupEntry struct {
	id   uint64
	info groupInfo
}

// retainedKeeper implements layerKeeper for a RetainLayer node.
type retainedKeeper struct {
	entry *retainedEntry
	hit   bool
}

func (rk *retainedKeeper) opaqueLayer() bool {
	return rk.entry != nil && rk.entry.opaqueBG.A == 255
}

func (rk *retainedKeeper) passThrough() bool {
	return rk.entry != nil && rk.entry.hasHole
}

func (rk *retainedKeeper) regionInfo(e *node) (uint64, uint64, bool) {
	if rk.entry != nil && rk.entry.id != 0 {
		return rk.entry.id, rk.entry.rev, true
	}
	return 0, 0, false
}

func (rk *retainedKeeper) area(e *node) Rect {
	if rk.entry != nil && rk.entry.opaqueBG.A == 255 {
		a := Rect{e.x, e.y, e.w, e.h}
		rk.entry.lastArea = a
		return a
	}
	if rk.hit && rk.entry != nil && rk.entry.valid {
		a := rk.entry.lastArea
		dx := e.x - rk.entry.lastX
		dy := e.y - rk.entry.lastY
		return Rect{a.X + dx, a.Y + dy, a.W, a.H}
	}
	a := keptLayer{}.area(e)
	if rk.entry != nil {
		rk.entry.lastArea = a
	}
	return a
}

func (rk *retainedKeeper) draw(cv *Canvas, p *Painter, scale float32, w, h int, ox, oy float32, view Rect, fn func(cp *Painter)) bool {
	entry := rk.entry
	if entry != nil && entry.hasHole {
		return false
	}
	if rk.hit {
		if entry != nil && entry.canvas == cv && cv != nil && cv.cache != nil && cv.cache.painted {
			cc := cv.cache
			if entry.valid && cc.w == w && cc.h == h && cc.scale == scale &&
				entry.atlasGen == p.rt.text.AtlasGen() &&
				p.rt.text.EvictFrame() <= entry.paintedTextFrame {
				if entry.paintedTextFrame < p.minGlyphFrame {
					p.minGlyphFrame = entry.paintedTextFrame
				}
				// Cache hit: skip cv.paint, scene diff, and GPU re-upload; the caller
				// emits a single OpImage quad referencing the existing canvas texture.
				return true
			}
			// Mismatch (dimensions, scale, AtlasGen, EvictFrame, or mid-frame
			// makeRoom() invalidation): keep presenting the already-painted GPU
			// texture this frame so the pane never flashes blank/white, and
			// schedule a full rebuild next frame. Never call cv.drawn(p) or
			// fall through to kl.draw on a HIT node (buildFn was skipped and
			// e.first == nil).
			entry.valid = false
			p.rt.dirtyRetainedLayer(entry.id)
			p.rt.animating = true
			return true
		}
		if entry != nil {
			entry.valid = false
			p.rt.dirtyRetainedLayer(entry.id)
		}
		p.rt.animating = true
		return true
	}
	// On MISS we force a fresh canvas paint (hasVer=false) so an input/hover
	// dirtying with unchanged Rev still updates the offscreen texture.
	kl := keptLayer{opaqueBG: entry.opaqueBG}
	kl.draw(cv, p, scale, w, h, ox, oy, view, fn)
	if entry != nil {
		entry.canvas = cv
		// Preserve build-time animation flags (e.g. Transition / Spring).
		entry.hadAnim = entry.hadAnim || (cv.cache != nil && cv.cache.hadAnim)
		if cv.cache != nil {
			entry.atlasGen = cv.cache.atlasGen
			entry.paintedTextFrame = cv.cache.paintedTextFrame
			if entry.paintedTextFrame < p.minGlyphFrame {
				p.minGlyphFrame = entry.paintedTextFrame
			}
		}
		if p.owner != nil {
			entry.lastX, entry.lastY = p.owner.x, p.owner.y
		}
		entry.valid = cv.cache != nil && cv.cache.painted
	}
	return false
}

// RetainLayer builds or reuses a retained subtree layer identified by key.
// On a cache hit (matching Rev, W, H, scale, theme, text generation, and atlas
// generation with no pending input/animation targeting the layer), buildFn,
// layout, and paint are all skipped and a single OpImage quad referencing the
// existing offscreen GPU texture is emitted.
func RetainLayer(c *Context, key any, spec LayerSpec, buildFn func(c *Context)) Element {
	raw := c.build()
	if raw == nil {
		return Element{}
	}
	if key != nil {
		raw.nextKey, raw.keySet = key, true
	}
	e := coreBox(raw)
	if spec.W > 0 {
		e.Width(spec.W)
	}
	if spec.H > 0 {
		e.Height(spec.H)
	}
	rt := raw.rt
	e.RelayoutBoundary()
	if spec.Hole {
		// Pass-through mode: never bake OpHole into an offscreen texture.
		if entry := rt.retainedLayers[e.id]; entry != nil {
			entry.hasHole = true
			entry.valid = false
			entry.activeFrame = 0
			if len(rt.stateLayer) > 0 {
				for _, st := range entry.states {
					if st != nil && rt.stateLayer[st.id] == entry.id {
						delete(rt.stateLayer, st.id)
					}
				}
			}
			entry.states = entry.states[:0]
		}
		if buildFn != nil {
			e.Children(func() { buildFn(c) })
		}
		return wrapElement(e)
	}

	entry := rt.ensureRetainedLayer(e.id)
	entry.activeFrame = rt.frame
	entry.hit = false
	entry.opaqueBG = spec.OpaqueBG

	// Can this frame skip buildFn, layout, and paint completely?
	if rt.canHitRetainedLayer(entry, e, spec, raw.theme) {
		entry.hit = true
		e.cache = &entry.hitKeeper
		rt.keepRetainedAlive(entry)
		// Replay shortcut registrations so shortcuts inside HIT layers stay live.
		if len(entry.regs) > 0 {
			rt.nextRegs = append(rt.nextRegs, entry.regs...)
		}
		return wrapElement(e)
	}

	// Cache miss: invalidate immediately (only drawn MISS frames restore valid=true)
	// so multi-pass rebuilds or offscreen skips can never falsely hit stale pixels.
	entry.valid = false
	entry.dirty = false
	entry.lookDirty = false
	entry.hasOverlay = false
	entry.hasHole = false
	entry.rev = spec.Rev
	entry.w = spec.W
	entry.h = spec.H
	entry.scale = rt.painted[2]
	entry.opaqueBG = spec.OpaqueBG
	entry.focusedWindow = rt.windowFocused
	if raw.theme != nil {
		entry.theme = *raw.theme
	} else {
		entry.theme = Theme{}
	}
	entry.atlasGen = rt.text.AtlasGen()
	entry.textGen = rt.gen
	entry.textParams = rt.text.TextParams()
	e.cache = &entry.missKeeper

	// Isolate build-time animation & timer flags for this layer, then merge back.
	// Guard rt.wakeAt with rt.wakeMu since scheduleAt may run concurrently.
	savedAnim := rt.animating
	rt.wakeMu.Lock()
	savedWake := rt.wakeAt
	rt.wakeAt = time.Time{}
	rt.wakeMu.Unlock()
	rt.animating = false
	regsBefore := len(rt.nextRegs)
	actionsBefore := len(rt.actions)
	keptLogBefore := len(rt.keptLog)
	overlayBefore := overlayChildCount(rt.c.overlay)

	if buildFn != nil {
		e.Children(func() { buildFn(c) })
	}

	buildAnim := rt.animating
	rt.wakeMu.Lock()
	layerWake := rt.wakeAt
	if !savedWake.IsZero() && (layerWake.IsZero() || savedWake.Before(layerWake)) {
		rt.wakeAt = savedWake
	} else {
		rt.wakeAt = layerWake
	}
	rt.wakeMu.Unlock()
	rt.animating = savedAnim || buildAnim
	entry.hadAnim = buildAnim
	entry.wakeAt = layerWake
	entry.hasOverlay = overlayChildCount(rt.c.overlay) > overlayBefore
	entry.keptIDs = entry.keptIDs[:0]
	for _, id := range rt.keptLog[keptLogBefore:] {
		if rt.kept[id] {
			entry.keptIDs = append(entry.keptIDs, id)
		}
	}

	// Capture shortcuts registered inside this layer (both Element/Context
	// registrations in rt.nextRegs and OnWindowShortcut actions in rt.actions).
	entry.regs = entry.regs[:0]
	entry.hasWindowShortcut = false
	if len(rt.nextRegs) > regsBefore {
		entry.regs = append(entry.regs, rt.nextRegs[regsBefore:]...)
	}
	for i := actionsBefore; i < len(rt.actions); i++ {
		a := rt.actions[i]
		if a.kind == actionWindowShortcut {
			entry.hasWindowShortcut = true
			entry.regs = append(entry.regs, shortcutReg{id: 0, mods: a.mods, key: a.key})
		}
	}
	return wrapElement(e)
}

func overlayChildCount(ov *node) int {
	if ov == nil {
		return 0
	}
	return ov.nchild
}

// CacheOpaque is like Cache, but clears the offscreen layer to bg (when
// bg.A == 255) and paints with opaque=true so subpixel (ClearType) text
// antialiasing is preserved inside the cached texture.
func (e Element) CacheOpaque(bg Color) Element {
	if n := e.lookup(); n != nil {
		n.CacheOpaque(bg)
	}
	return e
}

// CacheOpaqueVersion combines CacheOpaque with CacheVersion.
func (e Element) CacheOpaqueVersion(ver uint64, bg Color) Element {
	if n := e.lookup(); n != nil {
		n.CacheOpaqueVersion(ver, bg)
	}
	return e
}

// RelayoutBoundary marks e as a strict relayout boundary. When e has explicit
// fixed size (Width/Height in DIPs or percent against a definite parent),
// volatility inside e (such as a List or text input) stops at e and does not
// invalidate e's parent or siblings in the layout cache.
func (e Element) RelayoutBoundary() Element {
	if n := e.lookup(); n != nil {
		n.RelayoutBoundary()
	}
	return e
}

// RelayoutBoundary marks the node as a strict relayout boundary for the
// current frame.
func (e *node) RelayoutBoundary() *node {
	if e != nil && e.c != nil && e.c.rt != nil {
		rt := e.c.rt
		if rt.relayoutBounds == nil {
			rt.relayoutBounds = make(map[uint64]uint64)
		}
		rt.relayoutBounds[e.id] = rt.frame
	}
	return e
}

func (rt *engine) isRelayoutBoundary(id uint64) bool {
	return len(rt.relayoutBounds) > 0 && rt.relayoutBounds[id] == rt.frame
}

// isStrictRelayoutBoundary reports whether e is a relayout boundary whose
// outer dimensions cannot depend on its children's intrinsic measurements.
func (e *node) isStrictRelayoutBoundary() bool {
	if !e.c.rt.isRelayoutBoundary(e.id) {
		return false
	}
	p := e.parent
	if e.self == Baseline || (p != nil && p.align == Baseline) {
		return false
	}
	wFixed := e.width.u == unitPx || (e.width.u == unitPercent && p != nil && (p.width.u == unitPx || p.parent == nil))
	hFixed := e.height.u == unitPx || (e.height.u == unitPercent && p != nil && (p.height.u == unitPx || p.parent == nil))
	if !wFixed || !hFixed {
		return false
	}
	// Flex children without clipping/scrolling or explicit min sizes query
	// child intrinsic sizes for automatic minimum sizing (layout.go:988-1005).
	if p != nil && !p.grid && e.flags&flagClip != flagClip && !e.scrolls() {
		if e.minW.set == 0 || e.minH.set == 0 {
			return false
		}
	}
	return true
}

func (rt *engine) ensureRetainedLayer(id uint64) *retainedEntry {
	if rt.retainedLayers == nil {
		rt.retainedLayers = make(map[uint64]*retainedEntry)
	}
	entry := rt.retainedLayers[id]
	if entry == nil {
		entry = &retainedEntry{id: id}
		entry.hitKeeper = retainedKeeper{entry: entry, hit: true}
		entry.missKeeper = retainedKeeper{entry: entry, hit: false}
		rt.retainedLayers[id] = entry
	}
	return entry
}

func (rt *engine) hasHitRetainedLayer() bool {
	for _, entry := range rt.retainedLayers {
		if entry != nil && entry.hit && entry.activeFrame == rt.frame {
			return true
		}
	}
	return false
}

// ensureRetainedBuilt rebuilds once without enabling rt.access when any
// active RetainLayer skipped its subtree on the last frame, so accessibility
// and automation queries see live nodes without turning off RetainLayer
// caching for subsequent frames.
func (rt *engine) ensureRetainedBuilt() {
	if rt.access || rt.inFrame || rt.closed || !rt.hasHitRetainedLayer() {
		return
	}
	rt.accessProbe = true
	defer func() { rt.accessProbe = false }()
	rt.runFrame()
}

func (rt *engine) isRetainedActive(id uint64) (*retainedEntry, bool) {
	if len(rt.retainedLayers) == 0 {
		return nil, false
	}
	entry := rt.retainedLayers[id]
	if entry == nil || entry.activeFrame != rt.frame {
		return nil, false
	}
	return entry, true
}

func (rt *engine) canHitRetainedLayer(entry *retainedEntry, e *node, spec LayerSpec, th *Theme) bool {
	if spec.Rev == 0 || spec.W <= 0 || spec.H <= 0 {
		return false
	}
	if !entry.valid || entry.hasHole || entry.hasOverlay || entry.hadAnim || entry.dirty || entry.lookDirty {
		return false
	}
	if entry.dirtyFrame >= rt.frame {
		return false
	}
	if !entry.wakeAt.IsZero() && !rt.c.now.Before(entry.wakeAt) {
		return false
	}
	if entry.rev != spec.Rev || entry.w != spec.W || entry.h != spec.H || entry.opaqueBG != spec.OpaqueBG {
		return false
	}
	if rt.painted[2] <= 0 || entry.scale != rt.painted[2] {
		return false
	}
	if entry.atlasGen != rt.text.AtlasGen() || entry.textGen != rt.gen || entry.textParams != rt.text.TextParams() {
		return false
	}
	if rt.text.EvictFrame() > entry.paintedTextFrame {
		return false
	}
	if th != nil && entry.theme != *th {
		return false
	}
	if entry.canvas == nil || entry.canvas != e.st.effectLayer || entry.canvas.cache == nil {
		return false
	}
	cc := entry.canvas.cache
	if !cc.painted || cc.hadAnim || cc.w <= 0 || cc.h <= 0 || cc.scale != rt.painted[2] {
		return false
	}
	if entry.canvas.img == nil || entry.canvas.img.W < cc.w || entry.canvas.img.H < cc.h {
		return false
	}
	if spec.OpaqueBG.A == 255 {
		s := rt.painted[2]
		w := int(round((entry.lastX+spec.W)*s) - round(entry.lastX*s))
		h := int(round((entry.lastY+spec.H)*s) - round(entry.lastY*s))
		if w != cc.w || h != cc.h {
			return false
		}
	}
	// Global modes requiring live subtrees.
	if rt.insp.open || rt.access || rt.accessProbe || rt.drag != nil || rt.incoming != nil ||
		len(rt.exits) > 0 || len(rt.bouncing) > 0 || len(rt.snapping) > 0 ||
		len(rt.revealIDs) > 0 || len(rt.clickLater) > 0 || rt.pressEnded != nil {
		return false
	}
	// Focus mismatch (e.g. focus moved into/out of layer or window focus changed).
	focusedInLayer := rt.focused != 0 && (rt.focused == entry.id || rt.stateInLayer(rt.focused, entry.id))
	if focusedInLayer != entry.hasFocus {
		return false
	}
	if entry.hasFocus && entry.focusedWindow != rt.windowFocused {
		return false
	}
	// Active text selection inside a layer with selectable text requires live nodes.
	if entry.hasSelectable && (rt.selection.dragging || rt.selection.scope != 0) {
		return false
	}
	// Check whether any active pointer/scroll/focus interaction targets this layer.
	if rt.layerHasPendingEvent(entry) {
		return false
	}
	return true
}

func (rt *engine) layerHasPendingEvent(entry *retainedEntry) bool {
	if rt.pressed != nil && (rt.pressed.id == entry.id || rt.stateInLayer(rt.pressed.id, entry.id)) {
		return true
	}
	if rt.scrollDrag.st != nil && (rt.scrollDrag.st.id == entry.id || rt.stateInLayer(rt.scrollDrag.st.id, entry.id)) {
		return true
	}
	if len(rt.scrolledIDs) > 0 {
		for _, id := range rt.scrolledIDs {
			if id == entry.id || rt.stateInLayer(id, entry.id) {
				return true
			}
		}
	}
	if len(rt.wheeling) > 0 {
		for _, id := range rt.wheeling {
			if id == entry.id || rt.stateInLayer(id, entry.id) {
				return true
			}
		}
	}
	if entry.hasFocus && (len(rt.keys) > 0 || len(rt.retried) > 0) {
		return true
	}
	if len(rt.keys) > 0 || len(rt.retried) > 0 {
		for _, r := range entry.regs {
			if r.id == entry.id || rt.stateInLayer(r.id, entry.id) {
				return true
			}
		}
	}
	if len(rt.delivered) > 0 {
		for _, r := range rt.delivered {
			if r.id == entry.id || rt.stateInLayer(r.id, entry.id) {
				return true
			}
			if r.id == 0 && entry.hasWindowShortcut {
				for _, reg := range entry.regs {
					if reg.id == 0 && reg.mods == r.mods && reg.key == r.key {
						return true
					}
				}
			}
		}
	}
	return false
}

// rectsIntersect reports whether a and b share positive area.
func rectsIntersect(a, b Rect) bool {
	return a.W > 0 && a.H > 0 && b.W > 0 && b.H > 0 &&
		a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
}

// isNodeWithin reports whether n is ancestor or a descendant of ancestor.
func isNodeWithin(n, ancestor *node) bool {
	for cur := n; cur != nil; cur = cur.parent {
		if cur == ancestor {
			return true
		}
	}
	return false
}

// scrollIntersectsNativeOrOverlay reports whether scrolling container e (with
// visible/border rect scrollRect) overlaps or contains any active WebView,
// native glass placement, or visible/anchored overlay element.
func (rt *engine) scrollIntersectsNativeOrOverlay(e *node, scrollRect Rect) bool {
	for i := range rt.webPlaces {
		wp := &rt.webPlaces[i]
		if isNodeWithin(wp.e, e) {
			return true
		}
		if !wp.inert && rectsIntersect(scrollRect, wp.clip) {
			return true
		}
	}
	for i := range rt.glassPlaces {
		gp := &rt.glassPlaces[i]
		gr := Rect{float32(gp.Clip.X), float32(gp.Clip.Y), float32(gp.Clip.W), float32(gp.Clip.H)}
		if rectsIntersect(scrollRect, gr) {
			return true
		}
	}
	if ov := rt.c.overlay; ov != nil && nodeBlocksScroll(ov, e, scrollRect) {
		return true
	}
	return false
}

// nodeBlocksScroll reports whether any visible descendant of n draws pixels
// overlapping target or is anchored/popover-attached inside scrollNode.
func nodeBlocksScroll(n, scrollNode *node, target Rect) bool {
	for ch := n.first; ch != nil; ch = ch.next {
		if ch.hidden || ch.flags&flagInvisible != 0 {
			continue
		}
		if ch.popover != nil && isNodeWithin(ch.popover, scrollNode) {
			return true
		}
		if ch.attach != 0 && ch.parent != nil && isNodeWithin(ch.parent, scrollNode) {
			return true
		}
		paints := ch.fill != fillColor || ch.bg.A > 0 || ch.hasBorder() || len(ch.shadows) > 0 ||
			ch.kind != kindBox || ch.paintFn != nil || ch.paintAfterFn != nil ||
			ch.webView != nil || ch.effect != nil || ch.blur > 0 ||
			ch.material != nil || ch.styleFn != nil ||
			ch.effectiveBlur() > 0 || (ch.st != nil && ch.st.trec != nil)
		if paints {
			r := Rect{ch.ink[0], ch.ink[1], ch.ink[2] - ch.ink[0], ch.ink[3] - ch.ink[1]}
			if !finite(r.W) || !finite(r.H) || r.W <= 0 || r.H <= 0 {
				r = ch.visualRect(Rect{ch.x, ch.y, ch.w, ch.h})
			}
			if rectsIntersect(r, target) {
				return true
			}
		}
		if nodeBlocksScroll(ch, scrollNode, target) {
			return true
		}
	}
	return false
}

// stateInLayer reports whether id belongs to layerID (directly or via nested layers).
func (rt *engine) stateInLayer(id, layerID uint64) bool {
	if len(rt.stateLayer) == 0 {
		return false
	}
	cur := id
	for range 16 {
		p := rt.stateLayer[cur]
		if p == 0 {
			return false
		}
		if p == layerID {
			return true
		}
		cur = p
	}
	return false
}

// dirtyRetainedLayer marks the retained layer containing id (or id itself) dirty
// for the current/next build pass.
func (rt *engine) dirtyRetainedLayer(id uint64) {
	if len(rt.retainedLayers) == 0 || id == 0 {
		return
	}
	cur := id
	for range 16 {
		if entry := rt.retainedLayers[cur]; entry != nil {
			entry.dirty = true
			entry.dirtyFrame = rt.frame + 1
		}
		p := rt.stateLayer[cur]
		if p == 0 || p == cur {
			return
		}
		cur = p
	}
}

// lookDirtyRetainedLayer marks the retained layer containing id (or id itself)
// as needing a hover-look repaint on its next frame. If the layer HIT on the
// last frame (so e.first == nil), upgrades immediately to a rebuild request so
// hoverLook visuals update reliably.
func (rt *engine) lookDirtyRetainedLayer(id uint64) {
	if len(rt.retainedLayers) == 0 || id == 0 {
		return
	}
	needRebuild := false
	cur := id
	for range 16 {
		if entry := rt.retainedLayers[cur]; entry != nil {
			entry.lookDirty = true
			if entry.hit {
				entry.dirty = true
				entry.dirtyFrame = rt.frame + 1
				needRebuild = true
			}
		}
		p := rt.stateLayer[cur]
		if p == 0 || p == cur {
			break
		}
		cur = p
	}
	if needRebuild {
		if rt.inFrame {
			rt.repaintDue = time.Time{}
			rt.animating = true
			rt.askBuild()
		} else {
			rt.requestFrame()
		}
	}
}

// invalidateRetainedForAtlas invalidates any RetainLayer that HIT on the
// current frame if makeRoom() bumped AtlasGen or EvictFrame mid-frame. The
// retry paint pass still presents the already-rasterized GPU canvas texture
// (see retainedKeeper.draw) and rebuilds on the next frame.
func (rt *engine) invalidateRetainedForAtlas() {
	if len(rt.retainedLayers) == 0 {
		return
	}
	atlasGen := rt.text.AtlasGen()
	evictFrame := rt.text.EvictFrame()
	for _, entry := range rt.retainedLayers {
		if entry == nil || !entry.hit || entry.activeFrame != rt.frame {
			continue
		}
		if entry.atlasGen != atlasGen || evictFrame > entry.paintedTextFrame {
			entry.valid = false
			rt.dirtyRetainedLayer(entry.id)
			rt.animating = true
		}
	}
}

// dirtyAllRetainedLayers marks every retained layer dirty.
func (rt *engine) dirtyAllRetainedLayers() {
	for _, entry := range rt.retainedLayers {
		entry.dirty = true
		entry.dirtyFrame = rt.frame + 1
	}
}

// keepRetainedAlive keeps every state inside a HIT retained layer marked as
// seen in the current frame/pass so prune() does not collect them and
// checkBuilt() invariants remain satisfied.
func (rt *engine) keepRetainedAlive(entry *retainedEntry) {
	for _, s := range entry.states {
		if s == nil {
			continue
		}
		if rt.states[s.id] == s && (s.seen != rt.frame || s.pass != rt.pass) {
			s.seen = rt.frame
			s.pass = rt.pass
			rt.built = append(rt.built, s)
			rt.nbuilt++
		}
	}
	for _, id := range entry.keptIDs {
		if rt.states[id] != nil {
			rt.keepID(id)
		}
	}
	for _, ch := range entry.children {
		if ch == nil {
			continue
		}
		ch.activeFrame = rt.frame
		if s := rt.states[ch.id]; s != nil && (s.seen != rt.frame || s.pass != rt.pass) {
			s.seen = rt.frame
			s.pass = rt.pass
			rt.built = append(rt.built, s)
			rt.nbuilt++
		}
		rt.keepRetainedAlive(ch)
	}
}

// dirtyRetained marks any RetainLayer containing r's bound element(s) dirty
// so programmatic changes (such as ListState.ScrollTo or ScrollState.ScrollTo)
// rebuild the layer on the next frame instead of silently hitting stale UI.
func (r *Handle) dirtyRetained() {
	if r == nil || r.state == nil {
		return
	}
	for _, b := range r.state.bindings {
		if b.closed || b.window == nil || b.window.rt == nil {
			continue
		}
		b.window.rt.dirtyRetainedLayer(b.id)
	}
}

// dropRetainedLayer cleans up tracking records when a layer element is pruned.
func (rt *engine) dropRetainedLayer(id uint64) {
	if len(rt.relayoutBounds) > 0 {
		delete(rt.relayoutBounds, id)
	}
	if len(rt.stateLayer) > 0 {
		delete(rt.stateLayer, id)
	}
	if len(rt.retainedLayers) > 0 {
		if entry := rt.retainedLayers[id]; entry != nil {
			for _, s := range entry.states {
				if s != nil {
					delete(rt.stateLayer, s.id)
				}
			}
			delete(rt.retainedLayers, id)
		}
	}
}

func isPureTranslation(m scene.Affine) bool {
	if !m.Set {
		return true
	}
	return m.A == 1 && m.B == 0 && m.C == 0 && m.D == 1 && m.G == 0 && m.H == 0
}

// beginCommitRetained prepares commit bookkeeping for a retained layer node.
func (rt *engine) beginCommitRetained(e *node, clip Rect) (entry *retainedEntry, prev *retainedEntry) {
	prev = rt.commitLayer
	entry, ok := rt.isRetainedActive(e.id)
	if !ok {
		return nil, prev
	}
	if entry.hit {
		curClip := intersect(e.visualRect(Rect{e.x, e.y, e.w, e.h}), clip)
		dx, dy := e.x-entry.lastX, e.y-entry.lastY
		// If the layer acquired a non-translation transform or its parent clip
		// changed (e.g. outer scroll brought clipped items into view), schedule
		// a fresh rebuild next frame (rt.requestFrame is ignored in-frame).
		if !isPureTranslation(e.world) || !isPureTranslation(entry.lastWorld) ||
			(e.world != entry.lastWorld && (e.world.X-entry.lastWorld.X != dx || e.world.Y-entry.lastWorld.Y != dy)) {
			entry.dirty = true
			entry.dirtyFrame = rt.frame + 1
			rt.animating = true
		} else if curClip != entry.lastClip && (curClip.W != entry.lastClip.W || curClip.H != entry.lastClip.H || curClip.X-entry.lastClip.X != dx || curClip.Y-entry.lastClip.Y != dy) {
			entry.dirty = true
			entry.dirtyFrame = rt.frame + 1
			rt.animating = true
		}
		if dx != 0 || dy != 0 {
			rt.shiftRetainedLayer(entry, dx, dy)
			entry.lastClip = curClip
			entry.lastWorld = e.world
		}
		rt.focusOrder = append(rt.focusOrder, entry.focusOrder...)
		rt.focusScopes = append(rt.focusScopes, entry.focusScopes...)
		rt.labels = append(rt.labels, entry.labels...)
		for _, g := range entry.groups {
			if _, exists := rt.groups[g.id]; !exists {
				rt.groups[g.id] = g.info
			}
		}
		if prev != nil {
			prev.children = append(prev.children, entry)
			if rt.stateLayer == nil {
				rt.stateLayer = make(map[uint64]uint64)
			}
			rt.stateLayer[entry.id] = prev.id
		}
		return entry, prev
	}
	entry.states = entry.states[:0]
	entry.children = entry.children[:0]
	entry.hits = entry.hits[:0]
	entry.texts = entry.texts[:0]
	entry.groups = entry.groups[:0]
	entry.hasFocus = false
	entry.hasSelectable = false
	entry.hasTextInput = false
	entry.hitStart = len(rt.hits)
	entry.focusStart = len(rt.focusOrder)
	entry.labelStart = len(rt.labels)
	entry.webStart = len(rt.webPlaces)
	entry.glassStart = len(rt.glassPlaces)
	entry.ox, entry.oy = e.x, e.y
	entry.lastClip = intersect(e.visualRect(Rect{e.x, e.y, e.w, e.h}), clip)
	entry.lastWorld = e.world
	if prev != nil {
		prev.children = append(prev.children, entry)
		if rt.stateLayer == nil {
			rt.stateLayer = make(map[uint64]uint64)
		}
		rt.stateLayer[entry.id] = prev.id
	}
	rt.commitLayer = entry
	return entry, prev
}

// endCommitRetained finalizes retained-layer metadata after committing children.
func (rt *engine) endCommitRetained(e *node, entry, prev *retainedEntry) {
	rt.commitLayer = prev
	if entry == nil || entry.hit {
		return
	}
	// If any WebView or NativeGlass was found inside this layer (even clipped
	// out), degrade to pass-through WITHOUT mutating e.cache (checkBuilt!) and
	// WITHOUT truncating rt.hits (wp.covers index safety!).
	if entry.hasHole || len(rt.webPlaces) > entry.webStart || len(rt.glassPlaces) > entry.glassStart {
		entry.hasHole = true
		entry.valid = false
		entry.activeFrame = 0
		if prev != nil {
			prev.hasHole = true
		}
		return
	}
	// Capture focusOrder, focusScopes, labels delta.
	entry.focusOrder = append(entry.focusOrder[:0], rt.focusOrder[entry.focusStart:]...)
	entry.focusScopes = append(entry.focusScopes[:0], rt.focusScopes[entry.focusStart:]...)
	entry.labels = append(entry.labels[:0], rt.labels[entry.labelStart:]...)

	// Capture any focus group owned by this layer (group IDs live on focusScopes).
	for _, sc := range entry.focusScopes {
		if sc.group == 0 {
			continue
		}
		if info, ok := rt.groups[sc.group]; ok {
			dup := false
			for _, existing := range entry.groups {
				if existing.id == sc.group {
					dup = true
					break
				}
			}
			if !dup {
				entry.groups = append(entry.groups, groupEntry{id: sc.group, info: info})
			}
		}
	}

	// Capture child hits in layer-local coordinates and collapse rt.hits to
	// the single layer AABB entry already emitted for e (two-level hit test).
	if len(rt.hits) > entry.hitStart {
		childHits := rt.hits[entry.hitStart:]
		if cap(entry.hits) < len(childHits) {
			entry.hits = make([]hit, len(childHits))
		} else {
			entry.hits = entry.hits[:len(childHits)]
		}
		for i, h := range childHits {
			h.r.X -= e.x
			h.r.Y -= e.y
			entry.hits[i] = h
		}
		clear(childHits)
		rt.hits = rt.hits[:entry.hitStart]
	}
	// If the layer itself had flagPassThrough, keep a sentinel hit so children
	// inside it remain reachable during two-level hit testing.
	if e.flags&flagPassThrough != 0 && len(entry.hits) > 0 {
		rt.hits = append(rt.hits, hit{st: e.st, r: Rect{e.x, e.y, e.w, e.h}, flags: e.flags})
	}
	entry.lastX, entry.lastY = e.x, e.y
}

func (rt *engine) shiftRetainedLayer(entry *retainedEntry, dx, dy float32) {
	entry.lastX += dx
	entry.lastY += dy
	entry.lastArea.X += dx
	entry.lastArea.Y += dy
	entry.ox += dx
	entry.oy += dy
	for _, s := range entry.states {
		if s == nil {
			continue
		}
		shiftStatePos(s, dx, dy)
	}
	for i := range entry.labels {
		entry.labels[i].r.X += dx
		entry.labels[i].r.Y += dy
	}
	for _, ch := range entry.children {
		if ch == nil {
			continue
		}
		if s := rt.states[ch.id]; s != nil {
			shiftStatePos(s, dx, dy)
		}
		rt.shiftRetainedLayer(ch, dx, dy)
	}
}

func shiftStatePos(s *state, dx, dy float32) {
	s.x += dx
	s.y += dy
	s.cx += dx
	s.cy += dy
	s.vx += dx
	s.vy += dy
	if s.world.Set {
		s.world.X += dx
		s.world.Y += dy
	}
	if s.clips {
		s.clipRect.X += dx
		s.clipRect.Y += dy
	}
	if s.selfClips {
		s.selfClip.X += dx
		s.selfClip.Y += dy
	}
}

// hitRetained performs the second-level hit test inside a retained layer's
// local hits[] slice after the coarse layer AABB matched.
func (rt *engine) hitRetained(entry *retainedEntry, x, y float32, scrolled, builtOnly bool, chain []uint64) ([]uint64, bool) {
	lx, ly := x-entry.ox, y-entry.oy
	for j := len(entry.hits) - 1; j >= 0; j-- {
		lh := &entry.hits[j]
		if builtOnly && (lh.st.seen != rt.frame || lh.st.pass != rt.pass) {
			continue
		}
		if !scrolled && !lh.st.world.Set && (lx < lh.r.X || ly < lh.r.Y || lx >= lh.r.X+lh.r.W || ly >= lh.r.Y+lh.r.H) {
			continue
		}
		wr := Rect{lh.r.X + entry.ox, lh.r.Y + entry.oy, lh.r.W, lh.r.H}
		if scrolled {
			if !rt.containsScrolled(lh.st, wr, x, y, true) {
				continue
			}
		} else if !rt.contains(lh.st, wr, x, y) {
			continue
		}
		if child, ok := rt.isRetainedActive(lh.st.id); ok {
			if c, ok := rt.hitRetained(child, x, y, scrolled, builtOnly, chain); ok {
				return c, true
			}
			if lh.flags&flagPassThrough != 0 {
				continue
			}
		}
		for s := lh.st; s != nil; s = rt.states[s.parent] {
			chain = append(chain, s.id)
			if s.parent == 0 {
				break
			}
		}
		return chain, true
	}
	return chain, false
}

// appendRetainedTexts replays retained selectable text paragraphs for HIT layers.
func (rt *engine) appendRetainedTexts(root *node) {
	if len(rt.retainedLayers) == 0 {
		return
	}
	var walk func(entry *retainedEntry)
	walk = func(entry *retainedEntry) {
		if entry.hit && entry.hasSelectable {
			rt.texts = append(rt.texts, entry.texts...)
			return
		}
		for _, ch := range entry.children {
			if ch != nil {
				walk(ch)
			}
		}
	}
	for _, entry := range rt.retainedLayers {
		if entry.activeFrame == rt.frame && rt.stateLayer[entry.id] == 0 {
			walk(entry)
		}
	}
}

// dirtyRetainedForHover marks retained layers whose hover-dependent elements
// entered or left the hover chain.
func (rt *engine) dirtyRetainedForHover(old, chain []uint64) {
	if len(rt.retainedLayers) == 0 {
		return
	}
	for _, ids := range [2][]uint64{old, chain} {
		for _, id := range ids {
			if slices.Contains(old, id) && slices.Contains(chain, id) {
				continue
			}
			s := rt.states[id]
			if s == nil {
				continue
			}
			switch {
			case s.hoverBuilt || s.tip || s.flags&flagHover != 0 && !s.hoverLook || s.trec != nil || s.flags&flagTrackPointer != 0:
				rt.dirtyRetainedLayer(id)
			case s.hoverLook || s.barHoverLook:
				rt.lookDirtyRetainedLayer(id)
			}
		}
	}
}
