// Package markdown turns a chunk's source into sanitized HTML. It never sees HTTP or templates.
package markdown

import (
	"bytes"
	"html"
	"regexp"
	"strings"

	mathjax "github.com/litao91/goldmark-mathjax"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	highlighting "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
)

type Renderer struct {
	md     goldmark.Markdown
	policy *bluemonday.Policy
}

// New returns a renderer. Images are only kept when their src starts with imagePrefix (our storage).
func New(imagePrefix string) *Renderer {
	md := goldmark.New(
		goldmark.WithExtensions(
			extension.GFM,
			mathjax.MathJax,
			highlighting.NewHighlighting(
				highlighting.WithFormatOptions(chromahtml.WithClasses(true)),
				highlighting.WithWrapperRenderer(codeWrapper),
			),
		),
		goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(quoteSource{}, 100))),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(mathRenderer{}, 500))),
	)
	return &Renderer{md: md, policy: policy(imagePrefix)}
}

// Render converts Markdown to safe HTML.
func (r *Renderer) Render(src string) (string, error) {
	var buf bytes.Buffer
	if err := r.md.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return r.policy.Sanitize(buf.String()), nil
}

// codeWrapper puts fenced code in <div class="code" data-lang="…"> so CSS can show the language
// and app.js can add a copy button. Code chroma can't highlight (no or unknown language) comes
// as bare lines, so the wrapper adds the <pre><code> chroma would have written.
func codeWrapper(w util.BufWriter, ctx highlighting.CodeBlockContext, entering bool) {
	if !entering {
		if !ctx.Highlighted() {
			w.WriteString("</code></pre>")
		}
		w.WriteString("</div>")
		return
	}
	lang, _ := ctx.Language()
	w.WriteString(`<div class="code" data-lang="`)
	w.Write(util.EscapeHTML(lang))
	w.WriteString(`">`)
	if !ctx.Highlighted() {
		w.WriteString(`<pre tabindex="0" class="chroma"><code>`)
	}
}

// mathRenderer replaces goldmark-mathjax's renderers (lower priority wins), which write TeX raw, so "a<b" read as a tag and vanished.
type mathRenderer struct{}

func (mathRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(mathjax.KindInlineMath, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			var tex []byte
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				tex = append(tex, c.(*ast.Text).Segment.Value(src)...)
			}
			w.WriteString(`<span class="math inline">\(`)
			w.Write(util.EscapeHTML(bytes.TrimSpace(bytes.ReplaceAll(tex, []byte("\n"), []byte(" ")))))
			w.WriteString(`\)</span>`)
		}
		return ast.WalkSkipChildren, nil
	})
	reg.Register(mathjax.KindMathBlock, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			w.WriteString(`<p><span class="math display">\[`)
			for i := 0; i < n.Lines().Len(); i++ {
				line := n.Lines().At(i)
				w.Write(util.EscapeHTML(line.Value(src)))
			}
			w.WriteString("\\]</span></p>\n")
		}
		return ast.WalkSkipChildren, nil
	})
}

// quoteSource marks a quote's last paragraph as its source when it starts with an em dash ("— Author").
type quoteSource struct{}

func (quoteSource) Transform(doc *ast.Document, reader text.Reader, pc parser.Context) {
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if q, ok := n.(*ast.Blockquote); ok && entering && q.ChildCount() > 1 {
			if p, ok := q.LastChild().(*ast.Paragraph); ok {
				if line := strings.TrimSpace(string(p.Text(reader.Source()))); strings.HasPrefix(line, "—") {
					p.SetAttributeString("class", []byte("source"))
				}
			}
		}
		return ast.WalkContinue, nil
	})
}

// linkPolicy is an empty policy with the link rules every renderer shares; callers add their elements.
func linkPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.RequireParseableURLs(true)
	p.AllowURLSchemes("http", "https") // links are http or https only (no mailto); relative /media/ images stay allowed
	p.AllowRelativeURLs(true)          // our images are served at /media/ on the same host
	p.RequireNoFollowOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.AllowAttrs("href").OnElements("a")
	return p
}

// policy allows only what the renderer produces; built from scratch so nothing else slips in.
func policy(imagePrefix string) *bluemonday.Policy {
	p := linkPolicy()
	p.AllowElements("p", "br", "strong", "em", "del", "code", "pre", "blockquote", "ul", "ol", "li", "hr",
		"h1", "h2", "h3", "h4", "h5", "h6", "table", "thead", "tbody", "tr", "th", "td", "span", "div")
	p.AllowAttrs("class").Matching(bluemonday.SpaceSeparatedTokens).OnElements("span", "pre", "code", "p", "div")
	p.AllowAttrs("data-lang").Matching(bluemonday.SpaceSeparatedTokens).OnElements("div")
	p.AllowAttrs("tabindex").Matching(bluemonday.Integer).OnElements("pre")
	p.AllowAttrs("start").Matching(bluemonday.Integer).OnElements("ol")
	p.AllowAttrs("align").Matching(regexp.MustCompile(`\A(left|right|center)\z`)).OnElements("th", "td")
	p.AllowAttrs("src").Matching(prefixRegexp(imagePrefix)).OnElements("img")
	p.AllowAttrs("alt").OnElements("img")
	return p
}

func prefixRegexp(prefix string) *regexp.Regexp {
	if prefix == "" {
		return regexp.MustCompile(`\A\z.`) // matches nothing
	}
	return regexp.MustCompile(`\A` + regexp.QuoteMeta(prefix))
}

var strict = bluemonday.StrictPolicy()

// Plain is rendered HTML as text, whitespace kept.
func Plain(htmlSrc string) string {
	return strings.TrimSpace(html.UnescapeString(strict.Sanitize(htmlSrc)))
}

// Excerpt is rendered HTML as plain text, cut to at most n runes with an ellipsis.
func Excerpt(htmlSrc string, n int) string {
	s := strings.Join(strings.Fields(html.UnescapeString(strict.Sanitize(htmlSrc))), " ")
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}
