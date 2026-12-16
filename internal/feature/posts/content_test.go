package posts

import (
	"strings"
	"testing"

	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

func TestContentMarkdown(t *testing.T) {
	s := &Service{md: markdown.New("/media/")}
	code := "x = 1\n```\nnested fence\n```\n\tindented"
	c := ChunkContent{ID: "c1", Blocks: []Block{
		{Type: "text", MD: "The fix is **two lines**:"},
		{Type: "code", Lang: "python", Text: code},
		{Type: "quote", Text: "<script>alert(1)</script> *not bold*\nline two", Source: "[Me](javascript:alert(1))"},
		{Type: "picture", ImageID: "IMG1", Alt: "a ](x) photo"},
		{Type: "formula", Tex: `\frac{a}{b}`},
		{Type: "diagram", Text: "flowchart LR\n  A[<script>] --> B"},
	}}
	md := toMarkdown(c, func(id string) string { return "/media/u/" + id + ".png" })
	h, err := s.md.Render(md)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script", `href="javascript`, "<em>not bold"} {
		if strings.Contains(h, bad) {
			t.Errorf("rendered %q:\n%s", bad, h)
		}
	}
	for _, want := range []string{"<strong>two lines</strong>", `data-lang="python"`, `class="source"`, `src="/media/u/IMG1.png"`, `alt="a ](x) photo"`, `\frac{a}{b}`, `data-lang="mermaid"`} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q in:\n%s", want, h)
		}
	}

	// Converting the generated Markdown back keeps every attachment, code exactly as typed.
	back := FromMarkdown(md, "c1")
	if len(back.Blocks) != 6 || back.Blocks[0].MD != c.Blocks[0].MD {
		t.Fatalf("round trip: %+v", back)
	}
	if got := back.Blocks[1]; got.Text != code || got.Lang != "python" {
		t.Errorf("code: %q %q", got.Lang, got.Text)
	}
	if got := back.Blocks[2]; !strings.Contains(got.Text, "line two") || got.Source != "[Me](javascript:alert(1))" {
		t.Errorf("quote: %+v", got)
	}
	if got := back.Blocks[3]; got.ImageID != "IMG1" {
		t.Errorf("picture: %+v", got)
	}
	if got := back.Blocks[4]; got.Tex != `\frac{a}{b}` {
		t.Errorf("formula: %+v", got)
	}
	if got := back.Blocks[5]; got.Type != "diagram" || got.Text != c.Blocks[5].Text {
		t.Errorf("diagram: %+v", got)
	}

	// Marks and link addresses are free; line breaks too.
	if n := s.Length(NewChunk("", "**ab** [cd](https://example.com/long)\n- e", []Block{{Type: "picture", Alt: "free"}, {Type: "quote", Text: "fg", Source: "h"}})); n != 9 {
		t.Errorf("length %d, want 9", n)
	}
	// An inline formula counts its TeX, as the editor does.
	if n := s.Length(NewChunk("", "If $x<1$ ok", nil)); n != 9 {
		t.Errorf("formula length %d, want 9", n)
	}
}

func TestFromOldMarkdown(t *testing.T) {
	// Written as Markdown before the editor: every piece stays where it was written.
	old := "Intro with `code` and a list:\n\n- one\n- two\n\n```go\nfunc main() {}\n```\n\nText after the code.\n\n![diagram](/media/u/01ABC.jpg)\n\nLast words."
	c := FromMarkdown(old, "c1")
	var got []string
	for _, b := range c.Blocks {
		got = append(got, b.Type+":"+b.MD+b.Text+b.ImageID)
	}
	want := []string{"text:Intro with `code` and a list:\n\n- one\n- two", "code:func main() {}", "text:Text after the code.", "picture:01ABC", "text:Last words."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("blocks:\n%q\nwant\n%q", got, want)
	}
	if md := toMarkdown(c, func(id string) string { return "/media/u/" + id + ".jpg" }); md != old {
		t.Errorf("back to Markdown:\n%s", md)
	}
}
