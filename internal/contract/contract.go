// Package contract defines the versioned document that every module produces
// and that the web interface displays.
//
// The interface knows nothing about DHCP, VPN or any other service: it only
// knows this package. Adding a service therefore never requires changing the
// interface. See docs/contract.md for the prose description.
package contract

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"
)

// Version identifies the contract. It changes only when an older interface
// could misread a newer document.
const Version = "faraman/1"

// Limits protect the interface from a faulty or hostile agent. The first three
// are those of a whole answer, and hold about 60,000 DHCP leases.
const (
	MaxBytes     = 16 << 20
	MaxObjects   = 50_000
	MaxValues    = 1_000_000
	MaxDocuments = 64
	MaxViews     = 32
	MaxColumns   = 32
	MaxRows      = 200_000
	MaxCellBytes = 16 << 10
	// MaxNameBytes is for titles, labels and names, which pages repeat.
	MaxNameBytes = 512
	MaxMessages  = 256
	MaxStates    = 64
	// MaxCards is how many network cards one row can have.
	MaxCards = 64
)

// Text is a label in one or more languages, keyed by language code.
// English is mandatory and is the fallback.
type Text map[string]string

// In returns the label in the wanted language, and the language actually used.
func (t Text) In(lang string) (value, used string) {
	if v := t[lang]; v != "" {
		return v, lang
	}
	return t["en"], "en"
}

// Status says how far a document can be trusted.
type Status string

const (
	// StatusOK means everything was read.
	StatusOK Status = "ok"
	// StatusPartial means that something is missing, or may be out of date.
	StatusPartial Status = "partial"
	// StatusUnavailable means the source could not be read.
	StatusUnavailable Status = "unavailable"
	// StatusUnsupported means the source was read but its format is unknown.
	StatusUnsupported Status = "unsupported"
)

// Service identifies the software a module reads. Version stays empty when
// the source does not state it: a module never infers it.
type Service struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Format  string `json:"format,omitempty"`
}

// Document is what a module returns each time it is read.
type Document struct {
	Contract string  `json:"contract"`
	ID       string  `json:"id"`
	Module   string  `json:"module"`
	Title    Text    `json:"title"`
	Service  Service `json:"service"`
	// ReadAt is when the module read its source.
	ReadAt time.Time `json:"read_at"`
	// DataAt is when the service last wrote or gave the data, if known.
	DataAt   *time.Time `json:"data_at,omitempty"`
	Status   Status     `json:"status"`
	Messages []Text     `json:"messages,omitempty"`
	Views    []View     `json:"views,omitempty"`
}

// Envelope is the answer of an agent.
type Envelope struct {
	Contract string `json:"contract"`
	Agent    string `json:"agent"`
	// Version is that of the program of the agent.
	Version   string     `json:"version,omitempty"`
	Documents []Document `json:"documents"`
}

// Kind is the way a view is laid out.
type Kind string

const (
	// KindTable is a table with one row per item.
	KindTable Kind = "table"
	// KindFacts is a single row shown as a list of labels and values.
	KindFacts Kind = "facts"
)

// View is one screen of data.
type View struct {
	ID      string     `json:"id"`
	Title   Text       `json:"title"`
	Kind    Kind       `json:"kind"`
	Note    Text       `json:"note,omitempty"`
	Columns []Column   `json:"columns"`
	Rows    [][]string `json:"rows"`
	// Device is nil when the rows are not about devices of the network.
	Device *Device `json:"device,omitempty"`
}

// Device ties the rows of a view to the devices of the network, so that the
// interface can show together what several services know of the same one. Only
// the address of a network card identifies a device. A column of the type mac
// gives it, and MACs when there is none. The other fields are names of columns.
type Device struct {
	// MACs are, for each row, the addresses of the cards of its device. A row
	// whose cards are not known has an empty list.
	MACs [][]string `json:"macs,omitempty"`
	// Name is the column of the name of the device. Two devices can have the
	// same one: it never ties a row to a device for certain.
	Name string `json:"name,omitempty"`
	// Holds says which rows prove that their device has an IP address.
	Holds *Holds `json:"holds,omitempty"`
	// Uses says which address a row is about, when the service knows nothing
	// else of the device.
	Uses *Uses `json:"uses,omitempty"`
	// Brief are the columns worth reading next to those of other services, in
	// this order. Without it, all of them are.
	Brief []string `json:"brief,omitempty"`
}

// Holds is for a service that gives the IP addresses. A device has the one of
// the column Address while the column State is one of While.
type Holds struct {
	Address string   `json:"address"`
	State   string   `json:"state"`
	While   []string `json:"while"`
	// Since is the column of the time from which it is certain: before it,
	// another device may have had the address.
	Since string `json:"since"`
}

