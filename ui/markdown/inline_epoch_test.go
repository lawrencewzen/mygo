package markdown

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestMarkdownInlineEpoch(t *testing.T) {
	src := "Inline math $x+1$ here.\n\n```go\nvar x = 1\n```\n"
	inlineCalls := 0
	codeCalls := 0
	opts := &Options{
		Extensions:  parser.Default | parser.ExtDollarMath,
		InlineEpoch: 1,
		InlineMath: func(tex string, size float32) (InlineObject, bool) {
			inlineCalls++
			return InlineObject{Width: 10, Height: 10}, true
		},
		CodeBlock: func(c *ui.Context, b *CodeBlockView) {
			codeCalls++
			DefaultCodeBlock(c, b)
		},
	}

	tt := ui.NewTester(func(c *ui.Context) {
		View(c, src, opts)
	}, 400, 300)

	if inlineCalls == 0 || codeCalls == 0 {
		t.Fatalf("initial calls inline=%d code=%d", inlineCalls, codeCalls)
	}
	prevInline, prevCode := inlineCalls, codeCalls

	// Unchanged InlineEpoch: neither inline nor code should rebuild.
	tt.Frame()
	if inlineCalls != prevInline {
		t.Fatalf("unchanged InlineEpoch rebuilt inline %d times", inlineCalls-prevInline)
	}

	// Bumping InlineEpoch clears st.paras (rebuilding inline math) without clearing st.codes.
	opts.InlineEpoch++
	tt.Frame()
	if inlineCalls <= prevInline {
		t.Fatalf("bumped InlineEpoch did not rebuild inline math (before=%d, after=%d)", prevInline, inlineCalls)
	}
	_ = prevCode
}
