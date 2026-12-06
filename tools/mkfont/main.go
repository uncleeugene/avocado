// mkfont turns one of the int10h "Oldschool PC Font Resource" pixel
// outline fonts (PxPlus_*.ttf) into the glyph table avocado's browser
// terminal draws from: every glyph as rows of pixels, so the page draws
// them exactly, with no font smoothing.
//
//	go run . -size 16 -ttf PxPlus_IBM_VGA_8x16.ttf -name "IBM VGA 8x16" -o ../../web/static/fonts/vga8x16.json
//
// The fonts are (c) VileR, int10h.org, CC BY-SA 4.0; so are the tables
// made from them.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/encoding/charmap"
)

// The characters a BBS needs: ASCII, both code pages, the glyphs CP437
// shows for control codes, and what callers type in UTF-8.
var ranges = [][2]rune{
	{0x20, 0x7E}, {0xA0, 0x17F}, {0x192, 0x192}, {0x370, 0x3FF}, {0x400, 0x45F},
	{0x2010, 0x2044}, {0x207F, 0x207F}, {0x20A7, 0x20AC}, {0x2116, 0x2122},
	{0x2190, 0x21FF}, {0x2205, 0x2265}, {0x2302, 0x2321}, {0x2500, 0x25FF},
	{0x263A, 0x266B}, {0x221A, 0x221E},
}

// cp437Controls are the glyphs of CP437's bytes 0x01-0x1F and 0x7F.
var cp437Controls = []rune("☺☻♥♦♣♠•◘○◙♂♀♪♫☼►◄↕‼¶§▬↨↑↓→←∟↔▲▼⌂")

func main() {
	ttf := flag.String("ttf", "", "the PxPlus .ttf file")
	name := flag.String("name", "", "the font's name, for the page")
	out := flag.String("o", "", "the JSON file to write")
	size := flag.Int("size", 16, "the font's cell height in pixels")
	flag.Parse()
	if *ttf == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	data, err := os.ReadFile(*ttf)
	if err != nil {
		log.Fatal(err)
	}
	f, err := opentype.Parse(data)
	if err != nil {
		log.Fatal(err)
	}

	want := map[rune]bool{}
	for _, r := range ranges {
		for c := r[0]; c <= r[1]; c++ {
			want[c] = true
		}
	}
	for _, c := range cp437Controls {
		want[c] = true
	}
	for b := 0x80; b <= 0xFF; b++ {
		want[charmap.CodePage437.DecodeByte(byte(b))] = true
		want[charmap.CodePage866.DecodeByte(byte(b))] = true
	}

	// The cell: the advance of "M" and the line height at the font's own
	// size (its cell height: 16 for the 8x16 fonts).
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(*size), DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		log.Fatal(err)
	}
	m := face.Metrics()
	adv, _ := face.GlyphAdvance('M')
	w, h, ascent := adv.Round(), m.Height.Round(), m.Ascent.Round()
	if h != *size || adv.Ceil() != adv.Floor() {
		log.Fatalf("at %d px the cell is %v x %v: not the font's own size", *size, adv, m.Height)
	}

	glyphs := map[string]string{}
	digits := (w + 3) / 4
	missing := 0
	for c := range want {
		if c != ' ' {
			if _, ok := face.GlyphAdvance(c); !ok {
				missing++
				continue
			}
		}
		img := image.NewAlpha(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.Transparent, image.Point{}, draw.Src)
		d := font.Drawer{Dst: img, Src: image.Opaque, Face: face, Dot: fixed.P(0, ascent)}
		d.DrawString(string(c))
		var rows strings.Builder
		for y := 0; y < h; y++ {
			bits := 0
			for x := 0; x < w; x++ {
				bits <<= 1
				if img.AlphaAt(x, y).A >= 128 {
					bits |= 1
				}
			}
			fmt.Fprintf(&rows, "%0*x", digits, bits)
		}
		glyphs[strconv.Itoa(int(c))] = rows.String()
	}

	keys := make([]string, 0, len(glyphs))
	for k := range glyphs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { a, _ := strconv.Atoi(keys[i]); b, _ := strconv.Atoi(keys[j]); return a < b })
	var b strings.Builder
	fmt.Fprintf(&b, "{\"name\":%q,\"width\":%d,\"height\":%d,\n\"credit\":\"%s\",\n\"glyphs\":{", *name, w, h,
		"Font: VileR, The Ultimate Oldschool PC Font Pack, int10h.org, CC BY-SA 4.0")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		if i%8 == 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%q:%q", k, glyphs[k])
	}
	b.WriteString("}}\n")
	var check map[string]any
	if err := json.Unmarshal([]byte(b.String()), &check); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, []byte(b.String()), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("%s: %dx%d, %d glyphs, %d not in the font", *out, w, h, len(glyphs), missing)
}