// Uses is for a service that only sees IP addresses. Last is the column of the
// time at which it last saw the one of the column Address.
type Uses struct {
	Address string `json:"address"`
	Last    string `json:"last"`
}

// Type tells the interface how to check, sort and format the cells of a column.
// An empty cell means that there is no value, or that it is not known.
type Type string

const (
	TypeText     Type = "text"
	TypeIP       Type = "ip"
	TypeMAC      Type = "mac"
	TypeTime     Type = "time"     // RFC 3339
	TypeDuration Type = "duration" // whole seconds
	TypeBytes    Type = "bytes"    // whole bytes
	TypeNumber   Type = "number"   // whole number that counts or measures; an identifier is a text
	TypePercent  Type = "percent"  // whole number from 0 to 100
	TypeState    Type = "state"    // key of Column.States
)

// Column describes one column. The first column names the row.
type Column struct {
	ID    string `json:"id"`
	Title Text   `json:"title"`
	Type  Type   `json:"type"`
	// Search makes the cells of this column findable by the global search.
	Search bool             `json:"search,omitempty"`
	States map[string]State `json:"states,omitempty"`
}

// State is one possible value of a state column.
type State struct {
	Label Text `json:"label"`
	Tone  Tone `json:"tone"`
}

// Tone selects the icon and colour of a state. The label always says the same
// thing in words.
type Tone string

const (
	ToneGood    Tone = "good"
	ToneWarning Tone = "warning"
	ToneBad     Tone = "bad"
	ToneNeutral Tone = "neutral"
)

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	macPattern     = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){0,19}$`)
	versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,62}$`)
)

// ValidID reports whether s can be used as an identifier in a URL.
func ValidID(s string) bool { return idPattern.MatchString(s) }

// ValidVersion reports whether s can be the version of an agent: a number like
// 1.2.3, or the name of a build between two versions, like dev-0a1b2c3.
func ValidVersion(s string) bool { return versionPattern.MatchString(s) }

// ValidMAC reports whether s is a hardware address as the contract writes it.
func ValidMAC(s string) bool { return macPattern.MatchString(s) }

// Validate checks a document completely. The interface refuses to display a
// document that does not pass, rather than showing doubtful data.
func (d *Document) Validate() error {
	if d.Contract != Version {
		return fmt.Errorf("contract %q is not supported", d.Contract)
	}
	if !ValidID(d.ID) {
		return fmt.Errorf("invalid document id %q", d.ID)
	}
	if err := d.Title.validate(MaxNameBytes); err != nil {
		return fmt.Errorf("document %s: title: %w", d.ID, err)
	}
	for _, s := range []string{d.Module, d.Service.Name, d.Service.Version, d.Service.Format} {
		if !valid(s, MaxNameBytes) {
			return fmt.Errorf("document %s: invalid name of the module or of the service", d.ID)
		}
	}
	switch d.Status {
	case StatusOK, StatusPartial, StatusUnavailable, StatusUnsupported:
	default:
		return fmt.Errorf("document %s: unknown status %q", d.ID, d.Status)
	}
	if d.ReadAt.IsZero() {
		return fmt.Errorf("document %s: read_at is missing", d.ID)
	}
	if len(d.Messages) > MaxMessages {
		return fmt.Errorf("document %s: too many messages", d.ID)
	}
	for _, m := range d.Messages {
		if err := m.validate(MaxCellBytes); err != nil {
			return fmt.Errorf("document %s: message: %w", d.ID, err)
		}
	}
	if len(d.Views) > MaxViews {
		return fmt.Errorf("document %s: too many views", d.ID)
	}
	seen := map[string]bool{}
	for i := range d.Views {
		v := &d.Views[i]
		if seen[v.ID] {
			return fmt.Errorf("document %s: duplicate view %q", d.ID, v.ID)
		}
		seen[v.ID] = true
		if err := v.validate(); err != nil {
			return fmt.Errorf("document %s: view %s: %w", d.ID, v.ID, err)
		}
	}
	return nil
}

func (t Text) validate(most int) error {
	if t["en"] == "" {
		return fmt.Errorf("english text is missing")
	}
	for _, s := range t {
		if !valid(s, most) {
			return fmt.Errorf("invalid text")
		}
	}
	return nil
}

func valid(s string, most int) bool { return len(s) <= most && utf8.ValidString(s) }

