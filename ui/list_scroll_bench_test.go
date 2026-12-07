package ui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// makeChatMessages builds 200 deterministic, variable-height rich Markdown
// messages (headings, paragraphs with inline code & links, a 20-line code
// block, and bullet lists) for chat-scroll benchmarks.
func makeChatMessages(n int) []string {
	msgs := make([]string, n)
	for i := range n {
		var sb strings.Builder
		fmt.Fprintf(&sb, "## Response #%d: Rendering Pipeline Analysis\n\n", i+1)
		fmt.Fprintf(&sb,
			"Inspecting [`ui.List`](https://example.com/mygo/ui/list/%d) and `rt.containsScrolled` "+
				"with inline `TextLayout` caching across frame %d. "+
				"See [architecture notes](https://example.com/docs/arch#%d) for details.\n\n",
			i, i*3, i,
		)
		if i%3 != 0 {
			fmt.Fprintf(&sb,
				"Additional context for message %d: when the viewport scrolls smoothly at 60–120Hz, "+
					"`markdown.View` lays out headings, paragraphs, code blocks, and list items.\n\n",
				i,
			)
		}
		sb.WriteString("```go\n")
		for line := 1; line <= 20; line++ {
			fmt.Fprintf(&sb, "func step%02d_%d(offset float32) float32 { return offset + %d.0 }\n", line, i, line)
		}
		sb.WriteString("```\n\n")
		bullets := 3 + (i % 4)
		for b := 1; b <= bullets; b++ {
			fmt.Fprintf(&sb, "- Item %d.%d: verify `prune()` eviction and [link %d](https://example.com/item/%d/%d)\n", i, b, b, i, b)
		}
		msgs[i] = sb.String()
	}
	return msgs
}

// scrollStep oscillates smoothly through the list by step DIPs per op,
// reversing direction when reaching the top or bottom of the 200-row list.
func scrollBounce(tt *ui.Tester, list *ui.ListState, n int, x, y, step float32, dir *float32) {
	first, last := list.Visible()
	if *dir > 0 && last >= n-1 {
		*dir = -1
	} else if *dir < 0 && first == 0 {
		*dir = 1
	}
	tt.Scroll(x, y, 0, (*dir)*step)
}

// BenchmarkListScrollSteady measures steady 24px/frame wheel/trackpad
// scrolling through a 200-row variable-height ui.List of rich Markdown.
func BenchmarkListScrollSteady(b *testing.B) {
	const numRows = 200
	msgs := makeChatMessages(numRows)
	mdOpts := &markdown.Options{}
	var list ui.ListState

	tt := ui.NewTester(func(c *ui.Context) {
		ui.List(c.Key("chat"), &list, numRows).Grow(1).Padding(12).Rows(func(row ui.ListRow) {
			ui.Column(row.Context).Padding(8, 12).Children(func() {
				markdown.View(row.Context, msgs[row.Index], mdOpts)
			})
		})
	}, 980, 720)

	for range 5 {
		tt.Frame()
	}

	dir := float32(1)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		scrollBounce(tt, &list, numRows, 490, 360, 24, &dir)
	}
}

// BenchmarkListScrollScrub measures rapid back-and-forth scrubbing across 60
// rows (jumping down 40 rows then back up 40 rows in a cycle), exercising
// rt.prune() eviction, scroll-back re-entry, and text layout caching.
func BenchmarkListScrollScrub(b *testing.B) {
	const numRows = 200
	msgs := makeChatMessages(numRows)
	mdOpts := &markdown.Options{}
	targets := []int{20, 60, 40, 80}

	run := func(b *testing.B, retain int) {
		list := ui.ListState{Retain: retain}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.List(c.Key("chat-scrub"), &list, numRows).Grow(1).Padding(12).Rows(func(row ui.ListRow) {
				ui.Column(row.Context).Padding(8, 12).Children(func() {
					markdown.View(row.Context, msgs[row.Index], mdOpts)
				})
			})
		}, 980, 720)

		for range 5 {
			tt.Frame()
		}

		step := 0
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			list.ScrollTo(targets[step%len(targets)], ui.Start)
			tt.Frame()
			step++
		}
	}

	b.Run("Default", func(b *testing.B) { run(b, 0) })
	b.Run("Retain96", func(b *testing.B) { run(b, 96) })
}

