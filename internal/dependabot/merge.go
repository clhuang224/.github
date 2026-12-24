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
	groups := field(entry, "groups")
	if groups == nil {
		groups = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "groups"}
		entry.Content = append(entry.Content, key, groups)
	}
	if groups.Kind != yaml.MappingNode {
		return nil, errors.New("expected a groups mapping")
	}
	merged, err := mergeGroups(groups, shared)
	if err != nil {
		return nil, err
	}
	if sameGroups(groups.Content, merged) {
		return source, nil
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
	if err := validateYAML(&doc); err != nil {
		return nil, nil, err
	}
	entry, err := rootNPM(&doc)
	return &doc, entry, err
}

func validateYAML(node *yaml.Node) error {
	if node.Anchor != "" || node.Kind == yaml.AliasNode || node.ShortTag() == "!!merge" {
		return fmt.Errorf("line %d: YAML anchors, aliases and merge keys are unsupported", node.Line)
	}
	for _, child := range node.Content {
		if err := validateYAML(child); err != nil {
			return err
		}
	}
	return nil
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
		var update struct {
			Ecosystem string `yaml:"package-ecosystem"`
			Directory string `yaml:"directory"`
		}
		if err := entry.Decode(&update); err != nil {
			return nil, err
		}
		if update.Ecosystem != "npm" || update.Directory != "/" {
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

func mergeGroups(groups, shared *yaml.Node) ([]*yaml.Node, error) {
	var merged []*yaml.Node
	for i := 0; i < len(groups.Content); i += 2 {
		key, rule := groups.Content[i], groups.Content[i+1]
		if field(shared, key.Value) == nil {
			merged = append(merged, key, rule)
			continue
		}
		var group struct {
			AppliesTo string `yaml:"applies-to"`
		}
		if err := rule.Decode(&group); err != nil {
			return nil, err
		}
		if group.AppliesTo == "security-updates" {
			return nil, fmt.Errorf("security group conflicts with %q", key.Value)
		}
	}
	return append(merged, shared.Content...), nil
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
	// Formatting may change, but the encoded settings must match the edited document.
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