func (v *View) validate() error {
	if !ValidID(v.ID) {
		return fmt.Errorf("invalid id")
	}
	if err := v.Title.validate(MaxNameBytes); err != nil {
		return err
	}
	if len(v.Note) > 0 {
		if err := v.Note.validate(MaxCellBytes); err != nil {
			return err
		}
	}
	if len(v.Columns) == 0 || len(v.Columns) > MaxColumns {
		return fmt.Errorf("%d columns", len(v.Columns))
	}
	switch v.Kind {
	case KindTable:
	case KindFacts:
		if len(v.Rows) != 1 {
			return fmt.Errorf("a facts view needs exactly one row")
		}
	default:
		return fmt.Errorf("unknown kind %q", v.Kind)
	}
	if len(v.Rows) > MaxRows {
		return fmt.Errorf("too many rows")
	}
	seen := map[string]bool{}
	for _, c := range v.Columns {
		if !ValidID(c.ID) || seen[c.ID] {
			return fmt.Errorf("invalid or duplicate column %q", c.ID)
		}
		seen[c.ID] = true
		if err := c.Title.validate(MaxNameBytes); err != nil {
			return fmt.Errorf("column %s: %w", c.ID, err)
		}
		if len(c.States) > MaxStates {
			return fmt.Errorf("column %s: too many states", c.ID)
		}
		for key, s := range c.States {
			if err := s.Label.validate(MaxNameBytes); err != nil {
				return fmt.Errorf("column %s: state %s: %w", c.ID, key, err)
			}
			switch s.Tone {
			case ToneGood, ToneWarning, ToneBad, ToneNeutral:
			default:
				return fmt.Errorf("column %s: state %s: unknown tone %q", c.ID, key, s.Tone)
			}
		}
	}
	for n, row := range v.Rows {
		if len(row) != len(v.Columns) {
			return fmt.Errorf("row %d has %d cells for %d columns", n, len(row), len(v.Columns))
		}
		for i := range row {
			if err := v.Columns[i].check(row[i]); err != nil {
				return fmt.Errorf("row %d, column %s: %w", n, v.Columns[i].ID, err)
			}
		}
	}
	if v.Device != nil {
		if err := v.Device.validate(v); err != nil {
			return fmt.Errorf("device: %w", err)
		}
	}
	return nil
}

// Find returns the position of a column, or -1.
func (v *View) Find(id string) int {
	return slices.IndexFunc(v.Columns, func(c Column) bool { return c.ID == id })
}

func (d *Device) validate(v *View) error {
	column := func(id string, types ...Type) error {
		if i := v.Find(id); i < 0 || len(types) > 0 && !slices.Contains(types, v.Columns[i].Type) {
			return fmt.Errorf("column %q is missing, or of the wrong type", id)
		}
		return nil
	}
	if d.Name != "" {
		if err := column(d.Name, TypeText); err != nil {
			return err
		}
	}
	if h := d.Holds; h != nil {
		if err := errors.Join(column(h.Address, TypeIP), column(h.State, TypeState), column(h.Since, TypeTime)); err != nil {
			return err
		}
		states := v.Columns[v.Find(h.State)].States
		for _, key := range h.While {
			if _, ok := states[key]; !ok {
				return fmt.Errorf("undeclared state %q", key)
			}
		}
	}
	if u := d.Uses; u != nil {
		if err := errors.Join(column(u.Address, TypeIP), column(u.Last, TypeTime)); err != nil {
			return err
		}
	}
	for i, id := range d.Brief {
		if err := column(id); err != nil {
			return err
		}
		if slices.Contains(d.Brief[:i], id) {
			return fmt.Errorf("column %q is there twice", id)
		}
	}
	if d.MACs != nil && len(d.MACs) != len(v.Rows) {
		return fmt.Errorf("the cards of %d rows are given, for %d", len(d.MACs), len(v.Rows))
	}
	for n, all := range d.MACs {
		if len(all) > MaxCards {
			return fmt.Errorf("row %d has too many cards", n)
		}
		for _, mac := range all {
			if !ValidMAC(mac) {
				return fmt.Errorf("row %d: invalid hardware address", n)
			}
		}
	}
	return nil
}

func (c *Column) check(s string) error {
	if s == "" {
		return nil
	}
	if !valid(s, MaxCellBytes) {
		return fmt.Errorf("invalid text")
	}
	switch c.Type {
	case TypeText:
		return nil
	case TypeIP:
		_, err := netip.ParseAddr(s)
		return err
	case TypeMAC:
		if !macPattern.MatchString(s) {
			return fmt.Errorf("invalid hardware address")
		}
	case TypeTime:
		_, err := time.Parse(time.RFC3339, s)
		return err
	case TypeDuration, TypeBytes, TypeNumber:
		_, err := strconv.ParseUint(s, 10, 64)
		return err
	case TypePercent:
		n, err := strconv.ParseUint(s, 10, 64)
		if err == nil && n > 100 {
			err = fmt.Errorf("percentage above 100")
		}
		return err
	case TypeState:
		if _, ok := c.States[s]; !ok {
			return fmt.Errorf("undeclared state %q", s)
		}
	default:
		return fmt.Errorf("unknown type %q", c.Type)
	}
	return nil
}
