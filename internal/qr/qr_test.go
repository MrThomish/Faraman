package qr

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
)

const link = "otpauth://totp/Planier:alice?issuer=Planier&secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&"

// The expected codes were drawn by segno 1.6, an independent implementation:
// the longest text of each version, with two masks.
func TestSameAsSegno(t *testing.T) {
	text := strings.Repeat(link, 4)
	for _, c := range []struct {
		length, mask int
		sum          string
	}{
		{17, 1, "cc8b3b9d6ab84bbad1c18e80ae68fb3fc3bf7d15cab33e535d6aff2c58cb404b"},
		{17, 4, "8810d3f873a85dba2f13fdec7f24a1f1f365a6bd481f3414d7df5073dcdf06ba"},
		{32, 2, "1b789735f8352c022adaca8f051a34b24b3e8cd0be39512e3eb47f07bd2a2243"},
		{32, 5, "01de3e2e001dc52b2e703ada3f3d475edb3c343c9903467c6bce01ede772d818"},
		{53, 3, "118a0ee11dad8e1c2c59616a60166ef9aefe73e46bbb65f23ac8c104b0322f1f"},
		{53, 6, "0cc36192e742f9b5f8b486d821d0b2e59da848cde2655c02c38ca5b3935e787c"},
		{78, 4, "8b5b4fb4f4ad9ac527aecaf2f1b1985561908b83c7d5233da1cae0659dda399f"},
		{78, 7, "c8870f0710086c97b3258edca19a698932b6f693a51141d01ac3e778974cdfa8"},
		{106, 5, "e561c4ff34de54c5bbc688d3bc3eca29d089aa406cbab6fb643ec2f1257e1b4d"},
		{106, 0, "542f16fa5e6f2c7a9e93cf1610342773e9eebfd9c749794297666d4e265ed20b"},
		{134, 6, "325158a79bdc8c5c1ab7a5e2874057b6d4194fd72c1f592495310ae7d2edb059"},
		{134, 1, "b7ef926b4997fd14ca2b7c8e94c66c15698b483762ca1faf211b777ada5dece7"},
		{154, 7, "0c1496639a3e88933010399c74550270bc7f9920b692b33200626759ee348d89"},
		{154, 2, "a30c0860ea370a51d64357a399191545d302f52c6ca2c5fda50873a82ef6272a"},
		{192, 0, "1d4905d7ce4e160a360fafa0e1abdfdd4140da65dc8947739b49793f970bc458"},
		{192, 3, "837cb148059400359209b176c0fb8d605a4d4df1554597ed31f358e76331c273"},
		{230, 1, "c87d503c731948655a4c9aa5ff602cc84910bf0320ed523cbc557dd8b00ea38e"},
		{230, 4, "05481e78666c27b0b33b7b4a10fe3758bd99bceb5133b1ba4ca195a096318667"},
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
