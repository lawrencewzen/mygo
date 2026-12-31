package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func TestHandleFocusedClearsWhenPrunedWithoutReplacement(t *testing.T) {
	mounted := true
	val := "hello"
	var ref Handle
	var focused bool
	tt := NewTester(func(c *Context) {
		Column(c).Size(300, 120).Children(func() {
			if mounted {
				TextInputBase(c, &val).Ref(&ref).Size(200, 30).Label("ephemeral")
			}
		})
		focused = ref.Focused(c)
	}, 300, 120)

	if focused {
		t.Fatal("expected Focused=false initially")
	}
	info, ok := tt.Access("ephemeral")
	if !ok {
		t.Fatal("ephemeral input missing")
	}
	tt.ClickAt(info.Bounds.X+10, info.Bounds.Y+10)
	tt.Frame()
	if !focused {
		t.Fatal("expected Focused=true after click")
	}
	if _, active := tt.TextCaret(); !active {
		t.Fatal("expected active text caret while mounted and focused")
	}

	// Single tt.Frame() (which settles animating frames scheduled by prune())
	// must clear rt.focused, update Handle.Focused(c) to false, deactivate IME,
	// and settle cleanly with no lingering pending frame.
	mounted = false
	tt.Frame()
	if tt.rt.focused != 0 {
		t.Fatalf("expected rt.focused cleared to 0 after focused control unmounted, got %d", tt.rt.focused)
	}
	if focused {
		t.Fatal("expected Handle.Focused(c)=false after single settled Frame on unmount")
	}
	if tt.FramePending() {
		t.Fatal("expected no lingering pending frame after unmount focus clear converged")
	}
	if _, active := tt.TextCaret(); active {
		t.Fatal("expected text caret inactive after focused control unmounted")
	}
}

