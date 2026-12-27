package uci

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config represents a parsed OpenWrt UCI configuration file.
type Config struct {
	Package  string
	Sections []Section
}

// Section represents a single UCI config section.
type Section struct {
	Type      string
	Name      string
	Anonymous bool
	Options   map[string]string
	Lists     map[string][]string
	order     []string
}

// Linear scan is intentional for small UCI sections; if sections ever hold many keys,
// avoid scanning by checking s.Options/s.Lists before appending or maintaining an index map.
func (s *Section) trackOrder(key string) {
	for _, existing := range s.order {
		if existing == key {
			return
		}
	}
	s.order = append(s.order, key)
}

func isEmptyOption(s *Section, key string) bool {
	if _, inLists := s.Lists[key]; inLists {
		return false
	}
	v, inOpts := s.Options[key]
	return inOpts && v == ""
}

// ParseFile reads and parses a UCI configuration file at path.
func ParseFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read uci file %q: %w", path, err)
	}
	return Parse(data)
}

// ParseString parses UCI configuration text.
func ParseString(input string) (*Config, error) {
	return Parse([]byte(input))
}

// Parse parses OpenWrt UCI configuration bytes into generic sections, options, and lists.
func Parse(data []byte) (*Config, error) {
	src := strings.ReplaceAll(string(data), "\r\n", "\n")
	cfg := &Config{}
	byName := make(map[string]int)
	current := -1
	created := 0

	l := &lexer{src: src, line: 1}
	for {
		tokens, startLine, err := l.readStatement()
		if err != nil {
			return nil, err
		}
		if len(tokens) == 0 {
			break
		}

		directive := tokens[0]
		switch directive {
		case "package":
			if len(tokens) != 2 {
				return nil, fmt.Errorf("uci line %d: package expects 1 argument, got %d", startLine, len(tokens)-1)
			}
			cfg.Package = tokens[1]

		case "config":
			if len(tokens) < 2 || len(tokens) > 3 {
				return nil, fmt.Errorf("uci line %d: config expects 1 or 2 arguments, got %d", startLine, len(tokens)-1)
			}
			if len(tokens) == 2 || tokens[2] == "" {
				created++
				sec := Section{
					Type:      tokens[1],
					Name:      anonymousSectionName(created, tokens[1]),
					Anonymous: true,
					Options:   make(map[string]string),
					Lists:     make(map[string][]string),
				}
				cfg.Sections = append(cfg.Sections, sec)
				current = len(cfg.Sections) - 1
				break
			}
			// Merge repeated named sections into the first occurrence, matching libuci.
			name := tokens[2]
			if idx, ok := byName[name]; ok {
				cfg.Sections[idx].Type = tokens[1]
				current = idx
				break
			}
			created++
			sec := Section{
				Type:    tokens[1],
				Name:    name,
				Options: make(map[string]string),
				Lists:   make(map[string][]string),
			}
			cfg.Sections = append(cfg.Sections, sec)
			current = len(cfg.Sections) - 1
			byName[name] = current

		case "option":
			if current < 0 {
				return nil, fmt.Errorf("uci line %d: option outside config section", startLine)
			}
			if len(tokens) != 2 && len(tokens) != 3 {
				return nil, fmt.Errorf("uci line %d: option expects 1 or 2 arguments, got %d", startLine, len(tokens)-1)
			}
			key := tokens[1]
			val := ""
			if len(tokens) == 3 {
				val = tokens[2]
			}
			sec := &cfg.Sections[current]
			_, inOpts := sec.Options[key]
			_, inLists := sec.Lists[key]
			if (inOpts || inLists) && val == "" {
				// libuci ignores empty option assignments when a value already exists.
				continue
			}
			if isEmptyOption(sec, key) {
				// Previous empty option was ignored by libuci; place key at its real position.
				sec.Delete(key)
			}
			delete(sec.Lists, key)
			sec.Options[key] = val
			sec.trackOrder(key)

		case "list":
			if current < 0 {
				return nil, fmt.Errorf("uci line %d: list outside config section", startLine)
			}
			if len(tokens) != 2 && len(tokens) != 3 {
				return nil, fmt.Errorf("uci line %d: list expects 1 or 2 arguments, got %d", startLine, len(tokens)-1)
			}
			key := tokens[1]
			val := ""
			if len(tokens) == 3 {
				val = tokens[2]
			}
			sec := &cfg.Sections[current]
			if isEmptyOption(sec, key) {
				sec.Delete(key)
			} else if prev, exists := sec.Options[key]; exists {
				delete(sec.Options, key)
				sec.Lists[key] = append(sec.Lists[key], prev)
			}
			sec.Lists[key] = append(sec.Lists[key], val)
			sec.trackOrder(key)

		default:
			return nil, fmt.Errorf("uci line %d: unknown directive %q", startLine, directive)
		}
	}

	return cfg, nil
}

