package comments

import (
	"regexp"
	"strings"

	"github.com/orkhan-huseyn/kukijar/internal/feature/posts"
	"github.com/orkhan-huseyn/kukijar/internal/platform/apperr"
	"github.com/orkhan-huseyn/kukijar/internal/platform/markdown"
)

var blockTypes = map[string]bool{"text": true, "code": true, "picture": true, "formula": true}

var (
	onlyNames = regexp.MustCompile(`^(\s*@[A-Za-z0-9_]{3,20})+\s*$`)
	// A handle as users.CheckHandle allows it, not inside a word or an email address.
	mention = regexp.MustCompile(`(?:^|[^\w@.])@([A-Za-z0-9_]{3,20})\b`)
	// Code and formulas are never mentions.
	codeOrMath = regexp.MustCompile(`(?s)<code.*?</code>|<span class="math[^"]*">.*?</span>`)
)

// check is what a comment asks beyond a kuki chunk: fewer block types, 1 picture with a description,
// and more than a leading @name. posts.RenderChunk checks the rest.
func (s *Service) check(c posts.ChunkContent) error {
	pictures := 0
	for _, b := range c.Blocks {
		if !blockTypes[b.Type] {
			return apperr.Invalid("content", "Comments can have text, code, pictures and formulas")
		}
		if b.Type == "picture" {
			pictures++
			if strings.TrimSpace(b.Alt) == "" {
				return apperr.Invalid("content", "Describe the picture")
			}
		}
	}
	if pictures > 1 {
		return apperr.Invalid("content", "A comment can have 1 picture")
	}
	if c.Empty() {
		return apperr.Invalid("content", "Write something first")
	}
	if len(c.Items()) == 0 && onlyNames.MatchString(c.Text()) {
		return apperr.Invalid("content", "Write something after the name")
	}
	if s.posts.Length(c) > posts.MaxChunkRunes {
		return apperr.Invalid("content", "A comment can be up to 1,000 characters")
	}
	return nil
}

// mentions are the lower-cased handles named in a comment's sanitized HTML, each once.
func mentions(html string) []string {
	text := markdown.Plain(codeOrMath.ReplaceAllString(html, " "))
	var out []string
	seen := map[string]bool{}
	for _, m := range mention.FindAllStringSubmatch(text, -1) {
		h := strings.ToLower(m[1])
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}
