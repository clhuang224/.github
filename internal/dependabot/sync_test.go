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

func TestSecurityAliases(t *testing.T) {
	const defaults = "defaults: &defaults {testing: {applies-to: security-updates}}\n"
	for name, source := range map[string]string{
		"scalar": config + "    groups:\n      local: {applies-to: &sec security-updates}\n      testing: {applies-to: *sec}\n",
		"group":  config + "    groups:\n      local: &sec {applies-to: security-updates}\n      testing: *sec\n",
		"merge":  defaults + config + "    groups: {<<: *defaults}\n",
		"entry":  "defaults: &defaults {groups: {testing: {applies-to: security-updates}}}\n" + config + "    <<: *defaults\n",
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
			if changed, err := Sync(repo, false); changed || err == nil || !strings.Contains(err.Error(), `security group conflicts with "testing"`) {
				t.Fatalf("changed=%v err=%v", changed, err)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != source {
				t.Fatal("original file changed", err)
			}
		})
	}
}

func TestMergeGroupOverride(t *testing.T) {
	const defaults = "defaults: &defaults {testing: {applies-to: security-updates}}\n"
	source := defaults + config + "    groups:\n      <<: *defaults\n      testing: {applies-to: version-updates}\n"
	got, err := merge([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte("*defaults")) || !bytes.Contains(got, []byte("linting:")) {
		t.Fatal(string(got))
	}
	want := effectiveGroups(t, templates.Dependabot)["testing"]
	if actual := effectiveGroups(t, got)["testing"]; want == nil || !reflect.DeepEqual(actual, want) {
		t.Fatalf("testing = %#v, want %#v", actual, want)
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

func TestInheritedGroups(t *testing.T) {
	const defaults = `defaults: &defaults
  groups:
    react: {patterns: ['react*']}
    angular: {patterns: ['@angular/*']}
fallback: &fallback
  groups:
    testing: {applies-to: security-updates}
`
	source := []byte(defaults + config + "    <<: [*defaults, *fallback]\n")
	got, err := merge(source)
	if err != nil {
		t.Fatal(err)
	}
	want := effectiveGroups(t, source)
	for name, rule := range effectiveGroups(t, templates.Dependabot) {
		want[name] = rule
	}
	if !reflect.DeepEqual(effectiveGroups(t, got), want) || !bytes.HasPrefix(got, []byte(defaults)) {
		t.Fatal(string(got))
	}
	entry := string(got[len(defaults):])
	react, angular := strings.Index(entry, "react:"), strings.Index(entry, "angular:")
	if react < 0 || angular <= react || strings.Index(entry, "testing:") <= angular {
		t.Fatal(entry)
	}
	if again, err := merge(got); err != nil || !bytes.Equal(got, again) {
		t.Fatal("second sync", err)
	}
}

func TestRenderLines(t *testing.T) {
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
			if !bytes.HasSuffix(got, []byte(tail)) || !bytes.Contains(got, []byte("testing:")) {
				t.Fatal(string(got))
			}
			if name == "mixed" && !bytes.HasPrefix(got, []byte("version: 2\r\nupdates:\n")) {
				t.Fatal(string(got))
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
	if err := writeAtomic(path, []byte("updated"), mode, []byte("original")); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
		t.Fatal("unexpected file permissions", info, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "updated" {
		t.Fatal("unexpected file contents", string(data), err)
	}
}

func TestConcurrentConfigChange(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		original   []byte
	}{
		{"created target", "dependabot.yml", nil},
		{"created alternate", "dependabot.yaml", nil},
		{"edited target", "dependabot.yml", []byte("original")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			other := filepath.Join(dir, tc.file)
			if err := os.WriteFile(other, []byte("concurrent edit"), 0600); err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(other)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "dependabot.yml")
			if err := writeAtomic(path, templates.Dependabot, info.Mode().Perm(), tc.original); err == nil {
				t.Fatal("expected concurrent change error")
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Fatal("unexpected files", entries, err)
			}
			if got, err := os.ReadFile(other); err != nil || string(got) != "concurrent edit" {
				t.Fatal("concurrent edit lost", err)
			}
		})
	}
}

func TestRenderCRLFWithoutFinalNewline(t *testing.T) {
	source := strings.ReplaceAll(config+"    groups:\n      testing: {patterns: ['old']}", "\n", "\r\n")
	got, err := merge([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasSuffix(got, []byte("\n")) || bytes.Contains(bytes.ReplaceAll(got, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatal("line endings changed", string(got))
	}
}

func TestUnsupportedLineBreaks(t *testing.T) {
	if _, err := merge([]byte(strings.ReplaceAll(config, "\n", "\r"))); err == nil {
		t.Fatal("expected an error for CR-only input")
	}
}
