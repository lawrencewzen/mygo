package terminal

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestTerminalSetVisibleRedrawGating(t *testing.T) {
	var calls atomic.Int32
	draw := func() { calls.Add(1) }

	term := &Terminal{}
	term.draw.Store(&draw)

	if !term.Visible() {
		t.Fatal("new terminal should be visible by default")
	}

	// While visible, redraw calls through immediately.
	term.redraw()
	if got := calls.Load(); got != 1 {
		t.Fatalf("visible redraw calls = %d, want 1", got)
	}

	// Hiding suppresses redraws while coalescing pending output.
	term.SetVisible(false)
	if term.Visible() {
		t.Fatal("expected Visible() == false after SetVisible(false)")
	}
	for range 20 {
		term.redraw()
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("hidden redraw calls = %d, want 1", got)
	}

	// Showing again with pending output triggers exactly one redraw.
	term.SetVisible(true)
	if !term.Visible() {
		t.Fatal("expected Visible() == true after SetVisible(true)")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("show-after-dirty redraw calls = %d, want 2", got)
	}

	// Hide and show with NO output: zero extra redraws.
	term.SetVisible(false)
	term.SetVisible(true)
	if got := calls.Load(); got != 2 {
		t.Fatalf("show-without-dirty redraw calls = %d, want 2", got)
	}
}

func TestTerminalSetVisibleWritesBufferWhileHidden(t *testing.T) {
	loadLib(t)
	term, err := New(Options{Conn: newPipe(), NoBlink: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()

	var calls atomic.Int32
	draw := func() { calls.Add(1) }
	term.draw.Store(&draw)

	term.SetVisible(false)
	term.write([]byte("hello hidden buffer"))
	if got := calls.Load(); got != 0 {
		t.Fatalf("hidden write triggered %d redraws, want 0", got)
	}

	// Output must still be parsed into the Ghostty VT buffer while hidden.
	term.mu.Lock()
	text := term.term.Text()
	term.mu.Unlock()
	if !strings.Contains(text, "hello hidden buffer") {
		t.Fatalf("buffer text = %q, want to contain %q", text, "hello hidden buffer")
	}

	// Switching back to visible triggers exactly one catch-up redraw.
	term.SetVisible(true)
	if got := calls.Load(); got != 1 {
		t.Fatalf("SetVisible(true) triggered %d redraws, want 1", got)
	}
}

func TestTerminalSetVisibleConcurrentRace(t *testing.T) {
	var calls atomic.Int32
	draw := func() { calls.Add(1) }
	term := &Terminal{}
	term.draw.Store(&draw)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 5000 {
			term.redraw()
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 2000 {
			term.SetVisible(i%2 == 0)
		}
		term.SetVisible(true)
	}()
	wg.Wait()
	if calls.Load() == 0 {
		t.Fatal("lost wakeup: concurrent redraw + SetVisible(true) produced 0 calls")
	}
}
