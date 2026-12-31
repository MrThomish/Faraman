package auth

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const password = "correct horse battery"

type fixture struct {
	*Auth
	t       *testing.T
	path    string
	key     *Key
	secrets map[string]string
	clock   time.Time
}

// setup makes three accounts: the built-in administrator, another one, and
// bob, who sees the DHCP source only.
func setup(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	f := &fixture{t: t, path: filepath.Join(dir, "users.json"), secrets: map[string]string{}, clock: time.Unix(1_800_000_000, 0)}
	if err := CreateKey(filepath.Join(dir, "users.key")); err != nil {
		t.Fatal(err)
	}
	var err error
	if f.key, err = ReadKey(filepath.Join(dir, "users.key")); err != nil {
		t.Fatal(err)
	}
	users := UsersAt(f.path, f.key)
	for _, name := range []string{"admin", "alice", "bob"} {
		f.secrets[name] = NewSecret()
	}
	f.must(users.Install("admin", HashPassword(password), f.secrets["admin"]))
	f.must(users.Change(func(a *Accounts) error {
		a.Groups = []Group{{ID: "net", Name: "Network", Sources: []string{"dhcp"}}}
		a.Users = append(a.Users,
			User{Name: "alice", Role: RoleAdmin, Password: HashPassword(password), TOTP: f.secrets["alice"], Email: "alice@example.org"},
			User{Name: "bob", Role: RoleUser, Groups: []string{"net"}, Password: HashPassword(password), TOTP: f.secrets["bob"]})
		return nil
	}))
	f.Auth = New(users)
	f.now = func() time.Time { return f.clock }
	return f
}

