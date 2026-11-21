package window

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// Box-drawing, block and braille characters are drawn as shapes that fill
// their cell exactly, as kitty does: from a font they leave gaps between
// cells, which breaks logos (Claude Code's), borders and btop's graphs.

// boxLines gives each box-drawing character's arms: up, right, down, left;
// 0 none, 1 light, 2 heavy, 3 double. Dashed lines are drawn solid.
var boxLines = map[rune]string{
	0x2500: "0101",
	0x2501: "0202",
	0x2502: "1010",
	0x2503: "2020",
	0x2504: "0101",
	0x2505: "0202",
	0x2506: "1010",
	0x2507: "2020",
	0x2508: "0101",
	0x2509: "0202",
	0x250A: "1010",
	0x250B: "2020",
	0x250C: "0110",
	0x250D: "0210",
	0x250E: "0120",
	0x250F: "0220",
	0x2510: "0011",
	0x2511: "0012",
	0x2512: "0021",
	0x2513: "0022",
	0x2514: "1100",
	0x2515: "1200",
	0x2516: "2100",
	0x2517: "2200",
	0x2518: "1001",
	0x2519: "1002",
	0x251A: "2001",
	0x251B: "2002",
	0x251C: "1110",
	0x251D: "1210",
	0x251E: "2110",
	0x251F: "1120",
	0x2520: "2120",
	0x2521: "2210",
	0x2522: "1220",
	0x2523: "2220",
	0x2524: "1011",
	0x2525: "1012",
	0x2526: "2011",
	0x2527: "1021",
	0x2528: "2021",
	0x2529: "2012",
	0x252A: "1022",
	0x252B: "2022",
	0x252C: "0111",
	0x252D: "0112",
	0x252E: "0211",
	0x252F: "0212",
	0x2530: "0121",
	0x2531: "0122",
	0x2532: "0221",
	0x2533: "0222",
	0x2534: "1101",
	0x2535: "1102",
	0x2536: "1201",
	0x2537: "1202",
	0x2538: "2101",
	0x2539: "2102",
	0x253A: "2201",
	0x253B: "2202",
	0x253C: "1111",
	0x253D: "1112",
	0x253E: "1211",
	0x253F: "1212",
	0x2540: "2111",
	0x2541: "1121",
	0x2542: "2121",
	0x2543: "2112",
	0x2544: "2211",
	0x2545: "1122",
	0x2546: "1221",
	0x2547: "2212",
	0x2548: "1222",
	0x2549: "2122",
	0x254A: "2221",
	0x254B: "2222",
	0x254C: "0101",
	0x254D: "0202",
	0x254E: "1010",
	0x254F: "2020",
	0x2550: "0303",
	0x2551: "3030",
	0x2552: "0310",
	0x2553: "0130",
	0x2554: "0330",
	0x2555: "0013",
	0x2556: "0031",
	0x2557: "0033",
	0x2558: "1300",
	0x2559: "3100",
	0x255A: "3300",
	0x255B: "1003",
	0x255C: "3001",
	0x255D: "3003",
	0x255E: "1310",
	0x255F: "3130",
	0x2560: "3330",
	0x2561: "1013",
	0x2562: "3031",
	0x2563: "3033",
	0x2564: "0313",
	0x2565: "0131",
	0x2566: "0333",
	0x2567: "1303",
	0x2568: "3101",
	0x2569: "3303",
	0x256A: "1313",
	0x256B: "3131",
	0x256C: "3333",
	0x256D: "0110",
	0x256E: "0011",
	0x256F: "1001",
	0x2570: "1100",
	0x2574: "0001",
	0x2575: "1000",
	0x2576: "0100",
	0x2577: "0010",
	0x2578: "0002",
	0x2579: "2000",
	0x257A: "0200",
	0x257B: "0020",
	0x257C: "0201",
	0x257D: "1020",
	0x257E: "0102",
	0x257F: "2010"}

// isRounded reports the four rounded corners ╭╮╯╰.
func isRounded(r rune) bool { return r >= 0x256D && r <= 0x2570 }

// cellDrawn reports whether r is drawn as shapes instead of from the font.
func cellDrawn(r rune) bool {
	if _, ok := boxLines[r]; ok {
		return true
	}
	return r >= 0x2580 && r <= 0x259F || r >= 0x2800 && r <= 0x28FF
}

