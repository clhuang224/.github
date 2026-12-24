package dependabot

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/clhuang224/.github/templates"
	"go.yaml.in/yaml/v3"
)

func Sync(repo string, check bool) (bool, error) {
	info, err := os.Stat(repo)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("expected a directory")
	}
	dir := filepath.Join(repo, ".github")
	path, mode, err := configPath(dir)
	if err != nil {
		return false, err
	}
	result := templates.Dependabot
	var source []byte
	if path != "" {
		source, err = os.ReadFile(path)
		if err != nil {
			return false, err
		}
		result, err = merge(source)
		if err != nil {
			return false, err
		}
		if bytes.Equal(source, result) {
			return false, nil
		}
	} else {
		path = filepath.Join(dir, "dependabot.yml")
	}
	if check {
		return true, nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, err
	}
	if err := writeAtomic(path, result, mode, source); err != nil {
		return false, err
	}
	return true, nil
}

func configPath(dir string) (string, os.FileMode, error) {
	if info, err := os.Lstat(dir); err != nil && !os.IsNotExist(err) {
		return "", 0, err
	} else if err == nil && !info.IsDir() {
		return "", 0, errors.New("expected .github to be a directory")
	}
	var path string
	mode := os.FileMode(0644)
	for _, name := range []string{"dependabot.yml", "dependabot.yaml"} {
		candidate := filepath.Join(dir, name)
		info, err := os.Lstat(candidate)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", 0, err
		}
		if !info.Mode().IsRegular() {
			return "", 0, fmt.Errorf("expected a regular file: %s", candidate)
		}
		if path != "" {
			return "", 0, errors.New("found both dependabot.yml and dependabot.yaml")
		}
		path = candidate
		mode = info.Mode().Perm()
	}
	return path, mode, nil
}

func writeAtomic(path string, data []byte, mode os.FileMode, original []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dependabot-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Recheck both extensions after staging the file.
	dir := filepath.Dir(path)
	found, perm, err := configPath(dir)
	if err != nil {
		return err
	}
	if original == nil {
		if found != "" {
			return fmt.Errorf("configuration appeared during sync: %s", found)
		}
		// Link publishes without overwriting a concurrent creation.
		if err := os.Link(tmp.Name(), path); err != nil {
			return err
		}
		// The two names cannot be reserved atomically. Report a conflict
		// without deleting either file if the other name appeared.
		found, _, err = configPath(dir)
		if err != nil {
			return err
		}
		if found != path {
			return fmt.Errorf("configuration changed during sync: %s", path)
		}
		return nil
	}
	if found != path || perm != mode {
		return fmt.Errorf("configuration changed during sync: %s", path)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return fmt.Errorf("configuration changed during sync: %s", path)
	}
	return os.Rename(tmp.Name(), path)
}

func field(node *yaml.Node, name string) *yaml.Node {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return node.Content[i+1]
		}
	}
	return nil
}

func rootNPM(doc *yaml.Node) (*yaml.Node, error) {
	if len(doc.Content) == 0 {
		return nil, errors.New("empty configuration")
	}
	updates := field(doc.Content[0], "updates")
	if updates == nil || updates.Kind != yaml.SequenceNode {
		return nil, errors.New("expected an updates list")
	}
	var root *yaml.Node
	for _, entry := range updates.Content {
		ecosystem, dir := field(entry, "package-ecosystem"), field(entry, "directory")
		if ecosystem == nil || ecosystem.Value != "npm" || dir == nil || dir.Value != "/" {
			continue
		}
		if root != nil {
			return nil, errors.New("multiple root npm entries")
		}
		root = entry
	}
	if root == nil {
		return nil, errors.New("expected an npm entry with directory: /")
	}
	return root, nil
}