// Section returns the first named section matching name.
func (c *Config) Section(name string) (*Section, bool) {
	if c == nil || name == "" {
		return nil, false
	}
	for i := range c.Sections {
		if !c.Sections[i].Anonymous && c.Sections[i].Name == name {
			return &c.Sections[i], true
		}
	}
	return nil, false
}

// SectionsByType returns copies of all sections matching sectionType in file order.
func (c *Config) SectionsByType(sectionType string) []Section {
	if c == nil {
		return nil
	}
	var out []Section
	for _, s := range c.Sections {
		if s.Type == sectionType {
			out = append(out, s)
		}
	}
	return out
}

// Get returns the value of option key and whether it was present.
func (s *Section) Get(key string) (string, bool) {
	if s == nil {
		return "", false
	}
	v, ok := s.Options[key]
	return v, ok
}

// GetOr returns option key if present, otherwise fallback.
func (s *Section) GetOr(key, fallback string) string {
	if v, ok := s.Get(key); ok {
		return v
	}
	return fallback
}

// GetTrimmedOr returns the trimmed value of option key if present and non-empty, otherwise fallback.
func (s *Section) GetTrimmedOr(key, fallback string) string {
	if v, ok := s.Get(key); ok {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return fallback
}

// GetList returns the values of list key, or nil if absent.
func (s *Section) GetList(key string) []string {
	if s == nil {
		return nil
	}
	return s.Lists[key]
}

// GetListOrFields returns whitespace-split tokens from list key, falling back to option key.
func (s *Section) GetListOrFields(key string) []string {
	if list := s.GetList(key); len(list) > 0 {
		out := make([]string, 0, len(list))
		for _, item := range list {
			out = append(out, strings.Fields(item)...)
		}
		return out
	}
	if val, ok := s.Get(key); ok && strings.TrimSpace(val) != "" {
		return strings.Fields(val)
	}
	return nil
}

// anonymousSectionName computes libuci's synthetic section ID (uci_fixup_section):
// "cfg", 1-based created section number in hex, and 16 bits of the DJB2 hash of sectionType.
func anonymousSectionName(number int, sectionType string) string {
	hash := uint32(5381)
	for _, b := range []byte(sectionType) {
		hash = hash*33 + uint32(b)
	}
	return fmt.Sprintf("cfg%02x%04x", number, (hash&0x7fffffff)%65536)
}

// GetBool parses a UCI boolean option matching OpenWrt's config_get_bool
// (exact lowercase 1/true/yes/on/enabled or 0/false/no/off/disabled).
func (s *Section) GetBool(key string) (bool, error) {
	raw, ok := s.Get(key)
	if !ok {
		return false, fmt.Errorf("uci option %q not found", key)
	}
	switch raw {
	case "1", "true", "yes", "on", "enabled":
		return true, nil
	case "0", "false", "no", "off", "disabled":
		return false, nil
	default:
		return false, fmt.Errorf("uci option %q: invalid bool %q", key, raw)
	}
}

// GetBoolOr parses option key as a boolean, returning fallback if absent, empty, or invalid.
func (s *Section) GetBoolOr(key string, fallback bool) bool {
	if v, ok := s.Get(key); !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	b, err := s.GetBool(key)
	if err != nil {
		return fallback
	}
	return b
}

// GetBoolPtr parses option key as a boolean, returning nil if absent, empty, or invalid.
func (s *Section) GetBoolPtr(key string) *bool {
	if v, ok := s.Get(key); !ok || strings.TrimSpace(v) == "" {
		return nil
	}
	b, err := s.GetBool(key)
	if err != nil {
		return nil
	}
	return &b
}

// GetInt parses a base-10 integer option.
func (s *Section) GetInt(key string) (int, error) {
	raw, ok := s.Get(key)
	if !ok {
		return 0, fmt.Errorf("uci option %q not found", key)
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("uci option %q: invalid int %q: %w", key, raw, err)
	}
	return n, nil
}

// GetIntOr parses option key as a base-10 integer, returning fallback if absent, empty, or invalid.
func (s *Section) GetIntOr(key string, fallback int) int {
	if v, ok := s.Get(key); !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	n, err := s.GetInt(key)
	if err != nil {
		return fallback
	}
	return n
}

// GetIntPtr parses option key as a base-10 integer, returning nil if absent, empty, or invalid.
func (s *Section) GetIntPtr(key string) *int {
	if v, ok := s.Get(key); !ok || strings.TrimSpace(v) == "" {
		return nil
	}
	n, err := s.GetInt(key)
	if err != nil {
		return nil
	}
	return &n
}

type lexer struct {
	src  string
	pos  int
	line int
}

func (l *lexer) readStatement() ([]string, int, error) {
	for {
		l.skipSpacesAndComments()
		if l.pos >= len(l.src) {
			return nil, l.line, nil
		}
		if l.src[l.pos] == '\n' {
			l.pos++
			l.line++
			continue
		}
		break
	}

	startLine := l.line
	var tokens []string

	for l.pos < len(l.src) {
		l.skipHorizontalSpace()
		if l.pos >= len(l.src) {
			break
		}
		ch := l.src[l.pos]
		if ch == '\n' {
			l.pos++
			l.line++
			if len(tokens) > 0 {
				break
			}
			continue
		}
		if ch == ';' {
			l.pos++
			if len(tokens) > 0 {
				break
			}
			continue
		}
		if ch == '#' {
			l.skipToLineEnd()
			continue
		}
		if ch == '\\' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
			l.pos += 2
			l.line++
			continue
		}

		tok, err := l.readToken()
		if err != nil {
			return nil, startLine, err
		}
		tokens = append(tokens, tok)
	}

	return tokens, startLine, nil
}