func (f *fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) refused(what string, got, want error) {
	f.t.Helper()
	if !errors.Is(got, want) {
		f.t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// seen is what the form of an account or of a group holds when it is opened.
func (f *fixture) seen(name string) string {
	all, err := f.Accounts()
	f.must(err)
	if u := all.User(name); u != nil {
		return u.Seen()
	}
	return all.Group(name).Seen()
}

func (f *fixture) code(name string) string { c, _ := Code(f.secrets[name], f.clock); return c }

func (f *fixture) later() { f.clock = f.clock.Add(time.Minute) }

// in signs in with a fresh code.
func (f *fixture) in(name string) string {
	f.t.Helper()
	f.later()
	token, why := f.SignIn(name, password, f.code(name), "192.0.2.1", true)
	if why != Accepted {
		f.t.Fatalf("%s is refused: %q", name, why)
	}
	return token
}

func (f *fixture) who(token string) string {
	if v, ok := f.Session(token); ok {
		return v.Name
	}
	return ""
}

func TestTOTPReferenceValues(t *testing.T) {
	// RFC 6238, appendix B, shortened to six digits.
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got, err := Code(secret, time.Unix(unix, 0)); got != want || err != nil {
			t.Errorf("%d: %s, want %s", unix, got, want)
		}
	}
}

func TestSignIn(t *testing.T) {
	f := setup(t)
	for name, try := range map[string][3]string{
		"wrong password":  {"alice", "wrong", f.code("alice")},
		"wrong code":      {"alice", password, "000000"},
		"no code":         {"alice", password, ""},
		"another's code":  {"alice", password, f.code("bob")},
		"unknown account": {"carol", password, f.code("alice")},
	} {
		if _, why := f.SignIn(try[0], try[1], try[2], name, false); why != Wrong {
			t.Errorf("%s: %q", name, why)
		}
	}
	code := f.code("alice")
	token, why := f.SignIn("alice", password, code[:3]+" "+code[3:], "a", false)
	if why != Accepted || f.who(token) != "alice" {
		t.Fatalf("refused: %q", why)
	}
	if _, why := f.SignIn("alice", password, code, "a", false); why != Wrong {
		t.Error("a code was accepted twice")
	}
	if f.who("x"+token) != "" || f.who("") != "" {
		t.Error("an unknown token is accepted")
	}
	f.SignOut(token)
	if f.who(token) != "" {
		t.Error("the session survives sign-out")
	}
}

func TestSessionsEnd(t *testing.T) {
	f := setup(t)
	short, _ := f.SignIn("alice", password, f.code("alice"), "a", false)
	long := f.in("alice")
	if n := len(f.Sessions()); n != 2 {
		t.Errorf("%d sessions listed", n)
	}
	f.clock = f.clock.Add(ShortSession)
	if f.who(short) != "" {
		t.Error("the short session is still open")
	}
	if f.who(long) != "alice" {
		t.Error("the long session is closed")
	}
	f.clock = f.clock.Add(LongSession)
	if len(f.Sessions()) != 0 {
		t.Error("a session that is over is listed")
	}
	if f.who(long) != "" {
		t.Error("the long session never ends")
	}

	first, second := f.in("alice"), f.in("bob")
	list := f.Sessions()
	if len(list) != 2 || list[0].User != "bob" || list[1].Address != "192.0.2.1" {
		t.Fatalf("sessions: %+v", list)
	}
	if user, ok := f.End(list[0].ID); !ok || user != "bob" || f.who(second) != "" || f.who(first) != "alice" {
		t.Error("the wrong session was closed")
	}
}

// What a visitor without an account types must not fill the memory, nor make
// Faraman forget the limits of the others.
func TestVisitorsCannotFillTheMemory(t *testing.T) {
	f := setup(t)
	for range asksPerAccount {
		f.MayAsk("bob", "192.0.2.1")
	}
	for i := range maxTracked + 1 {
		f.MayAsk(fmt.Sprint(strings.Repeat("x", 10_000), i), "192.0.2.99")
	}
	if len(f.asks) > 2*(1+asksPerAddress) {
		t.Errorf("%d requests remembered", len(f.asks))
	}
	if f.MayAsk("bob", "192.0.2.2") {
		t.Error("the limit of an account was forgotten")
	}
	f.SignIn(strings.Repeat("y", 10_000), "wrong", "", "192.0.2.9", false)
	for _, m := range []map[string]*failures{f.asks, f.failures} {
		for k := range m {
			if len(k) > 100 {
				t.Errorf("a name of %d bytes is remembered", len(k))
			}
		}
	}
}

// One machine usually chooses 64 bits of its IPv6 address as it likes.
func TestIPv6AddressesOfOneMachine(t *testing.T) {
	f := setup(t)
	for i := range freeTriesPerAddress {
		f.SignIn(fmt.Sprint("name", i), "wrong", "", fmt.Sprintf("2001:db8:1:2::%x", i+1), false)
	}
	if _, why := f.SignIn("alice", password, f.code("alice"), "2001:db8:1:2:ff::1", false); why != TooMany {
		t.Errorf("from another address of the same machine: %q", why)
	}
	if _, why := f.SignIn("alice", password, f.code("alice"), "2001:db8:1:3::1", false); why != Accepted {
		t.Errorf("from another network: %q", why)
	}
	for i := range asksPerAddress + 1 {
		if ok := f.MayAsk(fmt.Sprint("name", i), fmt.Sprintf("2001:db8:1:2::%x", i+1)); ok != (i < asksPerAddress) {
			t.Errorf("message %d: %v", i+1, ok)
		}
	}
}

// Too many names push out those who tried once, not those who insist.
func TestWhoInsistsIsNotForgotten(t *testing.T) {
	f := setup(t)
	for range freeTriesPerAccount + 1 {
		f.fail(map[string]int{"account admin": freeTriesPerAccount}, f.clock)
	}
	for i := range maxTracked + 100 {
		f.fail(map[string]int{fmt.Sprint("address ", i): freeTriesPerAddress}, f.clock.Add(time.Duration(i)*time.Millisecond))
	}
	if len(f.failures) != maxTracked {
		t.Errorf("%d names remembered", len(f.failures))
	}
	if !f.waiting(map[string]int{"account admin": 0}) {
		t.Error("the account that was attacked has no delay any more")
	}
	if f.failures["address 0"] != nil || f.failures[fmt.Sprint("address ", maxTracked+99)] == nil {
		t.Error("the oldest did not go first")
	}
}

// Each password takes 32 MiB to check: one at a time, and nobody waits behind
// hundreds of tries sent together by someone else.
func TestQueueOfPasswords(t *testing.T) {
	f := setup(t)
	f.hashing <- struct{}{} // nothing moves
	answers := make(chan Failure, 1000)
	try := func(name, address string) {
		_, why := f.SignIn(name, "wrong", "", address, false)
		answers <- why
	}
	waiting := func(want int) {
		t.Helper()
		n := 0
		for begin := time.Now(); time.Since(begin) < 30*time.Second; time.Sleep(time.Millisecond) {
			f.mu.Lock()
			n = f.queue[""]
			f.mu.Unlock()
			if n == want {
				return
			}
		}
		t.Fatalf("%d tries wait, want %d", n, want)
	}
	for i := range 3 * maxQueueEach {
		go try(fmt.Sprint("name", i), "192.0.2.1")
	}
	waiting(maxQueueEach)
	for range 2 * maxQueueEach {
		if why := <-answers; why != TooMany {
			t.Errorf("one try too many: %q", why)
		}
	}
	for i := range 2 * maxQueue {
		go try(fmt.Sprint("other", i), fmt.Sprint("198.51.100.", i))
	}
	waiting(maxQueue)
	<-f.hashing
	waiting(0)
	if len(f.queue) != 0 {
		t.Errorf("%d names left in the queue", len(f.queue))
	}
}

// Nothing about a person stays in memory once it is of no use, even if nobody
// signs in any more.
func TestWhatIsOverIsForgotten(t *testing.T) {
	f := setup(t)
	f.in("alice")
	bob := f.in("bob")
	f.SignIn("typed by mistake", "wrong", "", "192.0.2.9", false)
	f.forget()
	if len(f.sessions) != 2 || len(f.failures) != 2 || len(f.lastCode) != 2 {
		t.Fatalf("too early: %d sessions, %d failures, %d codes", len(f.sessions), len(f.failures), len(f.lastCode))
	}
	f.must(f.Remove("alice", "bob"))
	if len(f.sessions) != 1 || len(f.lastCode) != 1 || f.who(bob) != "" {
		t.Errorf("a deleted account is still in memory: %d sessions, %d codes", len(f.sessions), len(f.lastCode))
	}
	f.clock = f.clock.Add(time.Hour + time.Second)
	f.forget()
	if len(f.failures) != 0 {
		t.Errorf("%d old failures", len(f.failures))
	}
	f.clock = f.clock.Add(LongSession)
	f.forget()
	if len(f.sessions) != 0 {
		t.Errorf("%d ended sessions", len(f.sessions))
	}
}

func TestRepeatedFailuresAreSlowedDown(t *testing.T) {
	f := setup(t)
	for range freeTriesPerAddress {
		f.SignIn("carol", "wrong", "", "a", false)
	}
	if _, why := f.SignIn("alice", password, f.code("alice"), "a", false); why != TooMany {
		t.Errorf("after %d failures: %q", freeTriesPerAddress, why)
	}
	if _, why := f.SignIn("alice", password, f.code("alice"), "b", false); why != Accepted {
		t.Errorf("from another address: %q", why)
	}
	f.clock = f.clock.Add(31 * time.Second)
	if _, why := f.SignIn("alice", password, f.code("alice"), "a", false); why != Accepted {
		t.Errorf("after the delay: %q", why)
	}
	// The delay doubles at each failure, up to a quarter of an hour.
	keys := map[string]int{"account dave": 1}
	for _, want := range []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		f.fail(keys, f.clock)
		f.clock = f.clock.Add(want - time.Second)
		if !f.waiting(keys) {
			t.Errorf("less than %s", want)
		}
		f.clock = f.clock.Add(2 * time.Second)
		if f.waiting(keys) {
			t.Errorf("more than %s", want)
		}
	}
}

