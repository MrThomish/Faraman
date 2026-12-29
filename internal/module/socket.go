package module

import (
	"context"
	"errors"
	"io"
	"net"
	"time"
)

const socketTime = 3 * time.Second

// ReadSocket reads all that a Unix socket says, and sends nothing. It serves
// the sockets of packaging/, which give an answer that the agent has no right to
// ask for by itself, because the same right would let it change the service.
func ReadSocket(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, socketTime)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if end, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(end); err != nil {
			return nil, err
		}
	}
	out, err := io.ReadAll(io.LimitReader(conn, maxOutput+1))
	if err == nil && len(out) > maxOutput {
		err = errors.New("the answer is too long")
	}
	return out, err
}
