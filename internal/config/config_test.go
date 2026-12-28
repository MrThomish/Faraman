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

// Access must be recoverable while another part of the configuration is wrong.
func TestLoadAccounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "planier.json")
	for content, want := range map[string][3]string{
		`{"users_file": "u", "users_key": "k", "sources": [{"id": "broken"}]}`: {"u", "k", ""},
		`{"users_file": "u"}`: {"u", "", ""},
		`{"users_key": "k"}`:  {"", "", "users_file is required"},
		`{"user_file": "u"}`:  {"", "", "unknown field"},
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		file, key, err := LoadAccounts(path)
		if file != want[0] || key != want[1] || (err == nil) != (want[2] == "") || err != nil && !strings.Contains(err.Error(), want[2]) {
			t.Errorf("%s: %q, %q, %v", content, file, key, err)
		}
	}
}

func TestPrivacy(t *testing.T) {
	for name, c := range map[string]struct{ privacy, want string }{
		"minimum": {`{"controller": "Example", "contact": "privacy@example.org"}`, ""},
		"everything": {`{"controller": "Example", "contact": "c", "dpo": "d", "legal_basis": "legitimate-interests",
			"log_days": 180, "authority": "a", "notice_url": "https://example.org/notice"}`, ""},
		"empty":         {`{}`, "controller and contact"},
		"no contact":    {`{"controller": "Example"}`, "controller and contact"},
		"unknown basis": {`{"controller": "Example", "contact": "c", "legal_basis": "habit"}`, "legitimate-interests"},
		"negative time": {`{"controller": "Example", "contact": "c", "log_days": -1}`, "negative"},
		"unsafe notice": {`{"controller": "Example", "contact": "c", "notice_url": "javascript:alert(1)"}`, "notice_url"},
		"unknown field": {`{"controller": "Example", "contact": "c", "phone": "p"}`, "unknown field"},
	} {
		path := filepath.Join(t.TempDir(), "planier.json")
		content := `{"cert": "c", "key": "k", "users_file": "u", "privacy": ` + c.privacy + `,
			"sources": [{"id": "pve", "module": "proxmox", "settings": {"url": "https://192.0.2.30:8006", "token_file": "t"}}]}`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := LoadInterface(path)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMail(t *testing.T) {
	const key = `"users_key": "k",`
	for name, c := range map[string]struct{ key, mail, want string }{
		"minimum":        {key, `{"host": "smtp.example.org", "from": "planier@example.org", "url": "https://planier.example.org:8443/"}`, ""},
		"no key":         {"", `{"host": "smtp.example.org", "from": "planier@example.org", "url": "https://planier.example.org"}`, "users_key"},
		"no address":     {key, `{"host": "smtp.example.org", "from": "planier@example.org"}`, "url"},
		"without HTTPS":  {key, `{"host": "smtp.example.org", "from": "planier@example.org", "url": "http://planier.example.org"}`, "url"},
		"with a path":    {key, `{"host": "smtp.example.org", "from": "planier@example.org", "url": "https://planier.example.org/x"}`, "url"},
		"no host":        {key, `{"from": "planier@example.org", "url": "https://planier.example.org"}`, "host"},
		"password there": {key, `{"host": "h", "from": "planier@example.org", "url": "https://planier.example.org", "password": "p"}`, "unknown field"},
	} {
		path := filepath.Join(t.TempDir(), "planier.json")
		content := `{"cert": "c", "key": "k", "users_file": "u", ` + c.key + ` "support": "s", "mail": ` + c.mail + `,
			"sources": [{"id": "pve", "module": "proxmox", "settings": {"url": "https://192.0.2.30:8006", "token_file": "t"}}]}`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		i, err := LoadInterface(path)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v", name, err)
		}
		if err == nil && (i.Mail.URL != "https://planier.example.org:8443" || i.Mail.Port != 587) {
			t.Errorf("%s: %+v", name, i.Mail)
		}
	}
}
