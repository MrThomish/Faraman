package faraman

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Each dependency asks for its licence to be shown with the program.
func TestDependenciesAreNamed(t *testing.T) {
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	found := regexp.MustCompile(`(?m)^(?:require)?\s+(\S+/\S+) v`).FindAllStringSubmatch(string(mod), -1)
	if len(found) == 0 {
		t.Fatal("no dependency found in go.mod")
	}
	for _, m := range found {
		if !strings.Contains(ThirdParty, "`"+m[1]+"`") {
			t.Errorf("%s is missing from THIRD-PARTY.md", m[1])
		}
	}
}
