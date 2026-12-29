// Package config reads the two configuration files of Faraman: one for the
// interface, one for an agent. Both are JSON with comments.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	// Time zones are built in, for systems that do not ship them.
	_ "time/tzdata"

	"github.com/MrThomish/faraman/internal/contract"
	"github.com/MrThomish/faraman/internal/jsonc"
	"github.com/MrThomish/faraman/internal/mail"
	"github.com/MrThomish/faraman/internal/module"
	"github.com/MrThomish/faraman/internal/modules"
)

// Duration is written "30s" or "5m" in the files.
type Duration time.Duration

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err == nil && v <= 0 {
		err = errors.New("the duration must be positive")
	}
	*d = Duration(v)
	return err
}

// TLS holds the files used on one side of a mutually authenticated link.
type TLS struct {
	CA   string `json:"ca"`
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

func (t TLS) check(section string) error {
	if t.CA == "" || t.Cert == "" || t.Key == "" {
		return fmt.Errorf("%s: ca, cert and key are required", section)
	}
	return nil
}

// Agent is the configuration of "faraman agent".
type Agent struct {
	Name   string `json:"name"`
	Listen string `json:"listen"`
	TLS    TLS    `json:"tls"`
	// ClientName is the name that the certificate of the interface must hold.
	ClientName string           `json:"client_name"`
	Modules    []AgentModule    `json:"modules"`
	Runners    []*module.Runner `json:"-"`
}

// AgentModule declares one service to read.
type AgentModule struct {
	ID       string          `json:"id"`
	Type     string          `json:"type"`
	Settings json.RawMessage `json:"settings"`
}

// Interface is the configuration of "faraman serve".
type Interface struct {
	Listen    string `json:"listen"`
	Cert      string `json:"cert"`
	Key       string `json:"key"`
	UsersFile string `json:"users_file"`
	// UsersKey is the file of the key that encrypts part of UsersFile. The
	// interface can only change accounts when it is given.
	UsersKey string `json:"users_key"`
	Timezone string `json:"timezone"`
	// Refresh is the time between two readings of the agents.
	Refresh  Duration `json:"refresh"`
	AgentTLS TLS      `json:"agent_tls"`
	Sources  []Source `json:"sources"`
	// Mail lets people replace a forgotten password or a lost second factor.
	Mail *Mail `json:"mail"`
	// Support is whom to ask when signing in is impossible.
	Support string   `json:"support"`
	Privacy *Privacy `json:"privacy"`

	Location *time.Location `json:"-"`
}

// Mail is the mail server, and the address of Faraman to write in messages.
type Mail struct {
	mail.Server
	URL string `json:"url"`
}

func (m *Mail) check() error {
	u, err := url.Parse(m.URL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return errors.New("url must be the address of Faraman, like https://faraman.example.org:8443")
	}
	m.URL = strings.TrimSuffix(m.URL, "/")
	return m.Check()
}

// Privacy is what the page "Your data" says about this installation. It is
// optional: private use at home often needs none of it.
type Privacy struct {
	// Controller is the person or organisation responsible for the data.
	Controller string `json:"controller"`
	Contact    string `json:"contact"`
	DPO        string `json:"dpo"`
	LegalBasis string `json:"legal_basis"`
	// LogDays is how long the log is kept. Faraman does not delete it itself.
	LogDays   int    `json:"log_days"`
	Authority string `json:"authority"`
	NoticeURL string `json:"notice_url"`
}

// legalBases are those of article 6 of the GDPR that can fit, in its order.
var legalBases = []string{"consent", "contract", "legal-obligation", "public-task", "legitimate-interests"}

func (p *Privacy) check() error {
	if p.Controller == "" || p.Contact == "" {
		return errors.New("privacy: controller and contact are required in this section")
	}
	if p.LegalBasis != "" && !slices.Contains(legalBases, p.LegalBasis) {
		return fmt.Errorf("privacy: legal_basis must be one of %s", strings.Join(legalBases, ", "))
	}
	if p.LogDays < 0 {
		return errors.New("privacy: log_days cannot be negative")
	}
	if p.NoticeURL != "" {
		if u, err := url.Parse(p.NoticeURL); err != nil || u.Scheme != "https" || u.Host == "" {
			return errors.New("privacy: notice_url must look like https://host/page")
		}
	}
	return nil
}

// Source is an agent to read, or a module run by the interface itself for a
// service that is read over the network.
type Source struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is the address of an agent.
	URL string `json:"url"`
	// Module and Settings replace URL when there is no agent.
	Module   string          `json:"module"`
	Settings json.RawMessage `json:"settings"`

	Runners []*module.Runner `json:"-"`
}

