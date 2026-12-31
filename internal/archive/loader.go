package archive

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Load reads schema.yaml, archive.yaml, people/*/*/data.yaml, and unclassified/index.yaml from root.
func Load(root string) (*Archive, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	a := &Archive{
		Root:       absRoot,
		People:     make(map[string]*Person),
		PersonDirs: make(map[string]string),
	}

	// 1. schema.yaml
	schemaBytes, err := os.ReadFile(filepath.Join(absRoot, "schema.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read schema.yaml: %w", err)
	}
	if err := yaml.Unmarshal(schemaBytes, &a.Schema); err != nil {
		return nil, fmt.Errorf("parse schema.yaml: %w", err)
	}

	// 2. archive.yaml (also extract branch order from YAML AST)
	cfgPath := filepath.Join(absRoot, "archive.yaml")
	if cfgBytes, err := os.ReadFile(cfgPath); err == nil {
		if err := yaml.Unmarshal(cfgBytes, &a.Config); err != nil {
			return nil, fmt.Errorf("parse archive.yaml: %w", err)
		}
		a.Config.BranchOrder = extractYAMLMapKeyOrder(cfgBytes, "branches")
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read archive.yaml: %w", err)
	}
	if a.Config.Branches == nil {
		a.Config.Branches = map[string]BranchConfig{}
	}

	// 3. people/
	peopleRoot := filepath.Join(absRoot, "people")
	if entries, err := os.ReadDir(peopleRoot); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				continue
			}
			pdir := filepath.Join(peopleRoot, name)
			directPath := filepath.Join(pdir, "data.yaml")
			if fileExists(directPath) {
				if err := loadPersonFile(a, directPath, filepath.ToSlash(filepath.Join("people", name)), name); err != nil {
					return nil, err
				}
				continue
			}
			subs, err := os.ReadDir(pdir)
			if err != nil {
				continue
			}
			sort.Slice(subs, func(i, j int) bool { return subs[i].Name() < subs[j].Name() })
			for _, sub := range subs {
				if !sub.IsDir() {
					continue
				}
				yp := filepath.Join(pdir, sub.Name(), "data.yaml")
				if !fileExists(yp) {
					continue
				}
				rel := filepath.ToSlash(filepath.Join("people", name, sub.Name()))
				fallbackID := name + "-" + sub.Name()
				if err := loadPersonFile(a, yp, rel, fallbackID); err != nil {
					return nil, err
				}
			}
		}
	}

	// 4. unclassified/index.yaml
	unclPath := filepath.Join(absRoot, "unclassified", "index.yaml")
	if unclBytes, err := os.ReadFile(unclPath); err == nil {
		if err := yaml.Unmarshal(unclBytes, &a.Unclassified); err != nil {
			return nil, fmt.Errorf("parse unclassified/index.yaml: %w", err)
		}
	}

	return a, nil
}

func loadPersonFile(a *Archive, path, relDir, fallbackID string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", relDir, err)
	}
	var p Person
	if err := yaml.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("parse %s/data.yaml: %w", relDir, err)
	}
	pid := p.ID
	if pid == "" {
		pid = fallbackID
	}
	a.People[pid] = &p
	a.PersonDirs[pid] = relDir
	return nil
}

func extractYAMLMapKeyOrder(data []byte, key string) []string {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == key && root.Content[i+1].Kind == yaml.MappingNode {
			m := root.Content[i+1]
			var keys []string
			for j := 0; j+1 < len(m.Content); j += 2 {
				keys = append(keys, m.Content[j].Value)
			}
			return keys
		}
	}
	return nil
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
