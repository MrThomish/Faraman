// Package qr draws a short text as a QR code (ISO/IEC 18004), in a terminal or
// in a page.
//
// It covers what an account link needs: bytes, error correction level L and
// versions 1 to 9, where every block of a version has the same size.
package qr

import (
	"errors"
	"fmt"
	"strings"
)

// version describes one size of code, at error correction level L.
type version struct {
	data   int   // data bytes, over all blocks
	check  int   // error correction bytes of each block
	blocks int   // number of blocks
	align  []int // positions of the alignment patterns
}

var versions = []version{
	{19, 7, 1, nil},
	{34, 10, 1, []int{6, 18}},
	{55, 15, 1, []int{6, 22}},
	{80, 20, 1, []int{6, 26}},
	{108, 26, 1, []int{6, 30}},
	{136, 18, 2, []int{6, 34}},
	{156, 20, 2, []int{6, 22, 38}},
	{194, 24, 2, []int{6, 24, 42}},
	{232, 30, 2, []int{6, 26, 46}},
}

// ErrTooLong is returned for a text that does not fit in version 9.
var ErrTooLong = errors.New("text too long for a QR code")

const quiet = 4 // light modules required around the code

// Terminal returns the code drawn with half-height characters, two rows per
// line. Black on white is forced, because many readers refuse inverted codes.
func Terminal(text string) (string, error) {
	g, err := encode(text)
	if err != nil {
		return "", err
	}
	dark := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x >= 0 && y >= 0 && x < g.size && y < g.size && g.dark[y][x]
	}
	var b strings.Builder
	side := g.size + 2*quiet
	for y := 0; y < side; y += 2 {
		b.WriteString("\x1b[38;5;16;48;5;231m")
		for x := range side {
			switch top, bottom := dark(x, y), dark(x, y+1); {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String(), nil
}

// Path returns the dark modules as the data of an SVG path, and the side of the
// drawing with its light border.
func Path(text string) (side int, path string, err error) {
	g, err := encode(text)
	if err != nil {
		return 0, "", err
	}
	var b strings.Builder
	for y, row := range g.dark {
		for x := 0; x < g.size; x++ {
			from := x
			for x < g.size && row[x] {
				x++
			}
			if x > from {
				fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", from+quiet, y+quiet, x-from, x-from)
			}
		}
	}
	return g.size + 2*quiet, b.String(), nil
}

// encode keeps the mask that is the easiest to read.
func encode(text string) (*grid, error) {
	var best *grid
	lowest := 0
	for mask := range 8 {
		g, err := encodeMask(text, mask)
		if err != nil {
			return nil, err
		}
		if p := g.penalty(); best == nil || p < lowest {
			best, lowest = g, p
		}
	}
	return best, nil
}

func encodeMask(text string, mask int) (*grid, error) {
	for i, v := range versions {
		if len(text)+2 <= v.data { // 4 bits of mode, 8 of length, 4 of end
			g := newGrid(i+1, v)
			g.place(v.codewords(text), mask)
			g.format(mask)
			return g, nil
		}
	}
	return nil, ErrTooLong
}

// codewords returns the data and its error correction, interleaved.
func (v version) codewords(text string) []byte {
	data := make([]byte, 0, v.data)
	last := byte(4)                                              // mode: bytes
	for _, c := range append([]byte{byte(len(text))}, text...) { // #nosec G115 -- at most 230
		data = append(data, last<<4|c>>4)
		last = c & 15
	}
	data = append(data, last<<4)
	for pad := byte(0xec); len(data) < v.data; pad ^= 0xec ^ 0x11 {
		data = append(data, pad)
	}

	size := v.data / v.blocks
	out := make([]byte, 0, v.data+v.check*v.blocks)
	for i := range size {
		for b := range v.blocks {
			out = append(out, data[b*size+i])
		}
	}
	checks := make([][]byte, v.blocks)
	for b := range checks {
		checks[b] = remainder(data[b*size:(b+1)*size], v.check)
	}
	for i := range v.check {
		for _, c := range checks {
			out = append(out, c[i])
		}
	}
	return out
}

// multiply works in the field of 256 elements of QR codes.
func multiply(a, b byte) byte {
	var p byte
	for ; b > 0; b >>= 1 {
		if b&1 == 1 {
			p ^= a
		}
		carry := a >> 7
		a = a<<1 ^ carry*0x1d
	}
	return p
}

// remainder returns the n Reed-Solomon bytes of the data.
func remainder(data []byte, n int) []byte {
	generator := make([]byte, n) // without its first coefficient, always 1
	generator[n-1] = 1
	root := byte(1)
	for range n {
		for i := range generator {
			generator[i] = multiply(generator[i], root)
			if i+1 < n {
				generator[i] ^= generator[i+1]
			}
		}
		root = multiply(root, 2)
	}
	rest := make([]byte, n)
	for _, d := range data {
		factor := d ^ rest[0]
		copy(rest, rest[1:])
		rest[n-1] = 0
		for i, g := range generator {
			rest[i] ^= multiply(g, factor)
		}
	}
	return rest
}

type grid struct {
	size  int
	dark  [][]bool
	fixed [][]bool // patterns that carry no data
}

func (g *grid) set(x, y int, dark bool) {
	g.dark[y][x], g.fixed[y][x] = dark, true
}

// newGrid draws the patterns that do not depend on the data.
func newGrid(number int, v version) *grid {
	g := &grid{size: 17 + 4*number}
	for range g.size {
		g.dark = append(g.dark, make([]bool, g.size))
		g.fixed = append(g.fixed, make([]bool, g.size))
	}
	for i := range g.size {
		g.set(6, i, i%2 == 0)
		g.set(i, 6, i%2 == 0)
	}
	end := g.size - 7
	for _, corner := range [][2]int{{0, 0}, {end, 0}, {0, end}} {
		for dy := -1; dy <= 7; dy++ {
			for dx := -1; dx <= 7; dx++ {
				x, y := corner[0]+dx, corner[1]+dy
				if x >= 0 && y >= 0 && x < g.size && y < g.size {
					ring := max(abs(dx-3), abs(dy-3))
					g.set(x, y, ring != 2 && ring != 4)
				}
			}
		}
	}
	for i, cy := range v.align {
		for j, cx := range v.align {
			last := len(v.align) - 1
			if i == 0 && (j == 0 || j == last) || i == last && j == 0 {
				continue // a corner pattern is there
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					g.set(cx+dx, cy+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	g.format(0) // reserves the place
	if number >= 7 {
		bits := number<<12 | bch(number<<12, 0x1f25, 12)
		for i := range 18 {
			dark := bits>>i&1 == 1
			g.set(i/3, g.size-11+i%3, dark)
			g.set(g.size-11+i%3, i/3, dark)
		}
	}
	return g
}

// bch returns the remainder that protects format and version numbers.
func bch(value, generator, degree int) int {
	for bit := 17; bit >= degree; bit-- {
		if value>>bit&1 == 1 {
			value ^= generator << (bit - degree)
		}
	}
	return value
}

// format writes the correction level and the mask, twice.
func (g *grid) format(mask int) {
	value := (1<<3 | mask) << 10 // 1: level L
	bits := (value | bch(value, 0x537, 10)) ^ 0x5412
	for i := range 15 {
		dark := bits>>i&1 == 1
		switch {
		case i < 6:
			g.set(8, i, dark)
		case i < 8:
			g.set(8, i+1, dark)
		case i == 8:
			g.set(7, 8, dark)
		default:
			g.set(14-i, 8, dark)
		}
		if i < 8 {
			g.set(g.size-1-i, 8, dark)
		} else {
			g.set(8, g.size-15+i, dark)
		}
	}
	g.set(8, g.size-8, true)
}

// place writes the data in columns of two, up then down, from the right.
func (g *grid) place(codewords []byte, mask int) {
	bit := 0
	up := true
	for right := g.size - 1; right > 0; right -= 2 {
		if right == 6 {
			right-- // the timing pattern takes a whole column
		}
		for i := range g.size {
			y := i
			if up {
				y = g.size - 1 - i
			}
			for x := right; x > right-2; x-- {
				if g.fixed[y][x] {
					continue
				}
				// The few modules left after the data are light.
				dark := bit < 8*len(codewords) && codewords[bit/8]>>(7-bit%8)&1 == 1
				g.dark[y][x] = dark != masked(mask, x, y)
				bit++
			}
		}
		up = !up
	}
}

func masked(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (x/3+y/2)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	}
	return ((x+y)%2+x*y%3)%2 == 0
}

// penalty is the score of the standard: high for shapes that disturb readers.
func (g *grid) penalty() int {
	total, count := 0, 0
	for _, turned := range []bool{false, true} {
		at := func(i, j int) bool {
			if turned {
				return g.dark[j][i]
			}
			return g.dark[i][j]
		}
		for i := range g.size {
			run, window := 0, 0
			for j := range g.size {
				if j > 0 && at(i, j) == at(i, j-1) {
					run++
				} else {
					run = 1
				}
				if run == 5 {
					total += 3
				} else if run > 5 {
					total++
				}
				window = window << 1 & 0x7ff
				if at(i, j) {
					window |= 1
				}
				// Looks like a corner pattern: 1011101 beside four light modules.
				if j >= 10 && (window == 0x5d0 || window == 0x05d) {
					total += 40
				}
			}
		}
	}
	for y := range g.size {
		for x := range g.size {
			c := g.dark[y][x]
			if c {
				count++
			}
			if x > 0 && y > 0 && c == g.dark[y-1][x] && c == g.dark[y][x-1] && c == g.dark[y-1][x-1] {
				total += 3
			}
		}
	}
	return total + abs(count*20-g.size*g.size*10)/(g.size*g.size)*10
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
