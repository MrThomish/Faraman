package module

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

const (
	maxOutput = 16 << 20
	maxErrors = 64 << 10
)

// Command runs a program of the system and returns what it prints, and its
// exit code. Modules only use it to ask questions. An argument never comes from
// a reader, and one that comes from a service is checked first.
func Command(ctx context.Context, name string, args ...string) (out []byte, code int, err error) {
	out, _, code, err = CommandErrors(ctx, name, args...)
	return out, code, err
}

// CommandErrors also returns the start of what the program prints as errors.
func CommandErrors(ctx context.Context, name string, args ...string) (out, said []byte, code int, err error) {
	// Some programs insist on writing a log or a cache in their home folder.
	home, err := os.MkdirTemp("", "faraman-")
	if err != nil {
		return nil, nil, 0, err
	}
	defer os.RemoveAll(home)
	c := exec.CommandContext(ctx, name, args...) // #nosec G204 -- see above
	c.Dir = home
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "LC_ALL=C.UTF-8"} // answers in English
	c.WaitDelay = time.Second
	complaints := &start{}
	c.Stderr = complaints
	pipe, err := c.StdoutPipe()
	if err != nil {
		return nil, nil, 0, err
	}
	if err := c.Start(); err != nil {
		return nil, nil, 0, err
	}
	out, err = io.ReadAll(io.LimitReader(pipe, maxOutput+1))
	if err == nil && len(out) > maxOutput {
		err = errors.New("the answer is too long")
	}
	if err != nil {
		_ = c.Process.Kill()
	}
	var exit *exec.ExitError
	if end := c.Wait(); errors.As(end, &exit) && exit.Exited() {
		code = exit.ExitCode()
	} else {
		err = errors.Join(err, end)
	}
	return out, complaints.kept, code, err
}

// start keeps the first bytes of what it receives.
type start struct{ kept []byte }

func (s *start) Write(b []byte) (int, error) {
	s.kept = append(s.kept, b[:min(len(b), maxErrors-len(s.kept))]...)
	return len(b), nil
}
