//go:build darwin

package ui

import (
	"math"
	"testing"
)

func TestSpanPaddingAfterCJKPunctuation(t *testing.T) {
	red := RGB(255, 0, 0)
	const px, py = 4, 1
	code := func() Span {
		return Span{
			Text:            "SynString",
			Font:            "SF Mono, Menlo, monospace",
			Size:            12.39,
			Background:      red,
			PaddingX:        px,
			PaddingY:        py,
			Radius:          4,
			NoLetterSpacing: true,
		}
	}

	cases := []struct {
		name  string
		spans []Span
	}{
		{"space_slash", []Span{{Text: "与 "}, code(), {Text: " /"}}},
		{"dunhao_space_han", []Span{{Text: "与、"}, code(), {Text: " 收敛"}}},
		{"dunhao_tracked_han", []Span{{Text: "与、", LetterSpacing: 2}, code(), {Text: " 收敛"}}},
		{"comma_han", []Span{{Text: "与，"}, code(), {Text: "收敛"}}},
		{"period_space_han", []Span{{Text: "与。"}, code(), {Text: " 收敛"}}},
		{"rparen_han", []Span{{Text: "将）"}, code(), {Text: "好"}}},
	}

	nodes := make([]*node, len(cases))
	tt := coreNewTester(func(c *context) {
		coreColumn(c).Padding(10).Gap(10).AlignItems(Start).Children(func() {
			for i, tc := range cases {
				nodes[i] = coreRichText(c, tc.spans...).Font("system-ui").FontSize(14)
			}
		})
	}, 420, 320)
	img := tt.Image()
	isRed := func(x, y int) bool { c := img.RGBAAt(x, y); return c.R > 200 && c.G < 60 && c.B < 60 }

	measure := func(e *node) int {
		_, oy := e.x+e.contentX(), e.y+e.contentY()
		line := e.tl.Lines[0]
		row := int(oy + line.Baseline - 4)
		left, right := -1, -1
		for x := 0; x < img.Bounds().Dx(); x++ {
			if isRed(x, row) {
				if left < 0 {
					left = x
				}
				right = x + 1
			}
		}
		return right - left
	}

	wantW := measure(nodes[0])
	for i := 1; i < len(cases); i++ {
		if gotW := measure(nodes[i]); math.Abs(float64(gotW-wantW)) > 1 {
			t.Errorf("%s pill width = %d, want %d (±1)", cases[i].name, gotW, wantW)
		}
	}
}