// BenchmarkListHoverScroll compares steady scrolling with a stationary
// pointer hovering over rows that check row.Hovered() during build versus
// paint-only hover inside Draw.
func BenchmarkListHoverScroll(b *testing.B) {
	const numRows = 200
	msgs := makeChatMessages(numRows)
	mdOpts := &markdown.Options{}
	hoverBg := ui.RGBA(255, 255, 255, 24)

	b.Run("BuildHovered", func(b *testing.B) {
		var list ui.ListState
		tt := ui.NewTester(func(c *ui.Context) {
			ui.List(c.Key("chat-hover-build"), &list, numRows).Grow(1).Padding(12).Rows(func(row ui.ListRow) {
				box := ui.Column(row.Context).Padding(8, 12)
				if row.Hovered() {
					box.Background(hoverBg)
				}
				box.Children(func() {
					markdown.View(row.Context, msgs[row.Index], mdOpts)
				})
			})
		}, 980, 720)

		for range 5 {
			tt.Frame()
		}
		tt.Move(490, 360)

		dir := float32(1)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			scrollBounce(tt, &list, numRows, 490, 360, 24, &dir)
		}
	})

	b.Run("PaintOnlyHovered", func(b *testing.B) {
		var list ui.ListState
		tt := ui.NewTester(func(c *ui.Context) {
			ui.List(c.Key("chat-hover-paint"), &list, numRows).Grow(1).Padding(12).Rows(func(row ui.ListRow) {
				ui.Column(row.Context).Padding(8, 12).
					Draw(func(p *ui.Painter, r ui.Rect) {
						if row.Hovered() {
							p.Fill(r, hoverBg, 6)
						}
					}).
					Children(func() {
						markdown.View(row.Context, msgs[row.Index], mdOpts)
					})
			})
		}, 980, 720)

		for range 5 {
			tt.Frame()
		}
		tt.Move(490, 360)

		dir := float32(1)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			scrollBounce(tt, &list, numRows, 490, 360, 24, &dir)
		}
	})
}

// BenchmarkContainsScrolledHitTest measures containsScrolled / scroll hit-test
// cost across ~1000 hit-test nodes inside a scrollable ui.List.
func BenchmarkContainsScrolledHitTest(b *testing.B) {
	const (
		numRows     = 100
		chipsPerRow = 50
	)
	var list ui.ListState

	// 20+ visible rows * 50 clickable chips/row >= 1000 hit-test nodes in rt.hits.
	// Pointer sits in the list's outer padding (4, 4) so hoverScrolled scans
	// all inner hit-test nodes via containsScrolled(..., true).
	tt := ui.NewTester(func(c *ui.Context) {
		ui.List(c.Key("hit-list"), &list, numRows).Grow(1).Padding(16).Rows(func(row ui.ListRow) {
			ui.Row(row.Context).Height(32).Gap(2).Children(func() {
				for j := range chipsPerRow {
					ui.Box(row.Context).Width(16).Height(24).OnClick(func() {
						_ = j
					})
				}
			})
		})
	}, 980, 720)

	for range 5 {
		tt.Frame()
	}
	tt.Move(4, 4)

	dir := float32(1)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		scrollBounce(tt, &list, numRows, 4, 4, 24, &dir)
	}
}

// BenchmarkContainsScrolledHitTestUIOnly measures rt.hoverScrolled() directly
// across ~1000 hit-test nodes in a scrollable ui.List without software rasterizer.
func BenchmarkContainsScrolledHitTestUIOnly(b *testing.B) {
	const (
		numRows     = 100
		chipsPerRow = 50
	)
	var list ui.ListState

	tt := ui.NewTester(func(c *ui.Context) {
		ui.List(c.Key("hit-list-uionly"), &list, numRows).Grow(1).Padding(16).Rows(func(row ui.ListRow) {
			ui.Row(row.Context).Height(32).Gap(2).Children(func() {
				for j := range chipsPerRow {
					ui.Box(row.Context).Width(16).Height(24).OnClick(func() {
						_ = j
					})
				}
			})
		})
	}, 980, 720)
	tt.SetNoPresent()

	for range 5 {
		tt.Frame()
	}
	tt.Move(4, 4)
	tt.ScrollStateDelta(&list, 1)

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.HoverScrolledOnly()
	}
}

