package web

import (
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// privacyText returns the page of an installation, as an English reader sees it
// before signing in.
func privacyText(t *testing.T, p *Privacy) string {
	t.Helper()
	h, err := (&Server{Zone: time.UTC, Privacy: p}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/privacy", nil))
	b, _ := io.ReadAll(w.Result().Body)
	return string(b)
}

func TestPrivacySaysWhatIsKnown(t *testing.T) {
	for name, c := range map[string]struct {
		privacy    *Privacy
		has, hasNo []string
	}{
		"nothing given": {nil,
			[]string{"has not written its name", "depends on the settings of the server", "authority of your country"},
			[]string{"Data controller", "Legal basis"}},
		"the minimum": {&Privacy{Controller: "Example <Company>", Contact: "privacy@example.org"},
			[]string{"Example &lt;Company&gt;", `href="mailto:privacy@example.org"`, "depends on the settings of the server"},
			[]string{"has not written its name", "Legal basis", "protection officer", "privacy notice"}},
		"everything": {&Privacy{Controller: "Example Company", Contact: "https://example.org/privacy", DPO: "dpo@example.org",
			LegalBasis: "legitimate-interests", LogDays: 180, Authority: "Example Authority", NoticeURL: "https://example.org/notice"},
			[]string{`href="https://example.org/privacy"`, "dpo@example.org", "legitimate interests", "after 180 days",
				"Example Authority", `href="https://example.org/notice"`},
			[]string{"authority of your country", "depends on the settings"}},
		"a contact that is not a link": {&Privacy{Controller: "Example", Contact: "javascript:alert(1)"},
			[]string{"<dd>javascript:alert(1)</dd>"}, []string{`href="javascript`}},
	} {
		body := privacyText(t, c.privacy)
		for _, one := range c.has {
			if !strings.Contains(body, one) {
				t.Errorf("%s: missing %q", name, one)
			}
		}
		for _, one := range c.hasNo {
			if strings.Contains(body, one) {
				t.Errorf("%s: %q should not be there", name, one)
			}
		}
	}
}

// Every cookie that the code reads or writes must be explained on the page.
func TestEveryCookieIsExplained(t *testing.T) {
	listed := []string{}
	for _, c := range (&Server{}).cookies() {
		listed = append(listed, c.Names...)
		for _, l := range Languages {
			if catalogs[l.Code][c.Text] == "" {
				t.Errorf("%s: %s has no text", l.Code, c.Text)
			}
		}
	}
	files, _ := filepath.Glob("*.go")
	found := 0
	for _, f := range append(files, "static/app.js") {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) // #nosec G304 -- source of this package
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?:pref\(r|keep\(w|forget\(w), "(\w+)"|faraman-(\w+)=`).FindAllStringSubmatch(string(b), -1) {
			found++
			if name := "faraman-" + m[1] + m[2]; !slices.Contains(listed, name) {
				t.Errorf("%s: the cookie %s is not explained in privacy.go", f, name)
			}
		}
	}
	if found < 6 {
		t.Errorf("only %d uses of cookies were found: has the way to read them changed?", found)
	}
	// Those that sign-in and display choices really set.
	s := open(t)
	first := s.demo.Accounts()[0]
	for path, form := range map[string]map[string][]string{
		"/login":   {"name": {first[0]}, "password": {first[1]}, "code": {first[2]}},
		"/display": {"lang": {"fr"}, "palette": {"slate"}, "theme": {"dark"}, "size": {"large"}, "spacing": {"wide"}},
	} {
		s.send("POST", path, form)
	}
	body := s.get("/privacy")
	u := s.client.Jar.Cookies(httptest.NewRequest("GET", s.url, nil).URL)
	if len(u) != 6 {
		t.Errorf("%d cookies instead of 6", len(u))
	}
	for _, c := range u {
		if !strings.Contains(body, "<code>"+c.Name+"</code>") {
			t.Errorf("%s is not on the page", c.Name)
		}
	}
}