// drawCellGlyph draws r over the cell at (x, y) of size w×h in c. It
// returns false for characters it doesn't draw.
func drawCellGlyph(ops *op.Ops, r rune, x, y, w, h int, c color.NRGBA) bool {
	switch {
	case r >= 0x2800 && r <= 0x28FF:
		drawBraille(ops, r, x, y, w, h, c)
		return true
	case r >= 0x2580 && r <= 0x259F:
		drawBlock(ops, r, x, y, w, h, c)
		return true
	}
	arms, ok := boxLines[r]
	if !ok || len(arms) != 4 {
		return false
	}
	light := max(h/18, 1)
	heavy := max(light*2, 2)
	cx, cy := x+w/2, y+h/2
	if isRounded(r) {
		drawArc(ops, r, x, y, w, h, light, c)
		return true
	}
	for dir, a := range arms {
		weight := int(a - '0')
		if weight == 0 {
			continue
		}
		t := light
		if weight == 2 {
			t = heavy
		}
		// Each arm runs from the centre (overlapping by half a line, so
		// joins have no notch) to the cell's edge.
		offsets := []int{0}
		if weight == 3 {
			gap := max(light, 1)
			offsets = []int{-gap - light/2 - 1, gap + light/2 + 1}
		}
		for _, o := range offsets {
			var rect image.Rectangle
			switch dir {
			case 0: // up
				rect = image.Rect(cx+o-t/2, y, cx+o-t/2+t, cy+t-t/2)
			case 1: // right
				rect = image.Rect(cx-t/2, cy+o-t/2, x+w, cy+o-t/2+t)
			case 2: // down
				rect = image.Rect(cx+o-t/2, cy-t/2, cx+o-t/2+t, y+h)
			case 3: // left
				rect = image.Rect(x, cy+o-t/2, cx+t-t/2, cy+o-t/2+t)
			}
			fillRect(ops, rect, c)
		}
	}
	return true
}

// drawArc draws a rounded corner: a quarter curve between the middles of
// two cell edges.
func drawArc(ops *op.Ops, r rune, x, y, w, h, t int, c color.NRGBA) {
	fx, fy, cx, cy := float32(x), float32(y), float32(x)+float32(w)/2, float32(y)+float32(h)/2
	right, bottom := fx+float32(w), fy+float32(h)
	var from, to f32.Point
	switch r {
	case 0x256D: // ╭ down and right
		from, to = f32.Pt(cx, bottom), f32.Pt(right, cy)
	case 0x256E: // ╮ down and left
		from, to = f32.Pt(cx, bottom), f32.Pt(fx, cy)
	case 0x256F: // ╯ up and left
		from, to = f32.Pt(cx, fy), f32.Pt(fx, cy)
	default: // ╰ up and right
		from, to = f32.Pt(cx, fy), f32.Pt(right, cy)
	}
	var p clip.Path
	p.Begin(ops)
	p.MoveTo(from)
	p.QuadTo(f32.Pt(cx, cy), to)
	paint.FillShape(ops, c, clip.Stroke{Path: p.End(), Width: float32(t)}.Op())
}

// drawBlock draws the block elements ▀▁▂…█▉…▐░▒▓▔▕▖…▟.
func drawBlock(ops *op.Ops, r rune, x, y, w, h int, c color.NRGBA) {
	eighthH := func(n int) int { return h * n / 8 }
	eighthW := func(n int) int { return w * n / 8 }
	fill := func(x0, y0, x1, y1 int) { fillRect(ops, image.Rect(x0, y0, x1, y1), c) }
	switch {
	case r == 0x2580: // ▀
		fill(x, y, x+w, y+h/2)
	case r >= 0x2581 && r <= 0x2588: // ▁..█ lower n/8
		n := int(r-0x2581) + 1
		fill(x, y+h-eighthH(n), x+w, y+h)
	case r >= 0x2589 && r <= 0x258F: // ▉..▏ left 7/8..1/8
		n := 8 - int(r-0x2589) - 1
		fill(x, y, x+eighthW(n), y+h)
	case r == 0x2590: // ▐
		fill(x+w/2, y, x+w, y+h)
	case r >= 0x2591 && r <= 0x2593: // ░▒▓ shades
		s := c
		s.A = uint8(int(c.A) * int(r-0x2590) / 4)
		fillRect(ops, image.Rect(x, y, x+w, y+h), s)
	case r == 0x2594: // ▔
		fill(x, y, x+w, y+eighthH(1))
	case r == 0x2595: // ▕
		fill(x+w-eighthW(1), y, x+w, y+h)
	default: // quadrants ▖..▟
		q := map[rune]int{0x2596: 4, 0x2597: 8, 0x2598: 1, 0x2599: 1 | 4 | 8, 0x259A: 1 | 8,
			0x259B: 1 | 2 | 4, 0x259C: 1 | 2 | 8, 0x259D: 2, 0x259E: 2 | 4, 0x259F: 2 | 4 | 8}[r]
		mx, my := x+w/2, y+h/2
		if q&1 != 0 {
			fill(x, y, mx, my)
		}
		if q&2 != 0 {
			fill(mx, y, x+w, my)
		}
		if q&4 != 0 {
			fill(x, my, mx, y+h)
		}
		if q&8 != 0 {
			fill(mx, my, x+w, y+h)
		}
	}
}

// brailleDots maps a braille bit to its column and row in the 2×4 grid.
var brailleDots = [8][2]int{{0, 0}, {0, 1}, {0, 2}, {1, 0}, {1, 1}, {1, 2}, {0, 3}, {1, 3}}

// drawBraille draws the dots of U+2800..U+28FF.
func drawBraille(ops *op.Ops, r rune, x, y, w, h int, c color.NRGBA) {
	bits := int(r - 0x2800)
	cw, ch := w/2, h/4
	dot := max(min(cw, ch)*2/3, 1)
	for i, d := range brailleDots {
		if bits&(1<<i) == 0 {
			continue
		}
		dx := x + d[0]*cw + (cw-dot)/2
		dy := y + d[1]*ch + (ch-dot)/2
		fillRect(ops, image.Rect(dx, dy, dx+dot, dy+dot), c)
	}
}