func TestRights(t *testing.T) {
	f := setup(t)
	admin, bob := f.in("alice"), f.in("bob")
	v, _ := f.Session(admin)
	if !v.Admin || !v.Sees("dhcp") || !v.Sees("added-later") {
		t.Error("an administrator does not see everything")
	}
	if v, _ = f.Session(bob); v.Admin || !v.Sees("dhcp") || v.Sees("vpn") || v.Sees("") || v.Sees(Everything) {
		t.Error("bob does not see what his group gives, and that only")
	}
	// A change applies to the open session.
	_, err := f.SaveGroup("alice", Group{ID: "net", Name: "Network", Sources: []string{"vpn"}}, f.seen("net"))
	f.must(err)
	if v, _ = f.Session(bob); v.Sees("dhcp") || !v.Sees("vpn") {
		t.Error("the change of the group waits")
	}
	f.must(f.RemoveGroup("alice", "net"))
	if v, _ = f.Session(bob); v.Sees("dhcp") || v.Sees("vpn") || len(v.Groups) != 0 {
		t.Error("the group still gives rights")
	}
	id, err := f.SaveGroup("alice", Group{Name: "All", Sources: []string{"x", Everything}}, "")
	f.must(err)
	f.must(f.Update("alice", "bob", RoleUser, []string{id, "unknown"}, "", f.seen("bob")))
	if v, _ = f.Session(bob); !v.Sees("added-later") {
		t.Error("the group does not give everything")
	}
	_, err = f.SaveGroup("alice", Group{Name: "aLL"}, "")
	f.refused("same name", err, GroupTaken)
	_, err = f.SaveGroup("alice", Group{Name: "a\nb"}, "")
	f.refused("name on two lines", err, BadGroup)
}

// A form that stayed open does not give back what was taken away since.
func TestOldForms(t *testing.T) {
	f := setup(t)
	account, group := f.seen("bob"), f.seen("net")
	f.must(f.Update("admin", "bob", RoleUser, nil, "", account))
	f.refused("account", f.Update("alice", "bob", RoleUser, []string{"net"}, "bob@example.org", account), Changed)
	if all, _ := f.Accounts(); len(all.User("bob").Groups) != 0 || all.User("bob").Email != "" {
		t.Error("the account was changed")
	}
	f.must(f.Update("alice", "bob", RoleUser, nil, "bob@example.org", f.seen("bob")))

	_, err := f.SaveGroup("admin", Group{ID: "net", Name: "Network"}, group)
	f.must(err)
	_, err = f.SaveGroup("alice", Group{ID: "net", Name: "Networks", Sources: []string{"dhcp"}}, group)
	f.refused("group", err, Changed)
	_, err = f.SaveGroup("alice", Group{ID: "net", Name: "Networks"}, "")
	f.refused("group, nothing seen", err, Changed)
	if all, _ := f.Accounts(); all.Group("net").Name != "Network" || all.Group("net").Sources != nil {
		t.Error("the group was changed")
	}

	// What is written, not its order.
	a, b := &User{Groups: []string{"x", "y"}}, &User{Groups: []string{"y", "x"}}
	if a.Seen() != b.Seen() || a.Seen() == (&User{Groups: []string{"x"}}).Seen() {
		t.Error("the order of groups matters, or their number does not")
	}
}