func TestFocusTargetForwardsPointerDownWithoutDisturbingIMEOrButtons(t *testing.T) {
	val := "hello"
	var inpRef, focusBtnRef Handle
	var inpFocused, focusBtnFocused, composing, sawFocusLeft bool
	keepClicks, focusClicks, disClicks, customDowns := 0, 0, 0, 0
	outerRightClicks, outerMiddlePresses := 0, 0
	var customBounds, staticBounds Rect

	tt := NewTester(func(c *Context) {
		outer := Column(c.Key("outer")).Size(440, 180).Padding(20)
		outer.Children(func() {
			shell := Row(c.Key("shell")).
				Size(380, 36).
				Padding(0, 8, 0, 28).
				Gap(6).
				AlignItems(Center).
				Role(RoleNone).
				Cursor(CursorText)
			var inp Element
			shell.Children(func() {
				staticLbl := Text(c.Key("prefix"), "Q").Shrink(0)
				staticBounds = staticLbl.Bounds()

				inp = TextInputBase(c.Key("inp"), &val).
					Ref(&inpRef).
					Grow(1).
					FillHeight().
					Label("target-input")
				composing = inp.Composing()
				if inp.FocusLeft() {
					sawFocusLeft = true
				}

				custom := Box(c.Key("custom")).Size(20, 20).Shrink(0).HandleInput(func(ev InputEvent) bool {
					if ev.Kind == InputPointerDown && ev.Button == 0 {
						customDowns++
						return true
					}
					return false
				})
				customBounds = custom.Bounds()

				keepBtn := ButtonBase(c.Key("keep")).
					Size(24, 24).
					Cursor(CursorPointer).
					Label("keep-btn").
					KeepFocus()
				if keepBtn.Clicked() {
					keepClicks++
				}

				focusBtn := ButtonBase(c.Key("focus")).
					Ref(&focusBtnRef).
					Size(24, 24).
					Focusable().
					Cursor(CursorPointer).
					Label("focus-btn")
				if focusBtn.Clicked() {
					focusClicks++
				}

				disBtn := ButtonBase(c.Key("dis")).
					Size(24, 24).
					Disabled(true).
					Label("dis-btn")
				if disBtn.Clicked() {
					disClicks++
				}
			})
			shell.FocusTarget(inp)
		})
		if outer.RightClicked() {
			outerRightClicks++
		}
		if btn, ok := outer.PressedButton(); ok && btn == 2 {
			outerMiddlePresses++
		}
		inpFocused = inpRef.Focused(c)
		focusBtnFocused = focusBtnRef.Focused(c)
	}, 440, 180)
	tt.Frame() // populate committed Element.Bounds()

	// Unfocused KeepFocus child button must NOT steal/grant focus to inp.
	keepInfo, ok := tt.Access("keep-btn")
	if !ok {
		t.Fatal("keep-btn missing")
	}
	tt.ClickAt(keepInfo.Bounds.X+keepInfo.Bounds.W/2, keepInfo.Bounds.Y+keepInfo.Bounds.H/2)
	if keepClicks != 1 || inpFocused {
		t.Fatalf("expected unfocused keep-btn click=1 without focusing inp, got clicks=%d focused=%v", keepClicks, inpFocused)
	}

	// Child HandleInput widget takes its own primary press without forwarding focus via shell.
	if customBounds.W <= 0 {
		t.Fatal("custom HandleInput child missing bounds")
	}
	tt.ClickAt(customBounds.X+customBounds.W/2, customBounds.Y+customBounds.H/2)
	if customDowns != 1 || inpFocused {
		t.Fatalf("expected HandleInput child to consume press without focusing inp (downs=%d focused=%v)", customDowns, inpFocused)
	}

	// Right-click and middle-click on shell padding must reach ancestor outer container.
	padX, padY := float32(30), float32(38)
	tt.RightClickAt(padX, padY)
	if outerRightClicks != 1 || inpFocused {
		t.Fatalf("expected right-click on shell padding to reach outer RightClicked without focusing inp (right=%d focused=%v)", outerRightClicks, inpFocused)
	}
	tt.PressButton(2, padX, padY)
	tt.ReleaseButton(2, padX, padY)
	if outerMiddlePresses == 0 || inpFocused {
		t.Fatalf("expected middle-click on shell padding to reach outer PressedButton without focusing inp (middle=%d focused=%v)", outerMiddlePresses, inpFocused)
	}

	// Primary pointerDown on left padding while unfocused: verify SYNCHRONOUS
	// focus and IME activation BEFORE runFrame() even runs.
	tt.Move(padX, padY)
	if got := tt.Cursor(); got != CursorText {
		t.Fatalf("expected CursorText on shell padding, got %v", got)
	}
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: float64(padX), Y: float64(padY), Button: 0, Clicks: 1})
	if tt.rt.focused == 0 {
		t.Fatal("expected rt.focused set synchronously on PointerDown before runFrame")
	}
	if !tt.h.ime.Active || tt.h.ime.Client == nil {
		t.Fatalf("expected IME active synchronously on PointerDown before runFrame (active=%v client=%v)", tt.h.ime.Active, tt.h.ime.Client)
	}
	tt.Frame()
	if !inpFocused {
		t.Fatal("expected input focused on pointerDown of shell padding")
	}
	tt.Move(4, 4)
	tt.Release(4, 4)
	if !inpFocused {
		t.Fatal("expected input to remain focused after sliding outside shell padding and releasing")
	}

	// Start active IME composition, then press shell padding and slide outside:
	// rt.focused must never clear, IME client must not be replaced/released, FocusLeft must not fire.
	tt.send(platform.SurfaceEvent{Kind: platform.TextComposition, Text: "nihao", Caret: 5})
	if !composing {
		t.Fatal("expected IME composing=true before pressing shell padding")
	}
	imeClientBefore := tt.h.ime.Client
	sawFocusLeft = false
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: float64(padX), Y: float64(padY), Button: 0, Clicks: 1})
	if tt.rt.focused == 0 || tt.h.ime.Client != imeClientBefore || !tt.h.ime.Active {
		t.Fatalf("expected PointerDown on focused shell padding to preserve focused=%d and IME client without release", tt.rt.focused)
	}
	tt.Frame()
	if !inpFocused || !composing || sawFocusLeft {
		t.Fatalf("expected focused=true composing=true focusLeft=false during padding press (focused=%v composing=%v left=%v)", inpFocused, composing, sawFocusLeft)
	}
	tt.Move(4, 4)
	tt.Release(4, 4)
	if !inpFocused || !composing || sawFocusLeft || tt.h.ime.Client != imeClientBefore {
		t.Fatalf("expected IME composition intact after slide-out release (focused=%v composing=%v left=%v sameClient=%v)", inpFocused, composing, sawFocusLeft, tt.h.ime.Client == imeClientBefore)
	}
	tt.send(platform.SurfaceEvent{Kind: platform.TextComposition, Text: "", Caret: 0})

	// Blur then click static Text inside shell: must focus inp.
	tt.ClickAt(4, 4)
	if inpFocused {
		t.Fatal("expected blur after clicking outside")
	}
	if staticBounds.W <= 0 {
		t.Fatal("static prefix text missing bounds")
	}
	tt.ClickAt(staticBounds.X+staticBounds.W/2, staticBounds.Y+staticBounds.H/2)
	if !inpFocused {
		t.Fatal("expected clicking static text inside FocusTarget shell to focus inp")
	}

	// Child KeepFocus button while focused keeps focus on input and fires its click.
	tt.ClickAt(keepInfo.Bounds.X+keepInfo.Bounds.W/2, keepInfo.Bounds.Y+keepInfo.Bounds.H/2)
	if keepClicks != 2 || !inpFocused {
		t.Fatalf("expected keep-btn click=2 and inpFocused=true, got clicks=%d focused=%v", keepClicks, inpFocused)
	}

	// Child Focusable button (without KeepFocus) takes focus itself instead of being hijacked by shell.
	focusInfo, ok := tt.Access("focus-btn")
	if !ok {
		t.Fatal("focus-btn missing")
	}
	tt.ClickAt(focusInfo.Bounds.X+focusInfo.Bounds.W/2, focusInfo.Bounds.Y+focusInfo.Bounds.H/2)
	if focusClicks != 1 || !focusBtnFocused || inpFocused {
		t.Fatalf("expected focus-btn to receive click and own focus (clicks=%d btnFocused=%v inpFocused=%v)", focusClicks, focusBtnFocused, inpFocused)
	}

	// Disabled child button must NOT forward focus to input via outer shell.
	tt.ClickAt(4, 4)
	disInfo, ok := tt.Access("dis-btn")
	if !ok {
		t.Fatal("dis-btn missing")
	}
	tt.ClickAt(disInfo.Bounds.X+disInfo.Bounds.W/2, disInfo.Bounds.Y+disInfo.Bounds.H/2)
	if disClicks != 0 || inpFocused {
		t.Fatalf("expected disabled child button not to fire or focus input (clicks=%d inpFocused=%v)", disClicks, inpFocused)
	}
}