// BenchmarkListScrollUIOnly measures pure UI + scene generation cost (without
// headless CPU software rasterizer, equivalent to D3D11/Metal GPU path).
func BenchmarkListScrollUIOnly(b *testing.B) {
	const numRows = 200
	msgs := makeChatMessages(numRows)
	mdOpts := &markdown.Options{}

	b.Run("FullBuild", func(b *testing.B) {
		var list ui.ListState
		tt := ui.NewTester(func(c *ui.Context) {
			ui.List(c.Key("ui-full"), &list, numRows).Grow(1).Padding(12).Rows(func(row ui.ListRow) {
				ui.Column(row.Context).Padding(8, 12).Children(func() {
					markdown.View(row.Context, msgs[row.Index], mdOpts)
				})
			})
		}, 980, 720)
		tt.SetNoPresent()
		for range 5 {
			tt.Frame()
		}
		dir := float32(1)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			scrollBounce(tt, &list, numRows, 490, 360, 24, &dir)
		}
	})

	b.Run("ScrollFastPath", func(b *testing.B) {
		var list ui.ListState
		tt := ui.NewTester(func(c *ui.Context) {
			ui.List(c.Key("ui-fast"), &list, numRows).Grow(1).Padding(12).Rows(func(row ui.ListRow) {
				ui.Column(row.Context).Padding(8, 12).Children(func() {
					markdown.View(row.Context, msgs[row.Index], mdOpts)
				})
			})
		}, 980, 720)
		tt.SetNoPresent()
		for range 5 {
			tt.Frame()
		}
		tt.Move(490, 360)
		dir := float32(1)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			first, last := list.PeekVisible()
			if dir > 0 && last >= numRows-1 {
				dir = -1
			} else if dir < 0 && first == 0 {
				dir = 1
			}
			tt.HostScroll(490, 360, 0, dir*24)
		}
	})

	b.Run("ScrollFastPathCachedRows", func(b *testing.B) {
		list := ui.ListState{Retain: 96}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.List(c.Key("ui-cached-rows"), &list, numRows).Grow(1).Padding(12).Rows(func(row ui.ListRow) {
				ui.Column(row.Context).Padding(8, 12).CacheVersion(uint64(row.Index + 1)).Children(func() {
					markdown.View(row.Context, msgs[row.Index], mdOpts)
				})
			})
		}, 980, 720)
		tt.SetNoPresent()
		for range 5 {
			tt.Frame()
		}
		tt.Move(490, 360)
		dir := float32(1)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			first, last := list.PeekVisible()
			if dir > 0 && last >= numRows-1 {
				dir = -1
			} else if dir < 0 && first == 0 {
				dir = 1
			}
			tt.HostScroll(490, 360, 0, dir*24)
		}
	})

	b.Run("ScrubRetain96", func(b *testing.B) {
		list := ui.ListState{Retain: 96}
		targets := []int{20, 60, 40, 80}
		tt := ui.NewTester(func(c *ui.Context) {
			ui.List(c.Key("ui-scrub96"), &list, numRows).Grow(1).Padding(12).Rows(func(row ui.ListRow) {
				ui.Column(row.Context).Padding(8, 12).CacheVersion(uint64(row.Index + 1)).Children(func() {
					markdown.View(row.Context, msgs[row.Index], mdOpts)
				})
			})
		}, 980, 720)
		tt.SetNoPresent()
		for range 5 {
			tt.Frame()
		}
		step := 0
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			list.ScrollTo(targets[step%len(targets)], ui.Start)
			tt.Frame()
			step++
		}
	})
}
