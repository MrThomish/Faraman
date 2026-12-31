package module

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReadSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s")
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", path)
	if err != nil {
		t.Skip("no Unix socket here:", err)
	}
	defer l.Close()
	go func() {
		if c, err := l.Accept(); err == nil {
			_, _ = c.Write([]byte("1,0,0,0,0\n"))
			_ = c.Close()
		}
	}()
	if out, err := ReadSocket(t.Context(), path); err != nil || string(out) != "1,0,0,0,0\n" {
		t.Error(string(out), err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = ReadSocket(ctx, path) // nobody accepts any more
	if err == nil {
		t.Error("a silent socket is accepted")
	}
	if en, fr := SocketError("chrony", path, err); !strings.Contains(en, "did not finish") || !strings.Contains(fr, "pas terminé") {
		t.Error(err, en, fr)
	}
	_, err = ReadSocket(t.Context(), path+"-absent")
	if err == nil {
		t.Error("an absent socket is accepted")
	}
	if en, fr := SocketError("chrony", path, err); !strings.Contains(en, path+" does not answer") || !strings.Contains(fr, path+" ne répond pas") {
		t.Error(err, en, fr)
	}
}

// A problem is checked less and less often, and never stops being checked.
func TestDoubt(t *testing.T) {
	k, now, asked := &Kept{}, time.Unix(1, 0), 0
	for range 100 {
		if _, _, err := k.Ask(now, 24*time.Hour, func() ([]byte, error) { asked++; return []byte("x"), nil }); err != nil {
			t.Fatal(err)
		}
		k.Doubt()
		if k.doubt < soon || k.doubt > longest {
			t.Fatalf("after %d answers: %s", asked, k.doubt)
		}
		now = now.Add(longest)
	}
	if asked != 100 || k.doubt != longest {
		t.Errorf("asked %d times, at the end every %s", asked, k.doubt)
	}
}
