package uci

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var identPattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// Set sets an option key to value while preserving key position if already present.
func (s *Section) Set(key, value string) {
	if s.Options == nil {
		s.Options = make(map[string]string)
	}
	delete(s.Lists, key)
	s.Options[key] = value
	s.trackOrder(key)
}

// SetList sets a list key to values while preserving key position.
// Passing an empty slice deletes the key.
func (s *Section) SetList(key string, values []string) {
	if len(values) == 0 {
		s.Delete(key)
		return
	}
	if s.Lists == nil {
		s.Lists = make(map[string][]string)
	}
	delete(s.Options, key)
	s.Lists[key] = append([]string(nil), values...)
	s.trackOrder(key)
}

// Delete removes key from Options, Lists, and the recorded key order.
func (s *Section) Delete(key string) {
	delete(s.Options, key)
	delete(s.Lists, key)
	for i, existing := range s.order {
		if existing == key {
			s.order = append(s.order[:i:i], s.order[i+1:]...)
			break
		}
	}
}

// Format serializes c in canonical OpenWrt UCI export syntax, preserving section
// and option order. Empty single options are omitted (matching libuci); list items
// are preserved verbatim. All values are single-quoted with safe escaping.
func (c *Config) Format() ([]byte, error) {
	if c == nil {
		return nil, nil
	}
	var b strings.Builder
	if c.Package != "" {
		if err := validateIdent("package", c.Package); err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "package %s\n", c.Package)
		if len(c.Sections) > 0 {
			b.WriteByte('\n')
		}
	}

	for i := range c.Sections {
		sec := &c.Sections[i]
		if i > 0 {
			b.WriteByte('\n')
		}
		if err := validateIdent("section type", sec.Type); err != nil {
			return nil, err
		}
		if sec.Anonymous {
			fmt.Fprintf(&b, "config %s\n", sec.Type)
		} else {
			if err := validateIdent("section name", sec.Name); err != nil {
				return nil, err
			}
			fmt.Fprintf(&b, "config %s %s\n", sec.Type, quote(sec.Name))
		}

		for _, key := range orderedKeys(sec) {
			if err := validateIdent("option key", key); err != nil {
				return nil, err
			}
			if list, ok := sec.Lists[key]; ok {
				for _, val := range list {
					fmt.Fprintf(&b, "\tlist %s %s\n", key, quote(val))
				}
				continue
			}
			if val, ok := sec.Options[key]; ok && val != "" {
				fmt.Fprintf(&b, "\toption %s %s\n", key, quote(val))
			}
		}
	}
	return []byte(b.String()), nil
}

func orderedKeys(s *Section) []string {
	seen := make(map[string]struct{}, len(s.Options)+len(s.Lists))
	keys := make([]string, 0, len(s.Options)+len(s.Lists))
	for _, k := range s.order {
		if _, inOpts := s.Options[k]; !inOpts {
			if _, inLists := s.Lists[k]; !inLists {
				continue
			}
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		keys = append(keys, k)
	}
	// Include any keys written directly into Options or Lists maps in deterministic order.
	var extra []string
	for k := range s.Options {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			extra = append(extra, k)
		}
	}
	for k := range s.Lists {
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	return append(keys, extra...)
}

func validateIdent(kind, value string) error {
	if !identPattern.MatchString(value) {
		return fmt.Errorf("invalid uci %s %q", kind, value)
	}
	return nil
}

func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}