func merge(source []byte) ([]byte, error) {
	var doc, template yaml.Node
	if err := yaml.Unmarshal(source, &doc); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(templates.Dependabot, &template); err != nil {
		return nil, err
	}
	entry, err := rootNPM(&doc)
	if err != nil {
		return nil, err
	}
	defaults, err := rootNPM(&template)
	if err != nil {
		return nil, err
	}
	shared := field(defaults, "groups")
	if shared == nil || shared.Kind != yaml.MappingNode {
		return nil, errors.New("invalid template groups")
	}
	groups := field(entry, "groups")
	if groups == nil {
		// An explicit groups key shadows the entire inherited mapping.
		// Copy its ordered contents without editing the anchor or its location.
		var effective struct{ Groups yaml.Node }
		if err := entry.Decode(&effective); err != nil {
			return nil, err
		}
		inherited := &effective.Groups
		if inherited.Kind == yaml.AliasNode {
			inherited = inherited.Alias
		}
		if inherited.Kind != 0 && inherited.Kind != yaml.MappingNode {
			return nil, errors.New("expected a groups mapping")
		}
		groups = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: inherited.Content}
		entry.Content = append(entry.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "groups"}, groups)
	}
	if groups.Kind != yaml.MappingNode {
		return nil, errors.New("expected a groups mapping")
	}
	// Decode before editing so YAML merge keys and explicit overrides
	// determine which security groups are actually in effect.
	var rules map[string]struct {
		AppliesTo string `yaml:"applies-to"`
	}
	if err := groups.Decode(&rules); err != nil {
		return nil, err
	}
	for i := 0; i < len(shared.Content); i += 2 {
		name := shared.Content[i].Value
		if rules[name].AppliesTo == "security-updates" {
			return nil, fmt.Errorf("security group conflicts with %q", name)
		}
	}
	var merged []*yaml.Node
	for i := 0; i < len(groups.Content); i += 2 {
		key, value := groups.Content[i], groups.Content[i+1]
		if field(shared, key.Value) != nil {
			continue
		}
		if key.Value == "npm-minor-and-patch" && legacy(value) {
			continue
		}
		merged = append(merged, key, value)
	}
	merged = append(merged, shared.Content...)
	if sameGroups(groups.Content, merged) {
		return source, nil
	}
	return render(source, &doc, entry, groups, merged)
}

func legacy(node *yaml.Node) bool {
	var rules map[string]any
	return node.Decode(&rules) == nil && reflect.DeepEqual(rules, map[string]any{
		"applies-to": "version-updates", "update-types": []any{"minor", "patch"},
	})
}

func sameGroups(old, next []*yaml.Node) bool {
	if len(old) != len(next) {
		return false
	}
	for i := 0; i < len(old); i += 2 {
		var a, b any
		if old[i].Value != next[i].Value || old[i+1].Decode(&a) != nil || next[i+1].Decode(&b) != nil || !reflect.DeepEqual(a, b) {
			return false
		}
	}
	return true
}

func lastLine(node *yaml.Node, lines []string, indent int) int {
	for len(node.Content) > 0 {
		node = node.Content[len(node.Content)-1]
	}
	end := node.Line
	// A block scalar's line points to its header, even when folding
	// has removed line breaks from the decoded value.
	if node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		for end < len(lines) {
			line := lines[end]
			if strings.TrimSpace(line) != "" && len(line)-len(strings.TrimLeft(line, " ")) <= indent {
				break
			}
			end++
		}
	}
	return end
}

func render(source []byte, doc, entry, groups *yaml.Node, merged []*yaml.Node) ([]byte, error) {
	// Keep the original terminators outside the edited block.
	lines := strings.SplitAfter(string(source), "\n")
	for _, line := range lines {
		if strings.ContainsAny(strings.TrimSuffix(line, "\r\n"), "\r\u0085\u2028\u2029") {
			return nil, errors.New("unsupported YAML line break")
		}
	}
	indent := strings.Repeat(" ", entry.Content[0].Column-1)
	start := entry.Content[2].Line - 1
	end := start
	if groups.Line != 0 {
		for i := 0; i < len(entry.Content); i += 2 {
			if entry.Content[i+1] == groups {
				start = entry.Content[i].Line - 1
				break
			}
		}
		end = lastLine(groups, lines, len(indent))
	}
	if start < 0 || start >= len(lines) || end < start || end > len(lines) {
		return nil, errors.New("unsupported YAML layout")
	}
	newline := "\n"
	if strings.HasSuffix(lines[start], "\r\n") {
		newline = "\r\n"
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	groups.Content = merged
	groups.Style = 0
	if err := enc.Encode(groups); err != nil {
		return nil, err
	}
	block := []string{indent + "groups:"}
	for _, line := range strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		block = append(block, indent+"  "+line)
	}
	replacement := strings.Join(block, newline)
	if end < len(lines) || bytes.HasSuffix(source, []byte("\n")) {
		replacement += newline
	}
	output := append(lines[:start:start], replacement)
	output = append(output, lines[end:]...)
	result := []byte(strings.Join(output, ""))
	var expected, actual any
	if err := doc.Decode(&expected); err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(result, &actual); err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(expected, actual) {
		return nil, errors.New("unsupported YAML layout")
	}
	return result, nil
}
