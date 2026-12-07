package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

// The node configuration (docs/node-config-spec.md in motoss, version
// 1.1): one file that momail, motoss, moread and avocado read. avocado
// reads node, paths and the bbs section, turned into its own layout,
// which is then loaded as avocado.yaml is.

var nodeSections = map[string]bool{"node": true, "paths": true, "links": true, "mailer": true, "tosser": true, "reader": true, "bbs": true}

// IsNode reports whether data is a node configuration: a top-level "node".
func IsNode(data []byte) bool {
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) == 0 {
		return false
	}
	return valueOf(doc.Content[0], "node") != nil
}

// FromNode turns a node configuration, read from path, into avocado's own
// configuration.
func FromNode(data []byte, path string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("not a node configuration")
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if k := root.Content[i].Value; !nodeSections[k] {
			return nil, fmt.Errorf("line %d: unknown section %q (node, paths, links, mailer, tosser, reader, bbs)", root.Content[i].Line, k)
		}
	}
	node := valueOf(root, "node")
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, errors.New("node: not a mapping")
	}
	paths, bbs := valueOf(root, "paths"), valueOf(root, "bbs")
	if bbs != nil && bbs.Kind != yaml.MappingNode {
		return nil, errors.New("bbs: not a mapping")
	}
	dir := filepath.Dir(path)

	out := &yaml.Node{Kind: yaml.MappingNode}
	for _, k := range []string{"name", "sysop", "location"} {
		if v := valueOf(node, k); v != nil {
			setKey(out, k, v)
		}
	}
	if as := valueOf(node, "addresses"); as != nil && as.Kind == yaml.SequenceNode && len(as.Content) > 0 {
		setKey(out, "address", as.Content[0])
		setKey(out, "addresses", as)
	}
	if v := valueOf(paths, "message_base"); v != nil && v.Value != "" {
		p := v.Value
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		setKey(out, "message_base", scalar(p))
	}
	// The toss after posting: momail's API when it serves one, and the
	// poke flag momail watches (moread's: one flag, one toss).
	if v := valueOf(paths, "flags"); v != nil && v.Value != "" {
		p := v.Value
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		setKey(out, "poke", scalar(filepath.Join(p, "moread.poke")))
	}
	ml := &yaml.Node{Kind: yaml.MappingNode}
	mailer := valueOf(root, "mailer")
	if port := valueOf(mailer, "api_port"); port != nil && port.Value != "" && port.Value != "0" {
		setKey(ml, "url", scalar("http://127.0.0.1:"+port.Value))
		if tok := valueOf(mailer, "api_token"); tok != nil {
			setKey(ml, "token", tok)
		}
	}
	// File areas: motoss's file echoes that keep their files (in their
	// path, or file_base/<tag in lower case>), then the bbs section's own,
	// which replace an echo of the same tag.
	fileAreas := echoFileAreas(valueOf(root, "tosser"), dir)
	if own := valueOf(bbs, "file_areas"); own != nil && own.Kind == yaml.SequenceNode {
		for _, a := range own.Content {
			tag := valueOf(a, "tag")
			replaced := false
			for i, e := range fileAreas.Content {
				if t := valueOf(e, "tag"); tag != nil && t != nil && strings.EqualFold(t.Value, tag.Value) {
					fileAreas.Content[i] = a
					replaced = true
					break
				}
			}
			if !replaced {
				fileAreas.Content = append(fileAreas.Content, a)
			}
		}
	}
	if len(fileAreas.Content) > 0 {
		setKey(out, "file_areas", fileAreas)
	}
	// The bbs section wins, key by key, in mailer too (bbs.mailer.url
	// alone, the mailer's name in Docker, keeps the token). Its relative
	// paths are taken from the file's folder, as the shared ones are.
	if bbs != nil {
		for i := 0; i+1 < len(bbs.Content); i += 2 {
			k, v := bbs.Content[i].Value, bbs.Content[i+1]
			if k == "file_areas" {
				continue // merged above
			}
			if k == "mailer" && v.Kind == yaml.MappingNode {
				for j := 0; j+1 < len(v.Content); j += 2 {
					setKey(ml, v.Content[j].Value, v.Content[j+1])
				}
				continue
			}
			setKey(out, k, v)
		}
	}
	if len(ml.Content) > 0 {
		setKey(out, "mailer", ml)
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// echoFileAreas are the file areas of motoss's file echoes, as avocado's
// file_areas: passthrough areas keep no files and are left out.
func echoFileAreas(tosser *yaml.Node, dir string) *yaml.Node {
	out := &yaml.Node{Kind: yaml.SequenceNode}
	base := ""
	if v := valueOf(valueOf(tosser, "paths"), "file_base"); v != nil && v.Value != "" {
		base = v.Value
		if !filepath.IsAbs(base) {
			base = filepath.Join(dir, base)
		}
	}
	areas := valueOf(tosser, "file_areas")
	if areas == nil || areas.Kind != yaml.SequenceNode {
		return out
	}
	for _, a := range areas.Content {
		tag := valueOf(a, "tag")
		if tag == nil || tag.Value == "" {
			continue
		}
		if pt := valueOf(a, "passthrough"); pt != nil && pt.Value == "true" {
			continue
		}
		path := ""
		if v := valueOf(a, "path"); v != nil && v.Value != "" {
			path = v.Value
			if !filepath.IsAbs(path) {
				path = filepath.Join(dir, path)
			}
		} else if base != "" {
			path = filepath.Join(base, strings.ToLower(tag.Value))
		} else {
			continue // motoss refuses it too
		}
		m := &yaml.Node{Kind: yaml.MappingNode}
		setKey(m, "tag", tag)
		if v := valueOf(a, "description"); v != nil {
			setKey(m, "description", v)
		}
		setKey(m, "path", scalar(path))
		out.Content = append(out.Content, m)
	}
	return out
}

func valueOf(m *yaml.Node, key string) *yaml.Node {
	if m == nil {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func scalar(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: v} }

func setKey(m *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = v
			return
		}
	}
	m.Content = append(m.Content, scalar(key), v)
}

// Find says which configuration file to use when none is given with -c:
// AVOCADO_CONFIG, FTN_CONFIG, avocado.yaml in the current directory, then
// the node configuration in the user's and the system's configuration
// folder.
func Find() (string, error) {
	for _, env := range []string{"AVOCADO_CONFIG", "FTN_CONFIG"} {
		if p := os.Getenv(env); p != "" {
			return p, nil
		}
	}
	for _, p := range append([]string{"avocado.yaml"}, NodePlaces()...) {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("no configuration: give one with -c, or create avocado.yaml here or %s", NodePlaces()[0])
}

// NodePlaces are where the node configuration is looked for.
func NodePlaces() []string {
	var out []string
	if runtime.GOOS == "windows" {
		if d := os.Getenv("APPDATA"); d != "" {
			out = append(out, filepath.Join(d, "ftn", "node.yaml"))
		}
		return out
	}
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		out = append(out, filepath.Join(d, "ftn", "node.yaml"))
	} else if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, ".config", "ftn", "node.yaml"))
	}
	return append(out, "/etc/ftn/node.yaml")
}
