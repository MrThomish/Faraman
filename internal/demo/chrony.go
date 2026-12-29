package demo

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/module/chrony"
)

// chrony prepares the module of a time server that the made-up devices use.
func (d *Demo) chrony() (*module.Runner, error) {
	m, err := chrony.NewFor(chrony.System{
		Now: time.Now,
		Run: func(_ context.Context, name string, args ...string) ([]byte, int, error) {
			question := strings.Join(args, " ")
			switch {
			case question == "--version":
				return []byte("chronyc (chrony) version 4.6.1 (+READLINE +SECHASH +IPV6 -DEBUG)\n"), 0, nil
			case strings.HasSuffix(question, " tracking"):
				return fmt.Appendf(nil, "CB00710B,203.0.113.11,3,%d.5,0.000184,-0.000127,0.000236,-9.171,0.004,0.061,0.009412,0.001180,1032.6,Normal\n",
					time.Now().Add(-9*time.Minute).Unix()), 0, nil
			case strings.HasSuffix(question, " sources -a"):
				return []byte("^,*,203.0.113.11,2,10,377,540,0.000311,0.000184,0.006021\n" +
					"^,+,203.0.113.12,2,10,377,212,-0.000497,-0.000624,0.008830\n" +
					"^,-,198.51.100.123,3,10,373,1571,0.002741,0.002615,0.031407\n" +
					"^,?,ID#0000000004,0,10,0,4294967295,0,0,0\n"), 0, nil
			case strings.Contains(question, " sourcename "):
				return []byte("time1.example.org\ntime2.example.org\nntp.example.net\ntime.old.example\n"), 0, nil
			}
			return nil, 0, os.ErrNotExist
		},
		Socket: func(context.Context, string) ([]byte, error) {
			d.mu.Lock()
			defer d.mu.Unlock()
			var b strings.Builder
			for i := range d.world.devices[:min(len(d.world.devices), 24)] {
				if i%3 != 1 { // not every device asks the time of this server
					fmt.Fprintf(&b, "%s,%d,0,%d,127,%d,0,0,127,4294967295\n", d.world.devices[i].ip, 900-31*i, 6+i%5, (i*397+7)%(64<<(i%5)))
				}
			}
			b.WriteString("3,0,0,0,1\n")
			return []byte(b.String()), nil
		},
	}, []byte(`{"clients_socket": "/run/faraman-chrony.sock"}`))
	if err != nil {
		return nil, err
	}
	return &module.Runner{ID: "time", Type: "chrony", Module: m, Timeout: 5 * time.Second}, nil
}
