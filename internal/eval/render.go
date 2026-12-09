package eval

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"strings"
)

const (
	pageWidth  = 595
	pageHeight = 842
	pngScale   = 2
)

// RenderPDF draws the invoice text into a PDF. A form feed starts a new page.
// The PDF contains the invoice text only, never the answer key.
func RenderPDF(text string) []byte {
	pages := splitPages(text)
	if len(pages) == 0 {
		pages = []string{""}
	}
	var streams []string
	for _, page := range pages {
		streams = append(streams, pdfStream(page))
	}
	return assemblePDF(streams)
}

// RenderPNG draws one page of the invoice. page is 1-based.
// degrade adds a fixed noise pattern so a poor scan is not a clean render.
func RenderPNG(text string, page int, degrade bool) []byte {
	pages := splitPages(text)
	if page < 1 || page > len(pages) {
		page = 1
		if len(pages) == 0 {
			pages = []string{""}
		}
	}
	lines := strings.Split(strings.ReplaceAll(pages[page-1], "\r\n", "\n"), "\n")
	const charW = 6 * pngScale
	const charH = 10 * pngScale
	width := 64 + 92*charW
	height := 48 + len(lines)*charH + 24
	if height < 200 {
		height = 200
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	paper := color.RGBA{R: 250, G: 248, B: 242, A: 255}
	ink := color.RGBA{R: 25, G: 28, B: 32, A: 255}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, paper)
		}
	}
	for i, line := range lines {
		drawLine(img, 32, 32+i*charH, line, ink)
	}
	if degrade {
		degradeImage(img, text)
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// PageCount reports how many pages a form feed splits the text into.
func PageCount(text string) int {
	n := len(splitPages(text))
	if n == 0 {
		return 1
	}
	return n
}

func splitPages(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	parts := strings.Split(text, "\f")
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			continue
		}
		out = append(out, strings.Trim(p, "\n"))
	}
	return out
}

func drawLine(img *image.RGBA, x, y int, line string, ink color.RGBA) {
	cx := x
	for _, r := range line {
		g := lookupGlyph(r)
		for row := 0; row < 7; row++ {
			bits := g[row]
			for col := 0; col < 5; col++ {
				if bits&(1<<uint(4-col)) == 0 {
					continue
				}
				for dy := 0; dy < pngScale; dy++ {
					for dx := 0; dx < pngScale; dx++ {
						img.SetRGBA(cx+col*pngScale+dx, y+row*pngScale+dy, ink)
					}
				}
			}
		}
		cx += 6 * pngScale
	}
}

func degradeImage(img *image.RGBA, text string) {
	sum := sha256.Sum256([]byte(text))
	seed := int64(binary.BigEndian.Uint64(sum[:8]) & 0x7fffffffffffffff)
	rng := rand.New(rand.NewSource(seed))
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			// Pull the scan toward grey, then sprinkle fixed noise.
			c.R = uint8((int(c.R) + 90) / 2)
			c.G = uint8((int(c.G) + 90) / 2)
			c.B = uint8((int(c.B) + 90) / 2)
			if rng.Float64() < 0.06 {
				n := uint8(rng.Intn(180))
				c.R, c.G, c.B = n, n, n
			}
			img.SetRGBA(x, y, c)
		}
	}
}

func pdfStream(page string) string {
	var b strings.Builder
	b.WriteString("BT\n/F1 10 Tf\n48 800 Td\n14 TL\n")
	lines := strings.Split(strings.ReplaceAll(page, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if i > 0 {
			b.WriteString("T*\n")
		}
		fmt.Fprintf(&b, "(%s) Tj\n", pdfEscape(line))
	}
	b.WriteString("ET\n")
	return b.String()
}

func pdfEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\t':
			b.WriteByte(' ')
		default:
			if r >= 32 && r <= 126 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func assemblePDF(streams []string) []byte {
	var body bytes.Buffer
	write := func(s string) { body.WriteString(s) }
	offsets := []int{0}
	obj := func(n int, content string) {
		offsets = append(offsets, body.Len())
		fmt.Fprintf(&body, "%d 0 obj\n%s\nendobj\n", n, content)
	}
	write("%PDF-1.4\n")
	nPages := len(streams)
	// 1 catalog, 2 pages, 3 font, then page and content pairs.
	fontObj := 3
	var kids []string
	type pair struct{ page, content int }
	pairs := make([]pair, nPages)
	next := 4
	for i := range streams {
		pairs[i] = pair{page: next, content: next + 1}
		kids = append(kids, fmt.Sprintf("%d 0 R", next))
		next += 2
	}
	obj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	obj(2, fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", nPages, strings.Join(kids, " ")))
	obj(fontObj, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, stream := range streams {
		p := pairs[i]
		obj(p.page, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> >> >>",
			pageWidth, pageHeight, p.content, fontObj))
		obj(p.content, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream))
	}
	startxref := body.Len()
	fmt.Fprintf(&body, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for i := 1; i < len(offsets); i++ {
		fmt.Fprintf(&body, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&body, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), startxref)
	return body.Bytes()
}
