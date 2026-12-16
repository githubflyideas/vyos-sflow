package web

import (
	"encoding/json"
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"github.com/githubflyideas/vyos-sflow/internal/auth"
)

// The rule shown beside the password field must state the length the
// server enforces, in every language.
func TestPasswordRuleStatesTheMinimum(t *testing.T) {
	files, err := fs.Glob(FS(), "i18n/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no translations: %v", err)
	}
	want := strconv.Itoa(auth.MinLength)
	for _, f := range files {
		b, _ := fs.ReadFile(FS(), f)
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if !strings.Contains(m["acct.rule"], want) {
			t.Errorf("%s: acct.rule %q does not say %s", f, m["acct.rule"], want)
		}
	}
}
