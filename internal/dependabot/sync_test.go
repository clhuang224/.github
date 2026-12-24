package dependabot

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/clhuang224/.github/templates"
	"go.yaml.in/yaml/v3"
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
			if !strings.Contains(text, "interval: daily # keep") || !strings.HasSuffix(text, other) {
				t.Fatal(text)
			}
			actual := effectiveGroups(t, result)
			for key, rule := range effectiveGroups(t, templates.Dependabot) {
				if !reflect.DeepEqual(actual[key], rule) {
					t.Fatalf("unexpected %s group: %v", key, actual[key])
				}
			}
			if name == "legacy" {
				const key = "npm-minor-and-patch"
				want := effectiveGroups(t, []byte(config+groups))[key]
				if !reflect.DeepEqual(actual[key], want) || strings.Index(text, key) >= strings.Index(text, "testing:") {
					t.Fatal("local group changed or lost priority")
				}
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
		config + "---\nversion: 2\n",
		strings.Replace(config, "npm", "gomod", 1),
		config + "    groups:\n      testing: {applies-to: security-updates}\n",
		config + strings.TrimPrefix(config, "version: 2\nupdates:\n"),
	} {
		if _, err := merge([]byte(source)); err == nil {
			t.Fatal(source)
		}
	}
}

func TestUnsupportedYAML(t *testing.T) {
	for name, source := range map[string]string{
		"anchor": config + "    groups: &local {}\n",
		"alias":  config + "    groups:\n      local: &rule {patterns: ['*']}\n      testing: *rule\n",
		"merge":  config + "    groups:\n      <<: {local: {patterns: ['*']}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			dir := filepath.Join(repo, ".github")
			if err := os.Mkdir(dir, 0755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "dependabot.yml")
			if err := os.WriteFile(path, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			for _, check := range []bool{true, false} {
				changed, err := Sync(repo, check)
				if changed || err == nil || !strings.Contains(err.Error(), "unsupported") {
					t.Fatalf("check=%v changed=%v err=%v", check, changed, err)
				}
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != source {
				t.Fatal("original file changed", err)
			}
		})
	}
}

func effectiveGroups(t *testing.T, source []byte) map[string]any {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(source, &doc); err != nil {
		t.Fatal(err)
	}
	entry, err := rootNPM(&doc)
	if err != nil {
		t.Fatal(err)
	}
	var update struct{ Groups map[string]any }
	if err := entry.Decode(&update); err != nil {
		t.Fatal(err)
	}
	return update.Groups
}

func TestYAMLFormatting(t *testing.T) {
	const tail = "    open-pull-requests-limit: 5 # keep\n"
	for name, source := range map[string]string{
		"mixed":   strings.Replace(config, "\n", "\r\n", 1),
		"folded":  config + "    groups:\n      react:\n        patterns:\n          - >-\n            react*\n",
		"literal": config + "    groups:\n      react:\n        patterns:\n          - |-\n            react*\n            more\n",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := merge([]byte(source + tail))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(got, []byte(tail)) || !bytes.Contains(got, []byte("testing:")) {
				t.Fatal(string(got))
			}
			if name != "mixed" {
				want := effectiveGroups(t, []byte(source))["react"]
				if !reflect.DeepEqual(effectiveGroups(t, got)["react"], want) {
					t.Fatal("multiline pattern changed")
				}
			}
			if again, err := merge(got); err != nil || !bytes.Equal(got, again) {
				t.Fatal("second sync", err)
			}
		})
	}
}

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dependabot.yml")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	mode := before.Mode().Perm()
	if err := writeAtomic(path, []byte("updated"), mode, false); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
		t.Fatal("unexpected file permissions", info, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "updated" {
		t.Fatal("unexpected file contents", string(data), err)
	}
}

func TestCreateDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dependabot.yml")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeAtomic(path, templates.Dependabot, 0600, true); err == nil {
		t.Fatal("expected create to fail")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
		t.Fatal("original file changed", err)
	}
}
