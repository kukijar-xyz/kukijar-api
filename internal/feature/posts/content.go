package posts

import (
	"encoding/json"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	mathjax "github.com/litao91/goldmark-mathjax"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"

	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

// Content is a kuki as the editor writes it: what drafts store and what each chunk keeps in chunks.content.
type Content struct {
	V      int            `json:"v"`
	Title  string         `json:"title,omitempty"`   // optional, one line, up to MaxTitle characters
	StepID string         `json:"step_id,omitempty"` // a roadmap step on the kuki's track, or "" for none
	Chunks []ChunkContent `json:"chunks"`
}

// ChunkContent is a chunk top to bottom: text, code, quotes, pictures, formulas and diagrams in the order they're written.
type ChunkContent struct {
	ID     string  `json:"id"`
	Blocks []Block `json:"blocks"`
}

// Block is one piece of a chunk.
type Block struct {
	ID   string `json:"id,omitempty"`
	Type string `json:"type"`         // text, code, quote, picture, formula or diagram
	MD   string `json:"md,omitempty"` // text: bold, italic, links, bulleted lists, inline code and $inline formulas$ only
	Lang string `json:"lang,omitempty"`
	// LangAuto: the editor detected Lang; the writer didn't pick it, so detection may still change it.
	LangAuto bool   `json:"lang_auto,omitempty"`
	Text     string `json:"text,omitempty"`   // code, quote or diagram (Mermaid source)
	Source   string `json:"source,omitempty"` // quote
	ImageID  string `json:"image_id,omitempty"`
	Alt      string `json:"alt,omitempty"` // picture, up to 300 characters
	Tex      string `json:"tex,omitempty"` // formula
}

const MaxAlt = 300

// MarshalJSON writes no blocks as [] so readers never see null.
func (c ChunkContent) MarshalJSON() ([]byte, error) {
	type plain ChunkContent
	if c.Blocks == nil {
		c.Blocks = []Block{}
	}
	return json.Marshal(plain(c))
}

// NewChunk is text followed by other blocks, the only order the no-JavaScript editor can show.
func NewChunk(id, text string, items []Block) ChunkContent {
	c := ChunkContent{ID: id, Blocks: []Block{}}
	if strings.TrimSpace(text) != "" {
		c.Blocks = append(c.Blocks, Block{Type: "text", MD: text})
	}
	c.Blocks = append(c.Blocks, items...)
	return c
}

// Text is the chunk's text blocks as one Markdown text.
func (c ChunkContent) Text() string {
	var t []string
	for _, b := range c.Blocks {
		if b.Type == "text" && strings.TrimSpace(b.MD) != "" {
			t = append(t, strings.TrimSpace(b.MD))
		}
	}
	return strings.Join(t, "\n\n")
}

// Items is every block but text, in order.
func (c ChunkContent) Items() []Block {
	var out []Block
	for _, b := range c.Blocks {
		if b.Type != "text" {
			out = append(out, b)
		}
	}
	return out
}

// Empty is true when the chunk has nothing a reader would see.
func (c ChunkContent) Empty() bool {
	for _, b := range c.Blocks {
		if strings.TrimSpace(b.MD+b.Text+b.Source+b.Tex) != "" || b.ImageID != "" {
			return false
		}
	}
	return true
}

// Length is what the 1,000-character limit counts: visible text, code, quote, source and formula.
// Formatting marks, link addresses, line breaks and picture descriptions are free; editor.js counts the same way.
func (s *Service) Length(c ChunkContent) int {
	n := 0
	if t := c.Text(); t != "" {
		if h, err := s.md.Render(t); err == nil {
			n += visible(markdown.Plain(h)) - 4*strings.Count(h, `class="math inline"`) // formulas count their TeX, not \( \)
		}
	}
	for _, a := range c.Blocks {
		n += visible(a.Text) + visible(a.Source) + visible(a.Tex)
	}
	return n
}

func visible(s string) int {
	return utf8.RuneCountInString(s) - strings.Count(s, "\n") - strings.Count(s, "\r")
}

var blockTypes = map[string]bool{"text": true, "code": true, "quote": true, "picture": true, "formula": true, "diagram": true}

// Check is the shape every saved content must have; posting asks for more (see prepare).
func (c *Content) Check() error {
	c.Title = strings.Join(strings.Fields(c.Title), " ") // one line, as the editor keeps it
	if utf8.RuneCountInString(c.Title) > MaxTitle {
		return apperr.Invalid("title", "A title can be up to 100 characters")
	}
	if len(c.Chunks) > MaxChunks {
		return apperr.Invalid("chunks", "A kuki can have up to 10 chunks")
	}
	for _, ch := range c.Chunks {
		for _, a := range ch.Blocks {
			if !blockTypes[a.Type] {
				return apperr.Invalid("chunks", "Unknown attachment")
			}
		}
	}
	return nil
}

// toMarkdown is one chunk as stored in chunks.body_md, blocks in order. User text in code, quotes, pictures
// and formulas is escaped so it can't turn into formatting; code is fenced with more backticks than it contains.
func toMarkdown(c ChunkContent, imageURL func(id string) string) string {
	var parts []string
	for _, a := range c.Blocks {
		switch a.Type {
		case "text":
			if t := strings.TrimSpace(a.MD); t != "" {
				parts = append(parts, t)
			}
		case "code", "diagram":
			if strings.TrimSpace(a.Text) == "" {
				continue
			}
			fence := "```"
			for strings.Contains(a.Text, fence) {
				fence += "`"
			}
			lang := langWord(a.Lang)
			if a.Type == "diagram" {
				lang = "mermaid" // app.js draws these; without JavaScript they read as code
			}
			parts = append(parts, fence+lang+"\n"+strings.TrimRight(a.Text, "\n")+"\n"+fence)
		case "quote":
			if strings.TrimSpace(a.Text) == "" {
				continue
			}
			var b strings.Builder
			for _, line := range strings.Split(strings.TrimSpace(a.Text), "\n") {
				b.WriteString("> " + escapeMD(line) + "\n")
			}
			if src := strings.TrimSpace(a.Source); src != "" {
				b.WriteString(">\n> — " + escapeMD(src) + "\n")
			}
			parts = append(parts, strings.TrimRight(b.String(), "\n"))
		case "picture":
			if a.ImageID == "" {
				continue
			}
			if u := imageURL(a.ImageID); u != "" {
				parts = append(parts, "!["+escapeMD(oneLine(a.Alt))+"]("+u+")")
			}
		case "formula":
			if tex := strings.TrimSpace(strings.ReplaceAll(a.Tex, "$$", "")); tex != "" {
				parts = append(parts, "$$\n"+tex+"\n$$")
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// langWord keeps a code language to one safe word for the fence's info string.
func langWord(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '+' || r == '#' || r == '-') {
			return ""
		}
	}
	if s == "code" {
		return ""
	}
	return s
}

// escapeMD backslash-escapes ASCII punctuation, which CommonMark always reads as the literal character.
func escapeMD(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 && strings.ContainsRune("\\`*_{}[]()<>#+-.!|~$&=\"':;,?/@%^", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

var oldParser = goldmark.New(goldmark.WithExtensions(extension.GFM, mathjax.MathJax)).Parser()

// FromMarkdown converts a chunk written as Markdown: code blocks, Mermaid diagrams, quotes, lone pictures and display formulas
// become their own blocks; the rest is text. Everything stays in the order it was written.
func FromMarkdown(md, id string) ChunkContent {
	src := []byte(md)
	doc := oldParser.Parse(text.NewReader(src))
	c := ChunkContent{ID: id, Blocks: []Block{}}
	var texts []string
	n := 0
	flush := func() {
		if len(texts) > 0 {
			c.Blocks = append(c.Blocks, Block{Type: "text", MD: strings.Join(texts, "\n\n")})
			texts = nil
		}
	}
	att := func(a Block) {
		flush()
		n++
		a.ID = id + "a" + strconv.Itoa(n)
		c.Blocks = append(c.Blocks, a)
	}
	for b := doc.FirstChild(); b != nil; b = b.NextSibling() {
		switch v := b.(type) {
		case *ast.FencedCodeBlock:
			if lang := string(v.Language(src)); lang == "mermaid" {
				att(Block{Type: "diagram", Text: strings.TrimRight(lines(v, src), "\n")})
			} else {
				att(Block{Type: "code", Lang: lang, Text: strings.TrimRight(lines(v, src), "\n")})
			}
			continue
		case *ast.CodeBlock:
			att(Block{Type: "code", Text: strings.TrimRight(lines(v, src), "\n")})
			continue
		case *mathjax.MathBlock:
			att(Block{Type: "formula", Tex: strings.TrimSpace(lines(v, src))})
			continue
		case *ast.Blockquote:
			var paras []string
			for p := v.FirstChild(); p != nil; p = p.NextSibling() {
				paras = append(paras, unescape(strings.TrimSpace(string(p.Text(src))))) //nolint:staticcheck // plain text is what we want
			}
			q := Block{Type: "quote"}
			if k := len(paras); k > 1 && strings.HasPrefix(paras[k-1], "—") {
				q.Source = strings.TrimSpace(strings.TrimPrefix(paras[k-1], "—"))
				paras = paras[:k-1]
			}
			q.Text = strings.Join(paras, "\n")
			att(q)
			continue
		case *ast.Paragraph:
			if img, ok := v.FirstChild().(*ast.Image); ok && v.ChildCount() == 1 {
				file := path.Base(string(img.Destination))
				att(Block{Type: "picture", ImageID: strings.TrimSuffix(file, path.Ext(file)), Alt: unescape(string(img.Text(src)))}) //nolint:staticcheck
				continue
			}
		}
		if t := strings.TrimSpace(blockSource(b, src)); t != "" {
			texts = append(texts, t)
		}
	}
	flush()
	return c
}

var mdEscape = regexp.MustCompile("\\\\([!-/:-@\\[-`{-~])")

// unescape undoes escapeMD for text that goes back into a plain field.
func unescape(s string) string { return mdEscape.ReplaceAllString(s, "$1") }

func lines(n ast.Node, src []byte) string {
	var b strings.Builder
	for i := 0; i < n.Lines().Len(); i++ {
		seg := n.Lines().At(i)
		b.Write(seg.Value(src))
	}
	return b.String()
}

// blockSource is a top-level block's own source, widened to whole lines so list markers come along.
func blockSource(n ast.Node, src []byte) string {
	start, stop := len(src), 0
	ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && c.Type() == ast.TypeBlock {
			if l := c.Lines(); l.Len() > 0 {
				start = min(start, l.At(0).Start)
				stop = max(stop, l.At(l.Len()-1).Stop)
			}
		}
		return ast.WalkContinue, nil
	})
	if start >= stop {
		return ""
	}
	for start > 0 && src[start-1] != '\n' {
		start--
	}
	for stop < len(src) && src[stop] != '\n' {
		stop++
	}
	return string(src[start:stop])
}

// ParseContent reads stored JSON; nil or broken input gives one empty chunk.
func ParseContent(b []byte) Content {
	var c Content
	if json.Unmarshal(b, &c) != nil || len(c.Chunks) == 0 {
		c = Content{V: 1, Chunks: []ChunkContent{{ID: "c1", Blocks: []Block{}}}}
	}
	c.V = 1
	return c
}