// While the accounts cannot be read, nobody is let in and nobody is signed out.
func TestUnreadableAccounts(t *testing.T) {
	f := setup(t)
	token := f.in("bob")
	raw, err := os.ReadFile(f.path)
	f.must(err)
	f.must(os.WriteFile(f.path, []byte(`{"users": [`), 0o600))
	if f.who(token) != "" {
		t.Error("a session is accepted without accounts")
	}
	if _, why := f.SignIn("bob", password, f.code("bob"), "b", false); why != Unavailable {
		t.Errorf("sign-in without accounts: %q", why)
	}
	f.must(os.WriteFile(f.path, raw, 0o600))
	if f.who(token) != "bob" {
		t.Error("the session is lost")
	}
	f.clock = f.clock.Add(LongSession + time.Second)
	f.must(os.WriteFile(f.path, []byte(`{"users": [`), 0o600))
	if f.who(token) != "" || len(f.sessions) != 0 {
		t.Error("an ended session is kept")
	}
}

func TestOnlyAdministratorsManage(t *testing.T) {
	f := setup(t)
	try := func(actor string) []error {
		_, e1 := f.Create(actor, "carol", RoleAdmin, nil, "")
		_, e2 := f.Reset(actor, "admin", true, true)
		_, e3 := f.SaveGroup(actor, Group{Name: "Mine", Sources: []string{Everything}}, "")
		return []error{e1, e2, e3, f.Update(actor, "admin", RoleUser, nil, "", f.seen("admin")), f.Block(actor, "admin", true),
			f.Remove(actor, "admin"), f.RemoveGroup(actor, "net")}
	}
	for _, actor := range []string{"bob", "nobody", ""} {
		for i, err := range try(actor) {
			f.refused(actor+" "+string(rune('0'+i)), err, NotAllowed)
		}
	}
	f.must(f.Block("admin", "alice", true))
	for i, err := range try("alice") {
		f.refused("blocked administrator "+string(rune('0'+i)), err, NotAllowed)
	}
}

func TestAdministratorsCannotLockThemselvesOut(t *testing.T) {
	f := setup(t)
	f.refused("block", f.Block("alice", "alice", true), Yourself)
	f.refused("remove", f.Remove("alice", "alice"), Yourself)
	f.refused("role", f.Update("alice", "alice", RoleUser, nil, "", f.seen("alice")), Yourself)
	_, err := f.Reset("alice", "alice", true, false)
	f.refused("reset", err, Yourself)
	f.must(f.Update("alice", "alice", RoleAdmin, nil, "new@example.org", f.seen("alice")))
	f.refused("built-in role", f.Update("alice", "admin", RoleUser, nil, "", f.seen("admin")), KeepBuiltIn)
	f.refused("built-in removal", f.Remove("alice", "admin"), KeepBuiltIn)
}

func TestBuiltInAdministratorComesBack(t *testing.T) {
	f := setup(t)
	open := f.in("admin")
	f.must(f.Block("alice", "admin", true))
	if f.who(open) != "" {
		t.Error("blocking does not end the session")
	}
	f.later()
	if _, why := f.SignIn("admin", password, f.code("admin"), "a", false); why != Blocked {
		t.Errorf("blocked: %q", why)
	}
	if _, why := f.SignIn("admin", "wrong", f.code("admin"), "a", false); why != Wrong {
		t.Errorf("the block is told without the password: %q", why)
	}

	// Each way of losing the last other administrator lets it in again.
	users := UsersAt(f.path, f.key)
	alice := func(change func(*User)) {
		f.must(users.Change(func(a *Accounts) error { change(a.User("alice")); return nil }))
	}
	for name, change := range map[string][2]func(*User){
		"blocked":   {func(u *User) { u.Blocked = true }, func(u *User) { u.Blocked = false }},
		"demoted":   {func(u *User) { u.Role = RoleUser }, func(u *User) { u.Role = RoleAdmin }},
		"no secret": {func(u *User) { u.TOTP = "" }, func(u *User) { u.TOTP = f.secrets["alice"] }},
	} {
		alice(change[0])
		back := f.in("admin")
		if v, ok := f.Session(back); !ok || !v.Admin {
			t.Errorf("%s: the built-in administrator is kept out", name)
		}
		alice(change[1])
		if f.who(back) != "" {
			t.Errorf("%s: the built-in administrator stays when another one is back", name)
		}
	}
	f.must(users.Delete("alice"))
	f.in("admin")
	if users.Delete("admin") == nil {
		t.Error("the built-in administrator can be removed")
	}

	// The command line gives it new credentials and lets it in.
	f.must(users.Change(func(a *Accounts) error { a.User("bob").Role = RoleAdmin; return nil }))
	f.secrets["admin"] = NewSecret()
	f.must(users.Install("ignored", HashPassword(password), f.secrets["admin"]))
	f.in("admin")
	if a, _ := users.Read(); a.User("ignored") != nil {
		t.Error("a second built-in administrator was made")
	}
}

