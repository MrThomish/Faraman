// Package limit bounds what strangers can take from a program before anybody knows
// who they are: connections, requests, and names to remember.
package limit

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Network is what counts as one visitor in the limits: an IPv4 address, or the
// 64 first bits of an IPv6 one, because a single machine usually chooses the
// others as it likes (RFC 4291, section 2.5.4, and RFC 8981).
func Network(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	if ip = ip.Unmap(); ip.Is4() {
		return ip.String()
	}
	p, _ := ip.WithZone("").Prefix(64) // never fails: 64 is less than 128
	return p.String()
}

func visitor(address string) string {
	if host, _, err := net.SplitHostPort(address); err == nil {
		address = host
	}
	return Network(address)
}

// Listener keeps at most a number of open connections, which bounds the memory
// that strangers can use before they are known. When there is one too many, the
// visitor who holds the most loses the oldest of theirs: someone who opens
// thousands of connections does not shut the others out.
func Listener(l net.Listener, most int) net.Listener {
	return &limited{Listener: l, most: most, held: map[string][]*held{}}
}

type limited struct {
	net.Listener
	most int

	mu   sync.Mutex
	open int
	held map[string][]*held // by visitor, the oldest first
}

type held struct {
	net.Conn
	from *limited
	who  string
	once sync.Once
}

func (l *limited) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	h := &held{Conn: c, from: l, who: visitor(c.RemoteAddr().String())}
	l.mu.Lock()
	l.held[h.who] = append(l.held[h.who], h)
	l.open++
	var last *held
	if l.open > l.most {
		var most []*held
		for _, all := range l.held {
			if len(all) > len(most) {
				most = all
			}
		}
		last = most[0]
		l.drop(last)
	}
	l.mu.Unlock()
	if last != nil {
		_ = last.Close()
	}
	return h, nil
}

// drop forgets a connection. l.mu must be held.
func (l *limited) drop(h *held) {
	h.once.Do(func() {
		all := l.held[h.who]
		for i := range all {
			if all[i] == h {
				all = append(all[:i:i], all[i+1:]...)
				break
			}
		}
		if l.held[h.who] = all; len(all) == 0 {
			delete(l.held, h.who)
		}
		l.open--
	})
}

func (h *held) Close() error {
	h.from.mu.Lock()
	h.from.drop(h)
	h.from.mu.Unlock()
	return h.Conn.Close()
}

// Handler answers at most a number of requests at once, and a smaller one for
// each person, so that one of them cannot take all the memory with large pages.
// The others wait for a moment, then get the other answer.
func Handler(next, refuse http.Handler, most, each int, who func(*http.Request) string) http.Handler {
	var (
		slots = make(chan struct{}, most)
		mu    sync.Mutex
		by    = map[string]int{}
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := who(r)
		mu.Lock()
		ok := by[name] < each
		if ok {
			by[name]++
		}
		mu.Unlock()
		if !ok {
			refuse.ServeHTTP(w, r)
			return
		}
		defer func() {
			mu.Lock()
			defer mu.Unlock()
			if by[name]--; by[name] == 0 {
				delete(by, name)
			}
		}()
		late := time.NewTimer(patience)
		defer late.Stop()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			next.ServeHTTP(w, r)
		case <-r.Context().Done():
		case <-late.C:
			refuse.ServeHTTP(w, r)
		}
	})
}

const patience = 5 * time.Second

// JSON tells whether a text can be decoded without taking much more memory than
// its size. An empty list is written with 3 bytes and takes 24 once decoded; an
// object takes hundreds. The text does not have to be right: a decoder refuses
// it afterwards, and finds no more values than this has counted.
func JSON(text []byte, objects, values int) bool {
	quoted := false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{':
			objects--
			values--
		case c == '[', c == ',':
			values--
		}
	}
	return objects >= 0 && values >= 0
}
