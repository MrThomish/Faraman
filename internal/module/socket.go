package module

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// socketTime leaves a module the time to say that a socket is slow.
const socketTime = 4 * time.Second

var errSlow = errors.New("the socket is too slow")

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
	if errors.Is(err, os.ErrDeadlineExceeded) {
		err = errSlow
	}
	return out, err
}

// SocketError explains why nothing was read. The guide has a section of the
// same name as the service.
func SocketError(service, path string, err error) (en, fr string) {
	if errors.Is(err, errSlow) {
		seconds := int(socketTime / time.Second)
		return fmt.Sprintf("%s cannot be read: %s did not finish its answer within %d seconds. This machine is slow, or very busy.", service, path, seconds),
			fmt.Sprintf("%s ne peut pas être lu : %s n’a pas terminé sa réponse en %d secondes. Cette machine est lente, ou très occupée.", service, path, seconds)
	}
	return fmt.Sprintf("%[1]s cannot be read: %[2]s does not answer the agent. See “%[1]s” in the installation guide.", service, path),
		fmt.Sprintf("%[1]s ne peut pas être lu : %[2]s ne répond pas à l’agent. Voir « %[1]s » dans le guide d’installation.", service, path)
}

// Kept is the last answer of such a socket. systemd starts a service for each
// answer, and each start and stop is a line in the audit log of the machine.
type Kept struct {
	answer []byte
	at     time.Time
	// doubt is how long an answer that shows a problem serves, and before is
	// the same for the answer that came before it.
	doubt, before time.Duration
}

// soon is shorter than the time between two readings: a problem is first
// checked at the next one.
const soon = 20 * time.Second

// Ask gives an answer that is younger than keep, and when it was given. Runner
// never reads a module twice at the same time, so nothing is locked.
func (k *Kept) Ask(now time.Time, keep time.Duration, ask func() ([]byte, error)) (answer []byte, at time.Time, err error) {
	if k.doubt > 0 {
		keep = min(keep, k.doubt)
	}
	if age := now.Sub(k.at); !k.at.IsZero() && age >= 0 && age < keep {
		return k.answer, k.at, nil
	}
	if answer, err = ask(); err != nil {
		*k = Kept{}
		return nil, now, err
	}
	*k = Kept{answer: answer, at: now, before: k.doubt}
	return answer, now, nil
}

// Doubt is for an answer that shows a problem, which may end at once, as after a
// restart, or last for days. It serves for a short time, then twice as long each
// time that the problem is still there, up to the usual time.
func (k *Kept) Doubt() { k.doubt = min(max(soon, 2*k.before), longest) }

// longest is more than the usual time of every module, and keeps a problem that
// lasts for months from counting too far.
const longest = time.Hour