func TestNewAccount(t *testing.T) {
	f := setup(t)
	token, err := f.Create("alice", "carol", RoleUser, []string{"net"}, "carol@example.org")
	f.must(err)
	if _, err := f.Create("alice", "carol", RoleUser, nil, ""); !errors.Is(err, NameTaken) {
		t.Errorf("same name: %v", err)
	}
	if _, err := f.Create("alice", "Carol", RoleUser, nil, ""); !errors.Is(err, BadName) {
		t.Errorf("wrong name: %v", err)
	}
	if _, err := f.Create("alice", "dave", RoleUser, nil, "Dave <dave@example.org>"); !errors.Is(err, BadEmail) {
		t.Errorf("wrong address: %v", err)
	}
	if _, why := f.SignIn("carol", "", "", "a", false); why != Wrong {
		t.Errorf("an account that is not ready answers %q", why)
	}
	u, err := f.Linked(token)
	f.must(err)
	secret, form := f.Enrol(u.Link.Hash)
	if _, ok := f.Enrolled(form, "another purpose"); ok {
		t.Error("a secret can be moved to another account")
	}
	if got, ok := f.Enrolled(form, u.Link.Hash); !ok || got != secret {
		t.Error("the secret is lost")
	}
	f.secrets["carol"] = secret
	if _, _, err := f.UseLink(token, "too short", secret, f.code("carol"), "a"); !errors.Is(err, TooShort) {
		t.Errorf("weak password: %v", err)
	}
	if _, why, _ := f.UseLink(token, password, secret, "000000", "a"); why != Wrong {
		t.Errorf("wrong code: %q", why)
	}
	if name, why, err := f.UseLink(token, password, secret, f.code("carol"), "a"); name != "carol" || why != Accepted {
		t.Fatalf("refused: %q %v", why, err)
	}
	if _, _, err := f.UseLink(token, password, secret, f.code("carol"), "a"); !errors.Is(err, BadLink) {
		t.Errorf("the link works twice: %v", err)
	}
	if v, _ := f.Session(f.in("carol")); v.Admin || !v.Sees("dhcp") || v.Sees("vpn") {
		t.Error("wrong rights")
	}
}

func TestResetAsksForWhatIsLeft(t *testing.T) {
	f := setup(t)
	for name, c := range map[string]struct {
		password, totp                    bool
		wrongPassword, wrongCode          bool
		tryPassword, tryCode, newPassword string
	}{
		"password": {password: true, newPassword: "a much longer sentence"},
		"code":     {totp: true, newPassword: password},
		"both":     {password: true, totp: true, newPassword: "a much longer sentence"},
	} {
		open := f.in("bob")
		token, err := f.Reset("alice", "bob", c.password, c.totp)
		f.must(err)
		if f.who(open) != "" {
			t.Errorf("%s: the session goes on", name)
		}
		f.later()
		if _, why := f.SignIn("bob", password, f.code("bob"), "x"+name, false); why != Wrong {
			t.Errorf("%s: the old credentials still work: %q", name, why)
		}
		old := f.secrets["bob"]
		if c.totp {
			f.secrets["bob"] = NewSecret()
			if !c.password {
				// The password that is left must be proved.
				if _, why, _ := f.UseLink(token, "a guess, a long one", f.secrets["bob"], f.code("bob"), "y"+name); why != Wrong {
					t.Errorf("%s: a stolen link is enough: %q", name, why)
				}
			}
		} else {
			// The second factor that is left must be proved: another one is ignored.
			mine := NewSecret()
			code, _ := Code(mine, f.clock)
			if _, why, _ := f.UseLink(token, c.newPassword, mine, code, "y"+name); why != Wrong {
				t.Errorf("%s: a stolen link is enough: %q", name, why)
			}
		}
		f.later()
		if _, why, err := f.UseLink(token, c.newPassword, f.secrets["bob"], f.code("bob"), "z"+name); why != Accepted {
			t.Fatalf("%s: refused: %q %v", name, why, err)
		}
		if !c.totp && f.secrets["bob"] != old {
			t.Errorf("%s: the second factor changed", name)
		}
		f.later()
		if _, why := f.SignIn("bob", c.newPassword, f.code("bob"), "z"+name, false); why != Accepted {
			t.Errorf("%s: the new credentials are refused: %q", name, why)
		}
		f.must(UsersAt(f.path, f.key).Set("bob", HashPassword(password), f.secrets["bob"], nil))
	}
	_, err := f.Reset("alice", "bob", false, false)
	f.refused("nothing to reset", err, NothingSet)
}

func TestLinksEnd(t *testing.T) {
	f := setup(t)
	first, err := f.Reset("alice", "bob", true, true)
	f.must(err)
	second, err := f.Reset("alice", "bob", false, false) // a new link for the same reset
	f.must(err)
	_, err = f.Linked(first)
	f.refused("replaced link", err, BadLink)
	_, err = f.Linked(second)
	f.must(err)
	f.must(f.Block("alice", "bob", true))
	_, err = f.Linked(second)
	f.refused("link of a blocked account", err, BadLink)
	f.must(f.Block("alice", "bob", false))
	f.clock = f.clock.Add(LinkLife + time.Second)
	_, err = f.Linked(second)
	f.refused("old link", err, BadLink)
	_, err = f.Linked("")
	f.refused("no link", err, BadLink)
}

