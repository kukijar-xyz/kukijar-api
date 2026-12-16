package sharecard

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Inter, from the official release (OFL, see fonts/OFL.txt). Go can't read the site's woff2.
var (
	//go:embed fonts/Inter-Regular.ttf
	interRegular []byte
	//go:embed fonts/Inter-SemiBold.ttf
	interSemiBold []byte
	//go:embed fonts/Inter-ExtraBold.ttf
	interExtraBold []byte
)

const (
	width, height = 1200, 630
	pad           = 72
)

// Author colors by the names stored on users.
var colors = map[string]color.RGBA{
	"violet": rgb(0x6d5bd0),
	"teal":   rgb(0x0e8a7e),
	"orange": rgb(0xe0662d),
	"blue":   rgb(0x3b6fd4),
	"pink":   rgb(0xc2417a),
	"green":  rgb(0x3f7d20),
}

func rgb(v uint32) color.RGBA { return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }

var (
	white = image.NewUniform(color.White)
	soft  = image.NewUniform(color.NRGBA{255, 255, 255, 220}) // labels: a little quieter than the text
	dim   = image.NewUniform(color.NRGBA{255, 255, 255, 224}) // the excerpt under a title
	reg   = mustFont(interRegular)
	semi  = mustFont(interSemiBold)
	extra = mustFont(interExtraBold)
)

func mustFont(b []byte) *opentype.Font {
	f, err := opentype.Parse(b)
	if err != nil {
		panic(err)
	}
	return f
}

func face(f *opentype.Font, size float64) font.Face {
	ff, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	return ff
}

// card is what the image shows.
type card struct {
	Track  string
	Number int
	Title  string // "" when the post has none
	Text   string // the first chunk as plain text
	Handle string
	Color  string
}

// block is a run of wrapped lines in one face.
type block struct {
	face  font.Face
	src   image.Image
	lines []string
	lh    int // line height
}

// blocks picks the middle of the card, as on the design canvas: title and two lines of excerpt,
// a bigger title alone, or without a title the excerpt big as before.
func blocks(c card) []block {
	mk := func(f font.Face, src image.Image, s string, n, lh int) block {
		return block{f, src, wrap(f, s, width-2*pad, n), lh}
	}
	switch {
	case c.Title != "" && c.Text != "":
		return []block{mk(face(semi, 64), white, c.Title, 2, 78), mk(face(reg, 44), dim, c.Text, 2, 60)}
	case c.Title != "":
		return []block{mk(face(semi, 84), white, c.Title, 3, 100)}
	default:
		return []block{mk(face(semi, 60), white, c.Text, 4, 76)}
	}
}

// render draws the 1200×630 share card from the design canvas: the author's color, the track and
// post number at the top, the title and opening words in white, @handle bottom left, the logo bottom right.
func render(c card) ([]byte, error) {
	bg, ok := colors[c.Color]
	if !ok {
		bg = colors["violet"]
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)

	label := face(semi, 32)
	text(img, label, soft, pad, pad+32, fit(label, c.Track+" · #"+strconv.Itoa(c.Number), width-2*pad))

	// The middle, centered between the label and the bottom row (y 140–470).
	const gap = 20
	bs := blocks(c)
	h := gap * (len(bs) - 1)
	for _, b := range bs {
		h += len(b.lines) * b.lh
	}
	y := 140 + (330-h)/2
	for _, b := range bs {
		m := b.face.Metrics()
		base := (b.lh + m.Ascent.Ceil() - m.Descent.Ceil()) / 2
		for _, line := range b.lines {
			text(img, b.face, b.src, pad, y+base, line)
			y += b.lh
		}
		y += gap
	}

	// Bottom row, centered on y = 522.
	const cy = 522
	name := face(semi, 34)
	wm := face(extra, 44)
	wmWidth := tracked(wm, "kukijar", -0.045*44)
	logoX := width - pad - wmWidth - 12 - 46
	text(img, name, white, pad, cy+12, fit(name, "@"+c.Handle, logoX-pad-24))
	logo(img, logoX, cy-23, 46)
	drawTracked(img, wm, white, width-pad-wmWidth, cy+15, "kukijar", -0.045*44)

	var buf bytes.Buffer
	err := png.Encode(&buf, img)
	return buf.Bytes(), err
}

