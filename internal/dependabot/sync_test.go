package dependabot

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clhuang224/.github/templates"
)

func TestCreate(t *testing.T) {
	repo := t.TempDir()
	path := filepath.Join(repo, ".github", "dependabot.yml")
	for _, check := range []bool{true, false} {
		if changed, err := Sync(repo, check); err != nil || !changed {
			t.Fatalf("check=%v: %v %v", check, changed, err)
		}
		if check {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("check wrote a file")
			}
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, templates.Dependabot) {
		t.Fatal("template mismatch", err)
	}
	if changed, err := Sync(repo, false); err != nil || changed {
		t.Fatal("second sync", changed, err)
	}
}

const config = `version: 2
updates:
  - package-ecosystem: npm
    directory: /
    schedule:
      interval: daily # keep
`

func TestMerge(t *testing.T) {
	const other = `  - package-ecosystem: github-actions
    directory: /
    schedule: {interval: weekly}
`
	for name, groups := range map[string]string{
		"missing": "",
		"legacy": `    groups:
      npm-minor-and-patch:
        applies-to: version-updates
        update-types: [minor, patch]
`,
		"custom": `    groups:
      others: {patterns: ['*']}
      react:
        patterns: ['react*']
`,
	} {
		t.Run(name, func(t *testing.T) {
			result, err := merge([]byte(config + groups + other))
			if err != nil {
				t.Fatal(err)
			}
			text := string(result)
			if !strings.Contains(text, "interval: daily # keep") || !strings.HasSuffix(text, other) || strings.Contains(text, "npm-minor-and-patch") {
				t.Fatal(text)
			}
			previous := -1
			for _, key := range []string{"react:", "testing:", "linting:", "others:"} {
				if key == "react:" && name != "custom" {
					continue
				}
				index := strings.Index(text, key)
				if index <= previous {
					t.Fatal(text)
				}
				previous = index
			}
			if again, err := merge(result); err != nil || !bytes.Equal(result, again) {
				t.Fatal("second sync", err)
			}
		})
	}
}

func TestRejectConflicts(t *testing.T) {
	for _, source := range []string{
		strings.Replace(config, "npm", "gomod", 1),
		config + "    groups:\n      testing: {applies-to: security-updates}\n",
		config + strings.TrimPrefix(config, "version: 2\nupdates:\n"),
	} {
		if _, err := merge([]byte(source)); err == nil {
			t.Fatal(source)
		}
	}
}
