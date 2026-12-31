package limit

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestNetwork(t *testing.T) {
	for address, want := range map[string]string{
		"192.0.2.1":          "192.0.2.1",
		"::ffff:192.0.2.1":   "192.0.2.1",
		"2001:db8:1:2::1":    "2001:db8:1:2::/64",
		"2001:db8:1:2:ff::9": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":    "2001:db8:1:3::/64",
		"fe80::1%eth0":       "fe80::/64",
		"not an address":     "not an address",
		"":                   "",
	} {
		if got := Network(address); got != want {
			t.Errorf("%q counts as %q, want %q", address, got, want)
		}
	}
	if got := visitor("[2001:db8:1:2::7]:443"); got != "2001:db8:1:2::/64" {
		t.Errorf("a connection counts as %q", got)
	}
}

// visitors gives connections that come from the addresses asked for.
type visitors struct {
	net.Listener
	next chan net.Conn
}

type from struct {
	net.Conn
	address string
	closed  bool
}

func (v visitors) Accept() (net.Conn, error) {
	c, ok := <-v.next
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

func (f *from) RemoteAddr() net.Addr {
	a, _ := net.ResolveTCPAddr("tcp", net.JoinHostPort(f.address, "1024"))
	return a
}

func (f *from) Close() error { f.closed = true; return nil }

func TestSomeoneWithManyConnectionsLosesTheirs(t *testing.T) {
	v := visitors{next: make(chan net.Conn, 1)}
	l := Listener(v, 10).(*limited)
	come := func(address string) (*from, net.Conn) {
		f := &from{address: address}
		v.next <- f
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		return f, c
	}
	alice, a := come("192.0.2.1")
	var greedy []*from
	for i := range 100 { // one machine, with many addresses
		f, _ := come(fmt.Sprintf("2001:db8:1:2::%x", i+1))
		greedy = append(greedy, f)
	}
	bob, b := come("198.51.100.1")
	if alice.closed || bob.closed {
		t.Error("the connections of the others are closed")
	}
	open := 0
	for i, f := range greedy {
		if !f.closed {
			open++
			if i < 92 {
				t.Errorf("connection %d was not among the last ones", i)
			}
		}
	}
	if open != 8 || l.open != 10 {
		t.Errorf("%d connections left to who took them all, %d in total", open, l.open)
	}
	// What ends is no longer counted, whoever closes it and how many times.
	for range 3 {
		_ = a.Close()
	}
	_ = b.Close()
	if l.open != 8 || len(l.held) != 1 {
		t.Errorf("%d connections counted, of %d visitors", l.open, len(l.held))
	}
	close(v.next)
	if _, err := l.Accept(); err == nil {
		t.Error("the end of the listener is not said")
	}
}

func TestPagesAtTheSameTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var (
			mu       sync.Mutex
			now, top int
			answers  = map[string]map[int]int{"alice": {}, "bob": {}}
			all      sync.WaitGroup
		)
		slow := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			mu.Lock()
			now++
			top = max(top, now)
			mu.Unlock()
			time.Sleep(2 * time.Second)
			mu.Lock()
			now--
			mu.Unlock()
		})
		refuse := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
		h := Handler(slow, refuse, 4, 6, func(r *http.Request) string { return r.Header.Get("Name") })
		ask := func(name string, times int) {
			for range times {
				all.Go(func() {
					r := httptest.NewRequest("GET", "/", nil)
					r.Header.Set("Name", name)
					w := httptest.NewRecorder()
					h.ServeHTTP(w, r)
					mu.Lock()
					answers[name][w.Code]++
					mu.Unlock()
				})
			}
			synctest.Wait()
		}
		ask("alice", 50) // six are taken, four at once
		ask("bob", 2)
		all.Wait()
		if top != 4 || answers["alice"][200] != 6 || answers["alice"][503] != 44 || answers["bob"][200] != 2 {
			t.Errorf("%d at once, %v", top, answers)
		}
		ask("alice", 6) // all the places are free again
		all.Wait()
		if answers["alice"][200] != 12 {
			t.Errorf("places are lost: %v", answers)
		}
		// Nobody waits for ever.
		begin := time.Now()
		h = Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(time.Minute) }), refuse, 1, 6, func(*http.Request) string { return "" })
		ask("bob", 2)
		time.Sleep(patience + time.Second)
		synctest.Wait()
		mu.Lock()
		if answers["bob"][503] != 1 {
			t.Errorf("after %s: %v", time.Since(begin), answers)
		}
		mu.Unlock()
		all.Wait()
	})
}

func TestJSON(t *testing.T) {
	for _, c := range []struct {
		text            string
		objects, values int
	}{
		{`{}`, 1, 1},
		{`{"a":1,"b":2}`, 1, 2},
		{`[[],[],[]]`, 0, 6},
		{`["a,b","{[,","\",{"]`, 0, 3}, // what is between quotes does not count
		{`["\\",["x"]]`, 0, 3},
		{`"\`, 0, 0},
	} {
		if !JSON([]byte(c.text), c.objects, c.values) {
			t.Errorf("%s is refused", c.text)
		}
		if c.objects > 0 && JSON([]byte(c.text), c.objects-1, c.values) || c.values > 0 && JSON([]byte(c.text), c.objects, c.values-1) {
			t.Errorf("%s has less than it holds", c.text)
		}
	}
	if JSON([]byte("["+strings.Repeat("[],", 1000)+"[]]"), 10, 1000) {
		t.Error("a thousand empty lists are accepted")
	}
}