func read(path string, into any) error {
	raw, err := os.ReadFile(path) // #nosec G304 -- path given by the administrator
	if err != nil {
		return err
	}
	clean, err := jsonc.Strip(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	d := json.NewDecoder(bytes.NewReader(clean))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return fmt.Errorf("%s, line %d: %w", path, 1+bytes.Count(clean[:syntax.Offset], []byte("\n")), err)
		}
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// LoadAgent reads and checks the configuration of an agent.
func LoadAgent(path string) (*Agent, error) {
	c := &Agent{Listen: ":9443", ClientName: "faraman-interface"}
	if err := read(path, c); err != nil {
		return nil, err
	}
	if c.Name == "" {
		return nil, errors.New("name is required")
	}
	if err := c.TLS.check("tls"); err != nil {
		return nil, err
	}
	var err error
	c.Runners, err = BuildModules(c.Modules)
	return c, err
}

// BuildModules creates the declared modules.
func BuildModules(list []AgentModule) ([]*module.Runner, error) {
	if len(list) == 0 {
		return nil, errors.New("modules: at least one module is required")
	}
	var runners []*module.Runner
	seen := map[string]bool{}
	for _, m := range list {
		if !contract.ValidID(m.ID) || seen[m.ID] {
			return nil, fmt.Errorf("modules: invalid or duplicate id %q (lower case letters, digits and hyphens)", m.ID)
		}
		seen[m.ID] = true
		factory, ok := modules.Builtin[m.Type]
		if !ok {
			return nil, fmt.Errorf("module %s: unknown type %q", m.ID, m.Type)
		}
		mod, err := factory(m.Settings)
		if err != nil {
			return nil, fmt.Errorf("module %s: %w", m.ID, err)
		}
		runners = append(runners, &module.Runner{
			ID: m.ID, Type: m.Type, Module: mod,
			Timeout: 5 * time.Second, MinInterval: 2 * time.Second,
		})
	}
	return runners, nil
}

// LoadAccounts returns where the accounts are kept. The rest of the
// configuration is not checked, so that access can be given back while
// something else is broken.
func LoadAccounts(path string) (file, key string, err error) {
	c := &Interface{}
	if err := read(path, c); err != nil {
		return "", "", err
	}
	if c.UsersFile == "" {
		return "", "", errors.New("users_file is required")
	}
	return c.UsersFile, c.UsersKey, nil
}

// LoadInterface reads and checks the configuration of the interface.
func LoadInterface(path string) (*Interface, error) {
	c := &Interface{Listen: ":8443", Timezone: "UTC", Refresh: Duration(30 * time.Second)}
	if err := read(path, c); err != nil {
		return nil, err
	}
	if c.Cert == "" || c.Key == "" {
		return nil, errors.New("cert and key are required: the interface is only served over HTTPS")
	}
	if c.UsersFile == "" {
		return nil, errors.New("users_file is required")
	}
	var err error
	if c.Location, err = time.LoadLocation(c.Timezone); err != nil {
		return nil, fmt.Errorf("timezone: %w", err)
	}
	if time.Duration(c.Refresh) < 5*time.Second {
		return nil, errors.New("refresh: the minimum is 5s")
	}
	if c.Mail != nil {
		if err := c.Mail.check(); err != nil {
			return nil, fmt.Errorf("mail: %w", err)
		}
		if c.UsersKey == "" {
			return nil, errors.New("mail: users_key is needed too, because the interface must change accounts")
		}
	}
	if c.Privacy != nil {
		if err := c.Privacy.check(); err != nil {
			return nil, err
		}
	}
	if len(c.Sources) == 0 {
		return nil, errors.New("sources: at least one source is required")
	}
	seen := map[string]bool{}
	for i := range c.Sources {
		s := &c.Sources[i]
		if !contract.ValidID(s.ID) || seen[s.ID] {
			return nil, fmt.Errorf("sources: invalid or duplicate id %q (lower case letters, digits and hyphens)", s.ID)
		}
		seen[s.ID] = true
		if s.Name == "" {
			s.Name = s.ID
		}
		if s.Module != "" {
			if s.URL != "" {
				return nil, fmt.Errorf("source %s: url and module cannot be used together", s.ID)
			}
			if s.Runners, err = BuildModules([]AgentModule{{ID: s.ID, Type: s.Module, Settings: s.Settings}}); err != nil {
				return nil, fmt.Errorf("source: %w", err)
			}
			continue
		}
		if len(s.Settings) > 0 {
			return nil, fmt.Errorf("source %s: settings need a module", s.ID)
		}
		if err := c.AgentTLS.check("agent_tls"); err != nil {
			return nil, err
		}
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" && u.Path != "/" {
			return nil, fmt.Errorf("source %s: url must look like https://host:9443", s.ID)
		}
	}
	return c, nil
}
