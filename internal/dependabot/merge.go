package dependabot

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"

	"github.com/clhuang224/.github/templates"
	"go.yaml.in/yaml/v3"
)

func merge(source []byte) ([]byte, error) {
	doc, entry, err := readConfig(source)
	if err != nil {
		return nil, err
	}
	_, defaults, err := readConfig(templates.Dependabot)
	if err != nil {
		return nil, err
	}
	shared := field(defaults, "groups")
	if shared == nil || shared.Kind != yaml.MappingNode {
		return nil, errors.New("invalid template groups")
	}
	groups, err := localGroups(entry)
	if err != nil {
		return nil, err
	}
	merged, err := mergeGroups(groups, shared)
	if err != nil {
		return nil, err
	}
	if sameGroups(groups.Content, merged) {
		return source, nil
	}
	if entry.Anchor != "" || groups.Anchor != "" {
		return nil, errors.New("cannot safely edit an anchored npm entry or groups mapping")
	}
	groups.Content = merged
	return encode(doc)
}

func readConfig(source []byte) (*yaml.Node, *yaml.Node, error) {
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	if err := decoder.Decode(&doc); err != nil {
		return nil, nil, err
	}
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		return nil, nil, errors.New("expected a single YAML document")
	}
	entry, err := rootNPM(&doc)
	return &doc, entry, err
}

// A YAML mapping stores its children as alternating keys and values.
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

func localGroups(entry *yaml.Node) (*yaml.Node, error) {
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
	return groups, nil
}

func mergeGroups(groups, shared *yaml.Node) ([]*yaml.Node, error) {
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
	return append(merged, shared.Content...), nil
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

func encode(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	// Replacing a group can remove an anchor used elsewhere.
	result := buf.Bytes()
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