func TestConfirm(t *testing.T) {
	f := setup(t)
	token := f.in("alice")
	if _, err := f.SetOwn(token, "another long password", "", ""); !errors.Is(err, NotAllowed) {
		t.Errorf("without confirmation: %v", err)
	}
	f.later()
	if _, why := f.Confirm(token, "wrong", f.code("alice"), "a"); why != Wrong {
		t.Errorf("wrong password: %q", why)
	}
	renewed, why := f.Confirm(token, password, f.code("alice"), "a")
	if why != Accepted {
		t.Fatalf("refused: %q", why)
	}
	if f.who(token) != "" {
		t.Error("a token stolen before the confirmation still works")
	}
	if v, ok := f.Session(renewed); !ok || !v.Confirmed {
		t.Error("the session is not confirmed")
	}
	other := f.in("alice")
	if v, _ := f.Session(other); v.Confirmed {
		t.Error("another session is confirmed too")
	}

	// A new password ends the other sessions and keeps this one.
	if _, err := f.SetOwn(renewed, "short", "", ""); !errors.Is(err, TooShort) {
		t.Errorf("weak password: %v", err)
	}
	last, err := f.SetOwn(renewed, "another long password", "", "")
	f.must(err)
	if f.who(other) != "" || f.who(renewed) != "" || f.who(last) != "alice" {
		t.Error("the wrong sessions ended")
	}

	// A new second factor needs a code made with it.
	secret := NewSecret()
	if _, err := f.SetOwn(last, "", secret, f.code("alice")); !IsWrongCode(err) {
		t.Errorf("code of the old secret: %v", err)
	}
	f.secrets["alice"] = secret
	last, err = f.SetOwn(last, "", secret, f.code("alice"))
	f.must(err)
	f.clock = f.clock.Add(Confirmation)
	if v, ok := f.Session(last); !ok || v.Confirmed {
		t.Error("the confirmation lasts")
	}
	if _, why := f.SignIn("alice", "another long password", f.code("alice"), "a", false); why != Accepted {
		t.Errorf("the new credentials are refused: %q", why)
	}
}

// Another tab asks for a page while the password changes.
func TestOwnPasswordWithAnotherTab(t *testing.T) {
	f := setup(t)
	token := f.in("bob")
	f.later()
	token, why := f.Confirm(token, password, f.code("bob"), "a")
	if why != Accepted {
		t.Fatal(why)
	}
	for i := range 5 {
		done := make(chan struct{})
		var tab sync.WaitGroup
		tab.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
					f.Session(token)
				}
			}
		})
		renewed, err := f.SetOwn(token, "another long password "+string(rune('a'+i)), "", "")
		close(done)
		tab.Wait()
		if err != nil {
			t.Fatalf("change %d: %v", i, err)
		}
		token = renewed
	}
}

