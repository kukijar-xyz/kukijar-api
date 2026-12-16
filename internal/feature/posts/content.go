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
