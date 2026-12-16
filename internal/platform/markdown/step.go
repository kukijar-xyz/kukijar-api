package markdown

import (
	"html"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// NewStep renders a roadmap step's text: bold, italic, links and lists with one sub-level.
// Headings become bold lines; code, tables and quotes lose their markup; images go.
func NewStep() *Renderer {
	md := goldmark.New(
		goldmark.WithExtensions(extension.Linkify), // no GFM tables: pipes stay plain text
		goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(stepShape{}, 100))),
	)
	p := linkPolicy()
	p.AllowElements("strong", "em", "ul", "ol", "li", "p", "br") // anything else keeps only its text
	return &Renderer{md: md, policy: p}
}

var stepRenderer = NewStep()

// VisibleLen counts the characters a reader sees in step text: link addresses and markup don't count,
// and runs of whitespace count as one.
func VisibleLen(md string) int {
	out, err := stepRenderer.Render(md)
	if err != nil {
		return utf8.RuneCountInString(md)
	}
	return utf8.RuneCountInString(strings.Join(strings.Fields(html.UnescapeString(strict.Sanitize(out))), " "))
}

// stepShape turns headings into bold paragraphs and flattens lists deeper than one sub-level.
type stepShape struct{}

func (stepShape) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	var heads []*ast.Heading
	var deep []ast.Node // lists inside a sub-level list, outermost first
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Heading:
			heads = append(heads, n)
		case *ast.List:
			if listDepth(n) >= 2 {
				deep = append(deep, n)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, h := range heads {
		p, b := ast.NewParagraph(), ast.NewEmphasis(2)
		for c := h.FirstChild(); c != nil; c = h.FirstChild() {
			b.AppendChild(b, c)
		}
		p.AppendChild(p, b)
		h.Parent().ReplaceChild(h.Parent(), h, p)
	}
	// Innermost first, so each list's items move up one level until they reach the sub-level.
	for i := len(deep) - 1; i >= 0; i-- {
		l := deep[i]
		item := l.Parent()
		up := item.Parent()
		item.RemoveChild(item, l)
		after := item
		for c := l.FirstChild(); c != nil; c = l.FirstChild() {
			up.InsertAfter(up, after, c)
			after = c
		}
	}
}

// listDepth is how many lists contain n: 0 for a top-level list, 1 for its sub-level.
func listDepth(n ast.Node) int {
	d := 0
	for p := n.Parent(); p != nil; p = p.Parent() {
		if _, ok := p.(*ast.List); ok {
			d++
		}
	}
	return d
}