func TestAccountsFromBeforeRoles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.json")
	secret := NewSecret()
	old := `{"users":[{"name":"alice","password":"` + HashPassword(password) + `","totp":"` + secret + `"}]}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	users, err := OpenUsers(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := New(users)
	code, _ := Code(secret, time.Now())
	token, why := a.SignIn("alice", password, code, "a", false)
	if why != Accepted {
		t.Fatalf("refused: %q", why)
	}
	if v, _ := a.Session(token); v.Admin || !v.Sees("dhcp") || !v.Sees("vpn") {
		t.Error("the account does not keep its rights, or got more")
	}
	if a.Obstacle() != NoKey {
		t.Errorf("without a key: %q", a.Obstacle())
	}
	if _, err := a.Create("alice", "bob", RoleUser, nil, ""); !errors.Is(err, CannotWrite) {
		t.Errorf("secrets would be written in clear: %v", err)
	}

	// The first change made with a key encrypts what was in clear.
	key := filepath.Join(filepath.Dir(path), "key")
	if err := CreateKey(key); err != nil {
		t.Fatal(err)
	}
	k, err := ReadKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := UsersAt(path, k).Install("admin", HashPassword(password), NewSecret()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), secret) {
		t.Error("a secret stays in clear")
	}
	all, err := OpenUsers(path, k)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := all.Read(); got.User("alice").TOTP != secret || got.User("alice").Role != RoleUser || !slices.Equal(got.Sources(got.User("alice")), []string{Everything}) {
		t.Error("the account changed")
	}
	if _, err := OpenUsers(path, nil); err == nil {
		t.Error("the key is not needed")
	}
}

func TestEncryption(t *testing.T) {
	f := setup(t)
	raw, _ := os.ReadFile(f.path)
	for _, clear := range []string{f.secrets["bob"], "alice@example.org"} {
		if strings.Contains(string(raw), clear) {
			t.Errorf("%s is in clear", clear)
		}
	}
	// A secret moved to another account is refused.
	parts := strings.Split(string(raw), `"totp": "`)
	mine, _, _ := strings.Cut(parts[1], `"`)
	yours, _, _ := strings.Cut(parts[2], `"`)
	if err := os.WriteFile(f.path, []byte(strings.Replace(string(raw), yours, mine, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenUsers(f.path, f.key); err == nil {
		t.Error("a secret was moved to another account")
	}
	if err := CreateKey(filepath.Join(filepath.Dir(f.path), "users.key")); err == nil {
		t.Error("the key was replaced")
	}
	bad := filepath.Join(t.TempDir(), "key")
	for _, content := range []string{"", "secret", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		if err := os.WriteFile(bad, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadKey(bad); err == nil || strings.Contains(err.Error(), "secret") && content != "" {
			t.Errorf("%q: %v", content, err)
		}
	}
}

func TestChangesAtTheSameTime(t *testing.T) {
	f := setup(t)
	// Two programs: the interface and the command line. Windows only runs the
	// demonstration, which is one.
	other := f.Auth
	if runtime.GOOS != "windows" {
		other = New(UsersAt(f.path, f.key))
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			who := f.Auth
			if i%2 == 0 {
				who = other
			}
			if _, err := who.SaveGroup("alice", Group{Name: "group " + string(rune('a'+i))}, ""); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if a, err := f.Accounts(); err != nil || len(a.Groups) != 21 {
		t.Errorf("%d groups, %v", len(a.Groups), err)
	}
	// What a program stopped by a power cut left is swept.
	f.must(os.WriteFile(filepath.Join(filepath.Dir(f.path), ".users-123"), []byte("{"), 0o600))
	f.must(f.Block("alice", "bob", true))
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(f.path), ".users-*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestUsersFile(t *testing.T) {
	f := setup(t)
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(f.path); info.Mode().Perm() != 0o600 {
			t.Errorf("mode %o", info.Mode().Perm())
		}
		if err := os.Chmod(f.path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenUsers(f.path, f.key); err == nil {
			t.Error("a file readable by everyone is accepted")
		}
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	for _, content := range []string{"", `{"users":[{"name":"a","password":"plain","totp":"x"}]}`,
		`{"users":[{"name":"a","password":"$argon2id$v=19$m=99999999,t=2,p=1$AAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAA","totp":"x"}]}`,
		`{"users":[{"name":"a","role":"root"}]}`,
		// Rights that lost their role, by hand or otherwise, are not guessed.
		`{"users":[{"name":"a","groups":["g"]}],"groups":[{"id":"g","name":"G"}]}`,
		`{"users":[{"name":"a","groups":[]}]}`,
		`{"users":[{"name":"a","blocked":true}]}`,
		`{"users":[{"name":"a","built_in":true}]}`,
		`{"users":[{"name":"a","role":"user"}]} {"users":[]}`,
		`{"users":[{"name":"a","role":"user"}]} }`,
		`{"users":[{"name":"a","role":"user"},{"name":"a","role":"user"}]}`,
		`{"users":[{"name":"a","role":"user","groups":["unknown"]}]}`,
		`{"users":[{"name":"a","role":"user","built_in":true}]}`,
		`{"users":[{"name":"a","role":"admin","built_in":true},{"name":"b","role":"admin","built_in":true}]}`,
		`{"users":[],"groups":[{"id":"g"}]}`,
		`{"users":[],"groups":[{"id":"g","name":"G","sources":["../x"]}]}`,
		`{"users":[],"something":1}`,
	} {
		if err := os.WriteFile(bad, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenUsers(bad, f.key); err == nil {
			t.Errorf("accepted: %s", content)
		}
	}
	if CheckName("Alice") == nil || CheckName("../x") == nil || CheckName("alice") != nil {
		t.Error("wrong name check")
	}
}

func TestPasswords(t *testing.T) {
	user, admin := User{Name: "alice", Role: RoleUser}, User{Name: "alice", Role: RoleAdmin}
	for p, want := range map[string][2]error{
		"correct horse battery":    {nil, nil},
		"Tr0uble-in-Paris":         {nil, nil},
		"Tr0uble-Paris":            {nil, TooShort},
		"short":                    {TooShort, TooShort},
		"onlylowercase":            {TooPlain, TooShort},
		"aaaaaaaaaaaaaaaaaaaaaaaa": {TooShort, TooShort},
		"Abcdefghijklmnop1234567!": {TooShort, TooShort},
		"Faraman-Alice-2026":       {TooShort, TooShort},
		"azertyuiopqsdfghjklm":     {TooShort, TooShort},
		strings.Repeat("aZ3-", 65): {TooLong, TooLong},
		"éàü ñöß çîô Ωλπ àéè ùœæ":  {nil, nil},
	} {
		if got := user.CheckPassword(p); got != want[0] {
			t.Errorf("%q, user: %v", p, got)
		}
		if got := admin.CheckPassword(p); got != want[1] {
			t.Errorf("%q, administrator: %v", p, got)
		}
	}
}

func TestOwnEmail(t *testing.T) {
	f := setup(t)
	token := f.in("bob")
	f.refused("not confirmed", f.SetOwnEmail(token, "bob@example.org"), NotAllowed)
	f.later()
	token, why := f.Confirm(token, password, f.code("bob"), "a")
	if why != Accepted {
		t.Fatal(why)
	}
	f.refused("not an address", f.SetOwnEmail(token, "bob"), BadEmail)
	f.must(f.SetOwnEmail(token, "bob@example.org"))
	if v, ok := f.Session(token); !ok || v.Email != "bob@example.org" || v.Admin {
		t.Error("the address is not changed, or something else is")
	}
	if raw, _ := os.ReadFile(f.path); strings.Contains(string(raw), "example.org") {
		t.Error("the address is in clear in the file")
	}
	f.must(f.SetOwnEmail(token, ""))
}

func TestRecover(t *testing.T) {
	f := setup(t)
	f.must(f.users.Change(func(a *Accounts) error {
		a.User("bob").Email = "bob@example.org"
		return nil
	}))
	session := f.in("bob")
	for _, name := range []string{"admin", "nobody", ""} { // no address, or no account
		if token, _, ok, err := f.Recover(name, LostPassword); token != "" || ok || err != nil {
			t.Errorf("%q: a link was made: %v", name, err)
		}
	}
	ask := func(lost Lost) string {
		t.Helper()
		token, email, ok, err := f.Recover("bob", lost)
		if !ok || err != nil || email != "bob@example.org" {
			t.Fatalf("%v, %v, %q", ok, err, email)
		}
		return token
	}
	first := ask(LostPassword)
	token := ask(LostPassword)
	if f.who(session) != "bob" {
		t.Error("asking for a link ends the sessions")
	}
	f.in("bob") // the password still works
	if _, err := f.Linked(first); !errors.Is(err, BadLink) {
		t.Error("the previous link still works")
	}
	if raw, _ := os.ReadFile(f.path); strings.Contains(string(raw), token) {
		t.Error("the link is in the file")
	}
	u, err := f.Linked(token)
	if err != nil || u.Password != "" || u.TOTP == "" {
		t.Fatalf("%v: %+v", err, u)
	}
	if all, _ := f.Accounts(); !all.User("bob").Ready() || all.User("bob").Link != nil {
		t.Fatal("reading the link changes the account")
	}
	// The other factor is required, and a wrong one uses nothing up.
	f.later()
	if _, why, err := f.UseLink(token, "Tr0uble in Paris", "", "000000", "a"); why != Wrong || err != nil {
		t.Errorf("without the code: %q, %v", why, err)
	}
	if _, why, err := f.UseLink(token, "Tr0uble in Paris", "", f.code("bob"), "a"); why != Accepted || err != nil {
		t.Fatalf("%q, %v", why, err)
	}
	if f.who(session) != "" {
		t.Error("a session opened with the lost password goes on")
	}
	if _, err := f.Linked(token); !errors.Is(err, BadLink) {
		t.Error("the link works twice")
	}
	f.later()
	if _, why := f.SignIn("bob", "Tr0uble in Paris", f.code("bob"), "a", false); why != Accepted {
		t.Errorf("new password: %q", why)
	}

	// A lost second factor needs the password.
	token = ask(LostCode)
	secret := NewSecret()
	f.later()
	code, _ := Code(secret, f.clock)
	if _, why, _ := f.UseLink(token, password, secret, code, "a"); why != Wrong {
		t.Errorf("with the previous password: %q", why)
	}
	f.later()
	code, _ = Code(secret, f.clock)
	if _, why, err := f.UseLink(token, "Tr0uble in Paris", secret, code, "a"); why != Accepted {
		t.Fatalf("%q, %v", why, err)
	}
	f.secrets["bob"] = secret

	// What ends a link that was not used.
	for name, change := range map[string]func(){
		"an hour":         func() { f.clock = f.clock.Add(RecoveryLife) },
		"another address": func() { f.must(f.Update("alice", "bob", RoleUser, nil, "robert@example.org", f.seen("bob"))) },
		"a block":         func() { f.must(f.Block("alice", "bob", true)) },
		"a reset":         func() { _, err := f.Reset("alice", "bob", true, false); f.must(err) },
		"the terminal":    func() { f.must(f.users.Set("bob", HashPassword(password), secret, nil)) },
		"a removal":       func() { f.must(f.Remove("alice", "bob")) },
	} {
		f.must(f.users.Change(func(a *Accounts) error {
			if a.User("bob") == nil {
				a.Users = append(a.Users, User{Name: "bob", Role: RoleUser})
			}
			u := a.User("bob")
			*u = User{Name: "bob", Role: RoleUser, Email: "bob@example.org", Password: HashPassword(password), TOTP: secret}
			return nil
		}))
		token = ask(LostPassword)
		change()
		if _, err := f.Linked(token); !errors.Is(err, BadLink) {
			t.Errorf("%s: the link still works", name)
		}
	}
	_ = f.Remove("alice", "bob")
	if _, _, ok, _ := f.Recover("bob", LostCode); ok {
		t.Error("a link for an account that is gone")
	}
}

func TestMessagesAreLimited(t *testing.T) {
	f := setup(t)
	for i := range asksPerAccount + 1 { // the same for a name that does not exist
		for _, name := range []string{"bob", "nobody"} {
			if ok := f.MayAsk(name, "192.0.2."+string(rune('1'+i))); ok != (i < asksPerAccount) {
				t.Errorf("%s, request %d: %v", name, i+1, ok)
			}
		}
	}
	for i := range asksPerAddress + 1 {
		if ok := f.MayAsk("name"+string(rune('a'+i)), "192.0.2.99"); ok != (i < asksPerAddress) {
			t.Errorf("from one address, request %d: %v", i+1, ok)
		}
	}
	f.clock = f.clock.Add(time.Hour + time.Second)
	f.forget()
	if len(f.asks) != 0 {
		t.Errorf("%d requests remembered", len(f.asks))
	}
	if !f.MayAsk("bob", "192.0.2.99") {
		t.Error("the limit never ends")
	}
}
