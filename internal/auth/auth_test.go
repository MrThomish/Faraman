package auth

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

const password = "correct horse battery"

type fixture struct {
	*Auth
	path   string
	secret string
	clock  time.Time
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{path: filepath.Join(t.TempDir(), "users.json"), secret: NewSecret(), clock: time.Unix(1_800_000_000, 0)}
	if err := SetUser(f.path, User{Name: "alice", Password: HashPassword(password), TOTP: f.secret}); err != nil {
		t.Fatal(err)
	}
	users, err := OpenUsers(f.path)
	if err != nil {
		t.Fatal(err)
	}
	f.Auth = New(users)
	f.now = func() time.Time { return f.clock }
	return f
}

func (f *fixture) code() string { c, _ := Code(f.secret, f.clock); return c }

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
		"wrong password":  {"alice", "wrong", f.code()},
		"wrong code":      {"alice", password, "000000"},
		"no code":         {"alice", password, ""},
		"unknown account": {"bob", password, f.code()},
	} {
		if _, why := f.SignIn(try[0], try[1], try[2], name, false); why != Wrong {
			t.Errorf("%s: %q", name, why)
		}
	}
	token, why := f.SignIn("alice", password, f.code()[:3]+" "+f.code()[3:], "a", false)
	if why != Accepted || f.User(token) != "alice" {
		t.Fatalf("refused: %q", why)
	}
	if _, why := f.SignIn("alice", password, f.code(), "a", false); why != Wrong {
		t.Error("a code was accepted twice")
	}
	if f.User("x"+token) != "" || f.User("") != "" {
		t.Error("an unknown token is accepted")
	}
	f.SignOut(token)
	if f.User(token) != "" {
		t.Error("the session survives sign-out")
	}
}

func TestSessionsEnd(t *testing.T) {
	f := setup(t)
	short, _ := f.SignIn("alice", password, f.code(), "a", false)
	f.clock = f.clock.Add(time.Minute)
	long, _ := f.SignIn("alice", password, f.code(), "a", true)
	f.clock = f.clock.Add(ShortSession)
	if f.User(short) != "" {
		t.Error("the short session is still open")
	}
	if f.User(long) != "alice" {
		t.Error("the long session is closed")
	}
	f.clock = f.clock.Add(LongSession)
	if f.User(long) != "" {
		t.Error("the long session never ends")
	}
}

func TestChangingAnAccountEndsItsSessions(t *testing.T) {
	f := setup(t)
	token, _ := f.SignIn("alice", password, f.code(), "a", false)
	if err := SetUser(f.path, User{Name: "alice", Password: HashPassword("another password"), TOTP: f.secret}); err != nil {
		t.Fatal(err)
	}
	if f.User(token) != "" {
		t.Error("the session survives a password change")
	}
	f.clock = f.clock.Add(time.Minute)
	token, why := f.SignIn("alice", "another password", f.code(), "a", false)
	if why != Accepted {
		t.Fatalf("the new password is refused: %q", why)
	}
	if err := RemoveUser(f.path, "alice"); err != nil {
		t.Fatal(err)
	}
	if f.User(token) != "" {
		t.Error("the session survives the account")
	}
}

func TestRepeatedFailuresAreSlowedDown(t *testing.T) {
	f := setup(t)
	for range freeTriesPerAddress {
		f.SignIn("bob", "wrong", "", "a", false)
	}
	if _, why := f.SignIn("alice", password, f.code(), "a", false); why != TooMany {
		t.Errorf("after %d failures: %q", freeTriesPerAddress, why)
	}
	if _, why := f.SignIn("alice", password, f.code(), "b", false); why != Accepted {
		t.Errorf("from another address: %q", why)
	}
	f.clock = f.clock.Add(31 * time.Second)
	if _, why := f.SignIn("alice", password, f.code(), "a", false); why != Accepted {
		t.Errorf("after the delay: %q", why)
	}
}

func TestUsersFile(t *testing.T) {
	f := setup(t)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(f.path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenUsers(f.path); err == nil {
			t.Error("a file readable by everyone is accepted")
		}
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	for _, content := range []string{"", `{"users":[{"name":"a","password":"plain","totp":"x"}]}`,
		`{"users":[{"name":"a","password":"$argon2id$v=19$m=99999999,t=2,p=1$AAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAA","totp":"x"}]}`} {
		if err := os.WriteFile(bad, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenUsers(bad); err == nil {
			t.Errorf("accepted: %s", content)
		}
	}
	if CheckName("Alice") == nil || CheckName("../x") == nil || CheckName("alice") != nil {
		t.Error("wrong name check")
	}
	if CheckPassword("short") == nil || CheckPassword(password) != nil {
		t.Error("wrong password check")
	}
}
