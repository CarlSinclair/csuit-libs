package pdfkit

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
)

const (
	PageWidth  = 595.0
	PageHeight = 842.0

	FontRegular = "F1"
	FontBold    = "F2"
	FontMono    = "F3"

	ptToMM = 25.4 / 72.0
)

type Image struct {
	Type   string
	Width  int
	Height int
	Data   []byte
}

func (i *Image) Valid() bool {
	return i != nil && i.Width > 0 && i.Height > 0 && len(i.Data) > 0
}

type Page struct {
	doc  *Doc
	imgs map[string]*Image
}

func NewPage(opt Options) (*Page, error) {
	d, err := NewDoc(opt)
	if err != nil {
		return nil, err
	}
	return &Page{doc: d, imgs: map[string]*Image{}}, nil
}

func (p *Page) Doc() *Doc { return p.doc }

func (p *Page) pdf() *fpdf.Fpdf { return p.doc.pdf }

func mm(v float64) float64 { return v * ptToMM }

func (p *Page) top(y float64) float64 { return mm(PageHeight - y) }

func (p *Page) LineWidth(w float64) { p.pdf().SetLineWidth(mm(w)) }

func rgb(v float64) int {
	n := int(v*255 + 0.5)
	if n < 0 {
		return 0
	}
	if n > 255 {
		return 255
	}
	return n
}

func (p *Page) StrokeRGB(r, g, b float64) { p.pdf().SetDrawColor(rgb(r), rgb(g), rgb(b)) }

func (p *Page) FillRGB(r, g, b float64) {
	p.pdf().SetFillColor(rgb(r), rgb(g), rgb(b))
	p.pdf().SetTextColor(rgb(r), rgb(g), rgb(b))
}

func (p *Page) Rect(x, y, w, h float64) {
	p.pdf().Rect(mm(x), p.top(y+h), mm(w), mm(h), "D")
}

func (p *Page) FillRect(x, y, w, h float64) {
	p.pdf().Rect(mm(x), p.top(y+h), mm(w), mm(h), "F")
}

func (p *Page) HLine(x1, x2, y float64) {
	p.pdf().Line(mm(x1), p.top(y), mm(x2), p.top(y))
}

func (p *Page) VLine(x, y1, y2 float64) {
	p.pdf().Line(mm(x), p.top(y1), mm(x), p.top(y2))
}

func (p *Page) Register(name string, img *Image) {
	if !img.Valid() || strings.TrimSpace(name) == "" {
		return
	}
	p.imgs[name] = img
}

func (p *Page) Image(name string, x, y, w, h float64) {
	img := p.imgs[strings.TrimSpace(name)]
	if !img.Valid() || w <= 0 || h <= 0 {
		return
	}
	p.doc.Image(name, img.Data, img.Type, mm(x), p.top(y+h), mm(w), mm(h))
}

func (p *Page) ImageFit(name string, img *Image, x, y, w, h float64) {
	if !img.Valid() || strings.TrimSpace(name) == "" || w <= 0 || h <= 0 {
		return
	}
	p.Register(name, img)
	iw, ih := float64(img.Width), float64(img.Height)
	scale := w / iw
	if s := h / ih; s < scale {
		scale = s
	}
	dw, dh := iw*scale, ih*scale
	p.Image(name, x+(w-dw)/2, y+(h-dh)/2, dw, dh)
}

func style(font string) string {
	if strings.ToUpper(strings.TrimSpace(font)) == FontBold {
		return StyleBold
	}
	return StyleRegular
}

func (p *Page) setFont(font string, size int) {
	p.pdf().SetFont(FamilySans, style(font), float64(size))
}

func (p *Page) width(font string, size int, value string) float64 {
	p.setFont(font, size)
	return p.pdf().GetStringWidth(value) / ptToMM
}

func (p *Page) Text(font string, size int, x, y float64, value string) {
	value = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(value), "\r", " "), "\n", " ")
	if value == "" {
		value = "-"
	}
	p.setFont(font, size)
	p.pdf().Text(mm(x), p.top(y), value)
}

