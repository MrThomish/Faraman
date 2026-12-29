package module

import (
	"context"
	"net"
	"path/filepath"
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
	if _, err := ReadSocket(ctx, path); err == nil { // nobody accepts any more
		t.Error("a silent socket is accepted")
	}
	if _, err := ReadSocket(t.Context(), path+"-absent"); err == nil {
		t.Error("an absent socket is accepted")
	}
}
