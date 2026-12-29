package demo

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/module/wireguard"
)

// tunnel is a made-up peer of WireGuard. ago is the age of its last session.
type tunnel struct {
	name, endpoint, allowed string
	ago                     time.Duration
	received, sent          uint64
}

var tunnels = []tunnel{
	{"laptop-bob", "203.0.113.61:51820", "198.18.210.2/32", 47 * time.Second, 31_800_412, 402_118_990},
	{"phone-alice", "198.51.100.204:38122", "198.18.210.3/32", 26 * time.Minute, 2_911_020, 18_440_731},
	{"holiday-home", "203.0.113.140:51820", "198.18.210.4/32 198.18.70.0/24", 95 * time.Second, 1_204_889_310, 288_015_422},
	{"", "(none)", "198.18.210.5/32", 0, 0, 0},
}

// fakeKey looks like a public key. No private key belongs to it.
func fakeKey(of string) string {
	sum := sha256.Sum256([]byte("made up for the demonstration: " + of))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// wireguard prepares the module that reads the made-up tunnels.
func (d *Demo) wireguard() (*module.Runner, error) {
	names := map[string]string{}
	for _, t := range tunnels {
		if t.name != "" {
			names[fakeKey(t.name)] = t.name
		}
	}
	settings, err := json.Marshal(map[string]any{"names": names})
	if err != nil {
		return nil, err
	}
	m, err := wireguard.NewFor(wireguard.System{Now: time.Now, Socket: func(context.Context, string) ([]byte, error) {
		var endpoints, allowed, handshakes, transfer strings.Builder
		for _, t := range tunnels {
			var last int64
			if t.ago > 0 {
				last = time.Now().Add(-t.ago).Unix()
			}
			key := fakeKey(t.name)
			fmt.Fprintf(&endpoints, "wg0\t%s\t%s\n", key, t.endpoint)
			fmt.Fprintf(&allowed, "wg0\t%s\t%s\n", key, t.allowed)
			fmt.Fprintf(&handshakes, "wg0\t%s\t%d\n", key, last)
			fmt.Fprintf(&transfer, "wg0\t%s\t%d\t%d\n", key, t.received, t.sent)
		}
		return fmt.Appendf(nil, "[version]\nwireguard-tools v1.0.20250521 - https://git.zx2c4.com/wireguard-tools/\n[interfaces]\nwg0\n"+
			"[public-key]\nwg0\t%s\n[listen-port]\nwg0\t51820\n[endpoints]\n%s[allowed-ips]\n%s[latest-handshakes]\n%s[transfer]\n%s[end]\n",
			fakeKey("wg0"), endpoints.String(), allowed.String(), handshakes.String(), transfer.String()), nil
	}}, settings)
	if err != nil {
		return nil, err
	}
	return &module.Runner{ID: "wireguard", Type: "wireguard", Module: m, Timeout: 5 * time.Second}, nil
}