func (p *Page) fit(font string, size int, w float64, value string) string {
	value = strings.TrimSpace(value)
	if p.width(font, size, value) <= w {
		return value
	}
	r := []rune(value)
	for len(r) > 3 {
		r = r[:len(r)-1]
		cand := strings.TrimSpace(string(r)) + "..."
		if p.width(font, size, cand) <= w {
			return cand
		}
	}
	return string(r)
}

func (p *Page) TextFit(font string, size int, x, y, w float64, value string) {
	p.Text(font, size, x, y, p.fit(font, size, w, value))
}

func (p *Page) TextShrink(font string, size, minSize int, x, y, w float64, value string) {
	value = strings.TrimSpace(value)
	for size > minSize && p.width(font, size, value) > w {
		size--
	}
	p.TextFit(font, size, x, y, w, value)
}

func (p *Page) CenterText(font string, size int, x, y, w float64, value string) {
	value = p.fit(font, size, w-4, value)
	tx := x + (w-p.width(font, size, value))/2
	if tx < x+2 {
		tx = x + 2
	}
	p.Text(font, size, tx, y, value)
}

func (p *Page) SectionTitle(title string, x, y, w, h float64) {
	p.Rect(x, y, w, h)
	p.pdf().SetFillColor(240, 240, 240)
	p.FillRect(x+0.5, y+h-15, w-1, 14.5)
	p.FillRGB(0, 0, 0)
	p.Text(FontBold, 8, x+5, y+h-10.5, strings.ToUpper(title))
	p.HLine(x, x+w, y+h-15)
}

func (p *Page) Field(label, value string, x, y, w, h float64) {
	p.FieldN(label, value, x, y, w, h, 2, 7)
}

func (p *Page) FieldN(label, value string, x, y, w, h float64, maxLines, valueSize int) {
	if maxLines <= 0 {
		maxLines = 1
	}
	if valueSize <= 0 {
		valueSize = 7
	}
	p.Rect(x, y, w, h)
	p.TextFit(FontRegular, 5, x+3, y+h-8, w-6, strings.ToUpper(label))
	lineY := y + h - 18
	step := float64(valueSize + 2)
	chars := CharsForWidth(w-6, valueSize)
	for i, line := range FitLines(value, chars, maxLines) {
		if lineY-float64(i)*step < y+3 {
			break
		}
		p.Text(FontBold, valueSize, x+3, lineY-float64(i)*step, line)
	}
}

func (p *Page) BarcodeCode128C(value string, x, y, w, h float64) {
	value = digitsOnly(value)
	if value == "" || len(value)%2 != 0 || w <= 0 || h <= 0 {
		p.doc.warnf("pdfkit barcode skipped: value must be numeric and even length len=%d", len(value))
		return
	}
	codes := []int{105}
	checksum := 105
	for i, pos := 0, 1; i < len(value); i, pos = i+2, pos+1 {
		pair, err := strconv.Atoi(value[i : i+2])
		if err != nil || pair < 0 || pair > 99 {
			p.doc.warnf("pdfkit barcode skipped: invalid numeric pair=%q err=%v", value[i:i+2], err)
			return
		}
		codes = append(codes, pair)
		checksum += pair * pos
	}
	codes = append(codes, checksum%103, 106)
	total := 0
	for _, c := range codes {
		for _, ch := range code128Patterns[c] {
			total += int(ch - '0')
		}
	}
	quiet := 6.0
	usable := w - quiet*2
	if usable <= 0 {
		usable, quiet = w, 0
	}
	module := usable / float64(total)
	cursor := x + quiet
	p.pdf().SetFillColor(0, 0, 0)
	for _, c := range codes {
		bar := true
		for _, ch := range code128Patterns[c] {
			seg := float64(ch-'0') * module
			if bar && seg > 0 {
				p.FillRect(cursor, y, seg, h)
			}
			cursor += seg
			bar = !bar
		}
	}
}

func (p *Page) Bytes() ([]byte, error) {
	var buf bytes.Buffer
	if err := p.pdf().Output(&buf); err != nil {
		return nil, fmt.Errorf("pdfkit: render: %w", err)
	}
	return buf.Bytes(), nil
}
