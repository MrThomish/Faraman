package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSources(t *testing.T) {
	const (
		agents = `"agent_tls": {"ca": "a", "cert": "b", "key": "c"},`
		pve    = `{"id": "pve", "module": "proxmox", "settings": {"url": "https://192.0.2.30:8006", "token_file": "t"}}`
		vpn    = `{"id": "vpn", "url": "https://192.0.2.20:9443"}`
	)
	for name, c := range map[string]struct{ tls, sources, want string }{
		"module alone":            {"", pve, ""},
		"both":                    {agents, pve + "," + vpn, ""},
		"agent without its files": {"", vpn, "agent_tls"},
		"url and module":          {"", `{"id": "x", "url": "https://a", "module": "proxmox"}`, "together"},
		"neither":                 {agents, `{"id": "x"}`, "url must look like"},
		"settings alone":          {agents, `{"id": "x", "url": "https://a", "settings": {}}`, "need a module"},
		"unknown module":          {"", `{"id": "x", "module": "y"}`, "unknown type"},
		"wrong settings":          {"", `{"id": "x", "module": "proxmox", "settings": {"password": "z"}}`, "unknown field"},
		"same id":                 {"", pve + "," + pve, "duplicate"},
	} {
		path := filepath.Join(t.TempDir(), "planier.json")
		content := `{"cert": "c", "key": "k", "users_file": "u", ` + c.tls + ` "sources": [` + c.sources + `]}`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadInterface(path)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
