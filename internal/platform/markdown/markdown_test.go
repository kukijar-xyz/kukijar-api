package markdown

import (
	"strings"
	"testing"
)

const storage = "/media/"

func render(t *testing.T, src string) string {
	t.Helper()
	out, err := New(storage).Render(src)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRendersFields(t *testing.T) {
	cases := map[string][]string{
		"**bold** and `find()`":                {"<strong>bold</strong>", "<code>find()</code>"},
		"```go\nfunc main() {}\n```":           {`<div class="code" data-lang="go">`, `class="chroma"`},
		"```\nvllm serve x\n```":               {`<div class="code"><pre tabindex="0" class="chroma"><code>vllm serve x`, "</code></pre></div>"},
		"```nosuchlang\na < b\n```":            {`<pre tabindex="0" class="chroma"><code>a &lt; b`, "</code></pre></div>"},
		"Area is $\\pi r^2$ here":              {`class="math inline"`, `\pi r^2`},
		"$$\n\\int_0^1 x_i dx\n$$":             {`class="math display"`, `x_i`},
		"If $0<x<1$ then":                      {`<span class="math inline">\(0&lt;x&lt;1\)</span> then`},
		"$$\na<b\n$$":                          {`<span class="math display">\[a&lt;b`},
		"> Kadı sicilleri\n>\n> — Bursa, 1650": {"<blockquote>", `<p class="source">— Bursa, 1650</p>`},
		"[repo](https://github.com/a/b)":       {`href="https://github.com/a/b"`, `rel="nofollow noopener"`, `target="_blank"`},
		"- one\n- two":                         {"<ul>", "<li>one</li>"},
		"![ok](" + storage + "a.png)":          {`<img src="` + storage + `a.png"`},
	}
	for src, wants := range cases {
		out := render(t, src)
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("%q\n got: %s\nwant: %s", src, out, w)
			}
		}
	}
}

func TestSanitizesXSS(t *testing.T) {
	bad := []string{
		"<script>alert(1)</script>",
		`<img src=x onerror=alert(1)>`,
		"[click](javascript:alert(1))",
		`<a href="https://x" onclick="alert(1)">x</a>`,
		"<iframe src=https://evil></iframe>",
		`<div style="background:url(javascript:alert(1))">x</div>`,
		"```\n</div><script>alert(1)</script>\n```",
		"```\"><script>alert(1)</script>\nx\n```",
		"![track](https://evil.com/pixel.png)",
		"![track](//evil.com/pixel.png)",
		`<svg onload=alert(1)>`,
	}
	for _, src := range bad {
		out := render(t, src)
		for _, frag := range []string{"<script", "onerror", "onclick", "onload", "javascript:", "<iframe", "style=", "evil.com"} {
			if strings.Contains(strings.ToLower(out), frag) {
				t.Errorf("%q leaked %q: %s", src, frag, out)
			}
		}
	}
}

func TestExcerpt(t *testing.T) {
	if got := Excerpt("<p>KV cache &amp; <code>paged</code>\n attention</p>", 100); got != "KV cache & paged attention" {
		t.Errorf("got %q", got)
	}
	if got := Excerpt("<p>abcdefghij</p>", 5); got != "abcd…" {
		t.Errorf("got %q", got)
	}
}

func TestStep(t *testing.T) {
	r := NewStep()
	cases := map[string]struct{ want, not []string }{
		"**b** _i_ [x](https://a.com)":    {want: []string{"<strong>b</strong>", "<em>i</em>", `href="https://a.com"`, `rel="nofollow noopener"`}},
		"## Week 1":                       {want: []string{"<p><strong>Week 1</strong></p>"}, not: []string{"<h2"}},
		"![x](/media/a.png) after":        {want: []string{"after"}, not: []string{"<img"}},
		"```\ncode\n```":                  {want: []string{"code"}, not: []string{"<pre", "<code"}},
		"> quoted":                        {want: []string{"<p>quoted</p>"}, not: []string{"<blockquote"}},
		"| a | b |\n|---|---|\n| 1 | 2 |": {not: []string{"<table", "<td"}},
		"[x](javascript:alert(1))":        {not: []string{"javascript"}},
		"<script>alert(1)</script>":       {not: []string{"<script", "alert"}},
		`<img src=x onerror="alert(1)">`:  {not: []string{"onerror", "<img"}},
		"- a\n  - b\n    - c\n      - d":  {want: []string{"<li>b</li>\n<li>c</li>\n<li>d</li>"}},
	}
	for src, c := range cases {
		out, err := r.Render(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%q\n got: %s\nwant: %s", src, out, w)
			}
		}
		for _, n := range c.not {
			if strings.Contains(out, n) {
				t.Errorf("%q\n got: %s\nmust not have: %s", src, out, n)
			}
		}
		if strings.Count(out, "<ul>") > 2 {
			t.Errorf("%q: more than one sub-level: %s", src, out)
		}
	}
	if n := VisibleLen("Read [the paper](https://example.com/very/long/link) **now**"); n != len("Read the paper now") {
		t.Errorf("VisibleLen = %d", n)
	}
}