func TestFocusTargetDragWindowDisabledHiddenAndChains(t *testing.T) {
	disVal, outerVal, hiddenVal, ignoreVal, chainVal, searchVal, selVal := "locked", "outer", "hidden", "ignore", "chain", "find", "sel"
	var disRef, outerRef, hiddenRef, ignoreRef, chainRef, searchRef, selRef Handle
	var disFocused, outerFocused, hiddenFocused, ignoreFocused, chainFocused, chainOuterFocused, searchFocused, selFocused bool
	var sameDragBounds, innerDisBounds, hiddenShellBounds, ignoreShellBounds, multiOuterBounds, searchBounds, selStaticBounds Rect
	var cycleFocusTriggered bool

	tt := NewTester(func(c *Context) {
		Column(c).Size(420, 380).DragWindow().Padding(10).Gap(8).Children(func() {
			// 1. Disabled target inside ancestor DragWindow + nested under outer FocusTarget shell.
			var outerInp Element
			outerShell := Row(c.Key("outer-shell")).Size(380, 36).Padding(0, 8).Gap(8).AlignItems(Center)
			outerShell.Children(func() {
				var disInp Element
				innerDis := Row(c.Key("inner-dis-shell")).Size(160, 30).Padding(0, 8, 0, 24)
				innerDis.Children(func() {
					disInp = TextInputBase(c.Key("dis-inp"), &disVal).Ref(&disRef).Disabled(true).Grow(1).FillHeight()
				})
				innerDis.FocusTarget(disInp)
				innerDisBounds = innerDis.Bounds()

				outerInp = TextInputBase(c.Key("outer-inp"), &outerVal).Ref(&outerRef).Grow(1).FillHeight()
			})
			outerShell.FocusTarget(outerInp)

			// 2. Same node with both DragWindow() and FocusTarget(inp).
			var sameInp Element
			sameShell := Row(c.Key("same-drag-shell")).Size(260, 30).Padding(0, 8, 0, 24).DragWindow()
			sameShell.Children(func() {
				sameInp = TextInputBase(c.Key("same-inp"), &disVal).Disabled(true).Grow(1).FillHeight()
			})
			sameShell.FocusTarget(sameInp)
			sameDragBounds = sameShell.Bounds()

			// 3. Hidden target and IgnoreInput target behind visible shells.
			var hiddenInp Element
			hiddenShell := Row(c.Key("hidden-shell")).Size(260, 28).Padding(0, 8, 0, 24)
			hiddenShell.Children(func() {
				hiddenInp = TextInputBase(c.Key("hidden-inp"), &hiddenVal).Ref(&hiddenRef).Hidden(true).Grow(1).FillHeight()
			})
			hiddenShell.FocusTarget(hiddenInp)
			hiddenShellBounds = hiddenShell.Bounds()

			var ignoreInp Element
			ignoreShell := Row(c.Key("ignore-shell")).Size(260, 28).Padding(0, 8, 0, 24)
			ignoreShell.Children(func() {
				ignoreInp = TextInputBase(c.Key("ignore-inp"), &ignoreVal).Ref(&ignoreRef).IgnoreInput(true).Grow(1).FillHeight()
			})
			ignoreShell.FocusTarget(ignoreInp)
			ignoreShellBounds = ignoreShell.Bounds()

			// 4. Multi-hop FocusTarget called outer-before-inner.
			multiOuter := Row(c.Key("multi-outer")).Size(260, 28).Padding(0, 8, 0, 24)
			var multiInner, chainInp Element
			multiOuter.Children(func() {
				multiInner = Row(c.Key("multi-inner")).Grow(1).FillHeight()
				multiOuter.FocusTarget(multiInner)
				multiInner.Children(func() {
					chainInp = TextInputBase(c.Key("chain-inp"), &chainVal).Ref(&chainRef).Grow(1).FillHeight()
				})
				multiInner.FocusTarget(chainInp)
			})
			multiOuterBounds = multiOuter.Bounds()
			chainOuterFocused = multiOuter.Focused()

			// 5. Built-in SearchField (reuses field().focusTo) keeps focus synchronously on padding press.
			sf := SearchField(c.Key("builtin-sf"), &searchVal).Ref(&searchRef).Width(260)
			searchBounds = sf.Bounds()
			searchFocused = sf.Focused()

			// 6. FocusTarget shell nested inside a Selectable() box: static text inside shell
			// must NOT be captured by outer text selection, so clicking it focuses selInp.
			Box(c.Key("sel-wrap")).Selectable().Children(func() {
				var selInp Element
				selShell := Row(c.Key("sel-shell")).Size(260, 28).Padding(0, 8).Gap(6).AlignItems(Center)
				selShell.Children(func() {
					lbl := Text(c.Key("sel-prefix"), "S").Shrink(0)
					selStaticBounds = lbl.Bounds()
					selInp = TextInputBase(c.Key("sel-inp"), &selVal).Ref(&selRef).Grow(1).FillHeight()
				})
				selShell.FocusTarget(selInp)
			})

			// 7. Self-cycle and mutual cycle must not panic or hang on Focus/Focused/click.
			a := Box(c.Key("cycle-a")).Size(10, 10)
			b := Box(c.Key("cycle-b")).Size(10, 10)
			a.FocusTarget(b)
			b.FocusTarget(a)
			if cycleFocusTriggered {
				a.Focus()
			}
			_ = a.Focused()
			_ = b.Focused()
			a.FocusTarget(a)
			_ = a.Focused()
		})
		disFocused = disRef.Focused(c)
		outerFocused = outerRef.Focused(c)
		hiddenFocused = hiddenRef.Focused(c)
		ignoreFocused = ignoreRef.Focused(c)
		chainFocused = chainRef.Focused(c)
		selFocused = selRef.Focused(c)
	}, 420, 380)
	tt.Frame() // populate committed Element.Bounds()

	doubleClickAt := func(x, y float32) {
		tt.ClickAt(x, y)
		tt.ClickAt(x, y)
	}

	// Ancestor DragWindow + nested disabled FocusTarget: not a drag region,
	// double-click must NOT trigger titleBarDoubleClicked, and must NOT leak focus to outerShell's input.
	ix, iy := innerDisBounds.X+8, innerDisBounds.Y+innerDisBounds.H/2
	if tt.rt.dragRegionAt(ix, iy) {
		t.Fatal("expected disabled FocusTarget shell padding not to be a DragWindow region")
	}
	doubleClickAt(ix, iy)
	if tt.h.titleDoubles != 0 {
		t.Fatalf("expected double-clicking disabled FocusTarget padding inside DragWindow not to maximize, got titleDoubles=%d", tt.h.titleDoubles)
	}
	if disFocused || outerFocused {
		t.Fatalf("expected disabled inner FocusTarget neither to focus itself nor leak to outer shell (dis=%v outer=%v)", disFocused, outerFocused)
	}

	// Same-node DragWindow().FocusTarget(inp): dragRegionAt==false and double-click must NOT maximize.
	sx, sy := sameDragBounds.X+8, sameDragBounds.Y+sameDragBounds.H/2
	if tt.rt.dragRegionAt(sx, sy) {
		t.Fatal("expected same-node DragWindow+FocusTarget not to be a drag region")
	}
	doubleClickAt(sx, sy)
	if tt.h.titleDoubles != 0 {
		t.Fatalf("expected double-clicking same-node DragWindow+FocusTarget not to maximize, got titleDoubles=%d", tt.h.titleDoubles)
	}

	// Hidden and IgnoreInput targets must not gain focus or activate IME when their visible shell is clicked.
	tt.ClickAt(hiddenShellBounds.X+8, hiddenShellBounds.Y+hiddenShellBounds.H/2)
	if hiddenFocused || tt.rt.focused != 0 || tt.h.ime.Active {
		t.Fatalf("expected Hidden FocusTarget not to gain focus or activate IME (focused=%v rt=%d ime=%v)", hiddenFocused, tt.rt.focused, tt.h.ime.Active)
	}
	tt.ClickAt(ignoreShellBounds.X+8, ignoreShellBounds.Y+ignoreShellBounds.H/2)
	if ignoreFocused || tt.rt.focused != 0 || tt.h.ime.Active {
		t.Fatalf("expected IgnoreInput FocusTarget not to gain focus or activate IME (focused=%v rt=%d ime=%v)", ignoreFocused, tt.rt.focused, tt.h.ime.Active)
	}

	// Multi-hop outer->inner->inp (bound outer-before-inner) forwards pointerDown and Focused().
	tt.ClickAt(multiOuterBounds.X+8, multiOuterBounds.Y+multiOuterBounds.H/2)
	if !chainFocused || !chainOuterFocused {
		t.Fatalf("expected multi-hop FocusTarget to focus leaf input and report Focused()=true (leaf=%v outer=%v)", chainFocused, chainOuterFocused)
	}

	// Built-in SearchField: pressing its left padding focuses synchronously on PointerDown and activates IME.
	tt.ClickAt(4, 4)
	sfx, sfy := searchBounds.X+6, searchBounds.Y+searchBounds.H/2
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerDown, X: float64(sfx), Y: float64(sfy), Button: 0, Clicks: 1})
	if tt.rt.focused == 0 || !tt.h.ime.Active {
		t.Fatalf("expected built-in SearchField padding PointerDown to focus synchronously and activate IME (focused=%d ime=%v)", tt.rt.focused, tt.h.ime.Active)
	}
	tt.Frame()
	if !searchFocused {
		t.Fatal("expected built-in SearchField focused after padding PointerDown")
	}
	tt.rt.event(platform.SurfaceEvent{Kind: platform.PointerUp, X: float64(sfx), Y: float64(sfy), Button: 0, Clicks: 1})
	tt.Frame()

	// Static text inside FocusTarget shell nested under Selectable() focuses selInp.
	tt.ClickAt(4, 4)
	tt.ClickAt(selStaticBounds.X+selStaticBounds.W/2, selStaticBounds.Y+selStaticBounds.H/2)
	if !selFocused {
		t.Fatal("expected clicking static text inside FocusTarget shell nested in Selectable box to focus selInp")
	}

	// Exercise cycle Focus() path cleanly.
	cycleFocusTriggered = true
	tt.Frame()
}