func (l *lexer) readToken() (string, error) {
	var b strings.Builder

	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		switch ch {
		case ' ', '\t', '\r', '\n', ';', '#':
			return b.String(), nil
		case '\'':
			if err := l.readSingleQuoted(&b); err != nil {
				return "", err
			}
		case '"':
			if err := l.readDoubleQuoted(&b); err != nil {
				return "", err
			}
		case '\\':
			if l.pos+1 >= len(l.src) {
				b.WriteByte('\\')
				l.pos++
				continue
			}
			next := l.src[l.pos+1]
			if next == '\n' {
				l.pos += 2
				l.line++
				continue
			}
			b.WriteByte(next)
			l.pos += 2
		default:
			b.WriteByte(ch)
			l.pos++
		}
	}

	return b.String(), nil
}

func (l *lexer) readSingleQuoted(b *strings.Builder) error {
	startLine := l.line
	l.pos++ // skip opening '\''
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		l.pos++
		if ch == '\'' {
			return nil
		}
		if ch == '\n' {
			l.line++
		}
		b.WriteByte(ch)
	}
	return fmt.Errorf("uci line %d: unterminated single-quoted string", startLine)
}

func (l *lexer) readDoubleQuoted(b *strings.Builder) error {
	startLine := l.line
	l.pos++ // skip opening '"'
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		l.pos++
		if ch == '"' {
			return nil
		}
		if ch == '\\' {
			if l.pos >= len(l.src) {
				return fmt.Errorf("uci line %d: unterminated escape sequence", l.line)
			}
			next := l.src[l.pos]
			l.pos++
			switch next {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '\n':
				l.line++
			default:
				b.WriteByte(next)
			}
			continue
		}
		if ch == '\n' {
			l.line++
		}
		b.WriteByte(ch)
	}
	return fmt.Errorf("uci line %d: unterminated double-quoted string", startLine)
}

func (l *lexer) skipSpacesAndComments() {
	for l.pos < len(l.src) {
		l.skipHorizontalSpace()
		if l.pos < len(l.src) && l.src[l.pos] == '#' {
			l.skipToLineEnd()
			continue
		}
		break
	}
}

func (l *lexer) skipHorizontalSpace() {
	for l.pos < len(l.src) {
		switch l.src[l.pos] {
		case ' ', '\t', '\r':
			l.pos++
		default:
			return
		}
	}
}

func (l *lexer) skipToLineEnd() {
	for l.pos < len(l.src) && l.src[l.pos] != '\n' {
		l.pos++
	}
}
