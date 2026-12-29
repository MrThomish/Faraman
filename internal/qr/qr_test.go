package qr

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const link = "otpauth://totp/Faraman:alice?issuer=Faraman&secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&"

// The expected codes were drawn by segno 1.6, an independent implementation:
// the longest text of each version, with two masks.
func TestSameAsSegno(t *testing.T) {
	text := strings.Repeat(link, 4)
	for _, c := range []struct {
		length, mask int
		sum          string
	}{
		{17, 1, "e90f0de6bc862c98f1cd7cef549f0d04cdb117cc1d2dc1ea05c2d0c95b1a244b"},
		{17, 4, "3279fac6b805bd7677061c974da7bcf41c5791d118fb835836f73debe6ae99b4"},
		{32, 2, "adcf277dc0f578d11d861db243df1493977831532f83e8868cf6aa1791eb105b"},
		{32, 5, "4928bf726a85f75ef49239817197e905ffcab3ea12afe55b486bc12f1e9b0f42"},
		{53, 3, "347760fccc0c45cbd56dfc07604aefa09de00b2cd8da49ef1db8561b482cb055"},
		{53, 6, "6eb6f39087349e442d400b0b2a22512a954b2fb9a392cf1e9b15710331708c4c"},
		{78, 4, "8863826aacf3e03f4c49b23351a7a64ea705f0a001bcbd3b54a5ed46ad944df3"},
		{78, 7, "86043b2ebdccaf05445ec04f06b3268af001ff7b0bffcd3178be835bf81be472"},
		{106, 5, "a77f91843fcde8a466bd1c1455cc11a1b08aa9bba0c792788b93e27439bb6d59"},
		{106, 0, "bdb5325401776af6a313fe4f81d8c0bcc9da22311d862132d1bed6f26a1c8c22"},
		{134, 6, "a8ffd39850bead5d17b0cdcce03f0e4fbce1b4307ac96b3586e1978fa3052259"},
		{134, 1, "597f32a3e76a32f40d7fb2b6e355de1c19e67e6070036d42e793e5642e334623"},
		{154, 7, "f23d8ef8f30e31c2924f54e5993a30263f90ccea8a69032fb4055d84037ea94e"},
		{154, 2, "f6f02219e3dc90789c6e54cd826d21a0d432d2b231936369e846bc47959918d2"},
		{192, 0, "97ffc98151f26fc7ad5b21efc631037d711def1e8f935b1d0871cf91c4847f2f"},
		{192, 3, "fde17c89a276632adb6c8b801eedee421dc0503a92cb861e871d03f51bc1bdf9"},
		{230, 1, "a8f034448a6e2c74f83d5c6faccc3448f2a6c8717653f65e980f0382e1227335"},
		{230, 4, "e3505a710e8567f7090b675ee76d31faeaf946269d74a6b895a8e706c7a349c1"},
	} {
		g, err := encodeMask(text[:c.length], c.mask)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, row := range g.dark {
			for _, dark := range row {
				if dark {
					b.WriteByte('1')
				} else {
					b.WriteByte('0')
				}
			}
		}
		sum := sha256.Sum256([]byte(b.String()))
		if got := hex.EncodeToString(sum[:]); got != c.sum {
			t.Errorf("%d bytes, mask %d: the code differs", c.length, c.mask)
		}
	}
}

func TestTerminal(t *testing.T) {
	out, err := Terminal(strings.TrimSuffix(link, "&"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 23 { // version 5: 37 modules and 8 around, two per line
		t.Fatalf("%d lines", len(lines))
	}
	for _, l := range lines {
		l = strings.TrimSuffix(strings.TrimPrefix(l, "\x1b[38;5;16;48;5;231m"), "\x1b[0m")
		if n := len([]rune(l)); n != 45 {
			t.Fatalf("%d columns: %q", n, l)
		}
	}
	if _, err := Terminal(strings.Repeat("a", 231)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("too long: %v", err)
	}
}

// The drawing for a page has the same modules as the one for a terminal.
func TestPath(t *testing.T) {
	side, path, err := Path(link)
	if err != nil {
		t.Fatal(err)
	}
	g, _ := encode(link)
	if side != g.size+2*quiet {
		t.Fatalf("side %d", side)
	}
	drawn := make([][]bool, side)
	for i := range drawn {
		drawn[i] = make([]bool, side)
	}
	for _, run := range strings.Split(strings.TrimPrefix(path, "M"), "M") {
		var x, y, n, back int
		if _, err := fmt.Sscanf(run, "%d %dh%dv1h%dz", &x, &y, &n, &back); err != nil || back != -n {
			t.Fatalf("%q: %v", run, err)
		}
		for i := range n {
			drawn[y][x+i] = true
		}
	}
	for y := range side {
		for x := range side {
			inside := x >= quiet && y >= quiet && x < quiet+g.size && y < quiet+g.size
			if want := inside && g.dark[y-quiet][x-quiet]; drawn[y][x] != want {
				t.Fatalf("module %d, %d: %v", x, y, drawn[y][x])
			}
		}
	}
	if _, _, err := Path(strings.Repeat("a", 231)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("too long: %v", err)
	}
}
