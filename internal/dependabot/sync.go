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
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return false, errors.New("expected .github to be a directory")
	}
	var path string
	for _, name := range []string{"dependabot.yml", "dependabot.yaml"} {
		candidate := filepath.Join(dir, name)
		info, err := os.Lstat(candidate)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return false, err
		}
		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("expected a regular file: %s", candidate)
		}
		if path != "" {
			return false, errors.New("found both dependabot.yml and dependabot.yaml")
		}
		path = candidate
	}
	result := templates.Dependabot
	if path != "" {
		source, err := os.ReadFile(path)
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
	return true, os.WriteFile(path, result, 0644)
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
		groups = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		entry.Content = append(entry.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "groups"}, groups)
	}
	if groups.Kind != yaml.MappingNode {
		return nil, errors.New("expected a groups mapping")
	}
	var merged []*yaml.Node
	for i := 0; i < len(groups.Content); i += 2 {
		key, value := groups.Content[i], groups.Content[i+1]
		if field(shared, key.Value) != nil {
			if applies := field(value, "applies-to"); applies != nil && applies.Value == "security-updates" {
				return nil, fmt.Errorf("security group conflicts with %q", key.Value)
			}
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
	end := lastLine(groups)
	groups.Content = merged
	return render(source, &doc, entry, groups, end)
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

func lastLine(node *yaml.Node) int {
	for len(node.Content) > 0 {
		node = node.Content[len(node.Content)-1]
	}
	return node.Line
}

func render(source []byte, doc, entry, groups *yaml.Node, end int) ([]byte, error) {
	newline := "\n"
	if bytes.Contains(source, []byte("\r\n")) {
		newline = "\r\n"
	}
	lines := strings.Split(string(source), newline)
	indent := strings.Repeat(" ", entry.Content[0].Column-1)
	start := entry.Content[2].Line - 1
	if groups.Line == 0 {
		end = start
	} else {
		for i := 0; i < len(entry.Content); i += 2 {
			if entry.Content[i+1] == groups {
				start = entry.Content[i].Line - 1
			}
		}
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	groups.Style = 0
	if err := enc.Encode(groups); err != nil {
		return nil, err
	}
	block := []string{indent + "groups:"}
	for _, line := range strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n") {
		block = append(block, indent+"  "+line)
	}
	output := append(lines[:start:start], block...)
	output = append(output, lines[end:]...)
	result := []byte(strings.Join(output, newline))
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
