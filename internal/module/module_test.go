package module

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MrThomish/faraman/internal/contract"
)

type counted struct {
	times, takes atomic.Int64
}

func (c *counted) Read(context.Context) contract.Document {
	c.times.Add(1)
	time.Sleep(time.Duration(c.takes.Load()))
	return contract.Document{Title: contract.Text{"en": "Test"}, Status: contract.StatusOK, ReadAt: time.Now()}
}

// However many ask, a service is read once at a time, and not more often than
// allowed. One that takes too long does not hold those who ask.
func TestServicesAreNotReadTwice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &counted{}
		m.takes.Store(int64(time.Second))
		r := &Runner{ID: "m", Type: "m", Module: m, Timeout: 2 * time.Second, MinInterval: 10 * time.Second}
		for range 20 {
			go func() {
				if d := r.Document(t.Context()); d.Status != contract.StatusOK {
					t.Errorf("status %s", d.Status)
				}
			}()
		}
		time.Sleep(5 * time.Second)
		r.Document(t.Context())
		if m.times.Load() != 1 {
			t.Errorf("read %d times", m.times.Load())
		}
		time.Sleep(10 * time.Second)
		r.Document(t.Context())
		if m.times.Load() != 2 {
			t.Errorf("read %d times after the interval", m.times.Load())
		}
		m.takes.Store(int64(time.Minute))
		time.Sleep(10 * time.Second)
		for range 3 {
			begin := time.Now()
			if d := r.Document(t.Context()); d.Status != contract.StatusUnavailable || time.Since(begin) != r.Timeout {
				t.Errorf("status %s after %s", d.Status, time.Since(begin))
			}
		}
		if m.times.Load() != 3 {
			t.Errorf("read %d times while the service does not answer", m.times.Load())
		}
		time.Sleep(time.Minute)
	})
}