func text(dst draw.Image, f font.Face, src image.Image, x, y int, s string) {
	d := font.Drawer{Dst: dst, Src: src, Face: f, Dot: fixed.P(x, y)}
	d.DrawString(s)
}

// drawable keeps only characters the font has (emoji and rare scripts would draw as boxes).
func drawable(f font.Face, s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if _, ok := f.GlyphAdvance(r); !ok {
			return -1
		}
		return r
	}, s)
}

func measure(f font.Face, s string) int { return font.MeasureString(f, s).Ceil() }

// fit cuts s with an ellipsis so it is at most max pixels wide.
func fit(f font.Face, s string, max int) string {
	s = strings.Join(strings.Fields(drawable(f, s)), " ")
	if measure(f, s) <= max {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && measure(f, string(r)+"…") > max {
		r = r[:len(r)-1]
	}
	return strings.TrimSpace(string(r)) + "…"
}

// wrap breaks s into at most n lines of max pixels; the last line gets an ellipsis if text is left.
func wrap(f font.Face, s string, max, n int) []string {
	var lines []string
	line := ""
	words := strings.Fields(drawable(f, s))
	for i, w := range words {
		next := strings.TrimSpace(line + " " + w)
		if measure(f, next) <= max {
			line = next
			continue
		}
		if line != "" {
			lines = append(lines, line)
		}
		if len(lines) == n {
			lines[n-1] = fit(f, lines[n-1]+" "+strings.Join(words[i:], " "), max)
			return lines
		}
		line = fit(f, w, max) // a single word wider than the card
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) > n {
		lines[n-1] = fit(f, strings.Join(lines[n-1:], " "), max)
		lines = lines[:n]
	}
	return lines
}

// tracked is the width of s drawn with extra spacing between letters (negative tightens).
func tracked(f font.Face, s string, spacing float64) int {
	return measure(f, s) + int(math.Round(spacing*float64(len([]rune(s))-1)))
}

func drawTracked(dst draw.Image, f font.Face, src image.Image, x, y int, s string, spacing float64) {
	d := font.Drawer{Dst: dst, Src: src, Face: f, Dot: fixed.P(x, y)}
	for _, r := range s {
		d.DrawString(string(r))
		d.Dot.X += fixed.Int26_6(spacing * 64)
	}
}

// coverage antialiases a shape by sampling each pixel 4×4 times.
func coverage(size int, inside func(x, y float64) bool) *image.Alpha {
	m := image.NewAlpha(image.Rect(0, 0, size, size))
	for py := range size {
		for px := range size {
			n := 0
			for sy := range 4 {
				for sx := range 4 {
					if inside(float64(px)+(float64(sx)+0.5)/4, float64(py)+(float64(sy)+0.5)/4) {
						n++
					}
				}
			}
			m.SetAlpha(px, py, color.Alpha{uint8(n * 255 / 16)})
		}
	}
	return m
}

func circle(size int, r float64) *image.Alpha {
	c := float64(size) / 2
	return coverage(size, func(x, y float64) bool { return (x-c)*(x-c)+(y-c)*(y-c) <= r*r })
}

// logo draws the simplified white kukijar jar (lid, body, cookie cut out with one bite and one chip),
// as on the logo canvas at 64px.
func logo(dst *image.RGBA, x, y, size int) {
	s := float64(size) / 100
	in := func(px, py, cx, cy, r float64) bool { return (px-cx)*(px-cx)+(py-cy)*(py-cy) <= r*r }
	// rounded rectangle: inside the box, and inside the corner circle when in a corner
	rr := func(px, py, bx, by, w, h, r float64) bool {
		if px < bx || px > bx+w || py < by || py > by+h {
			return false
		}
		cx, cy := min(max(px, bx+r), bx+w-r), min(max(py, by+r), by+h-r)
		return in(px, py, cx, cy, r)
	}
	m := coverage(size, func(px, py float64) bool {
		px, py = px/s, py/s // into the 0–100 viewBox
		jar := rr(px, py, 24, 4, 52, 14, 4) || rr(px, py, 12, 22, 76, 74, 20)
		cookie := in(px, py, 50, 60, 25) && !in(px, py, 72, 40, 11) && !rr(px, py, 37, 52, 12, 12, 3)
		return jar && !cookie
	})
	draw.DrawMask(dst, image.Rect(x, y, x+size, y+size), white, image.Point{}, m, image.Point{}, draw.Over)
}
