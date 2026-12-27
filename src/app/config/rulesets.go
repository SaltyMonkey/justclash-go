package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

var (
	rulesetReadableNamePattern = regexp.MustCompile(`^[a-zA-Z\x{0410}-\x{044f}\x{0451}\x{0401}0-9_\s-]+$`)
	rulesetLocalUnsafeChars    = regexp.MustCompile(`[\s"'` + "`" + `$;&|<>\\]`)
	rulesetDomainExts          = []string{".mrs", ".txt", ".list", ".lst", ".yaml", ".yml"}
	rulesetIPCIDRExts          = []string{".txt", ".list", ".lst"}
)

// RulesetEntry matches the JSON object schema shared by JustClash and LuCI rulesets files.
type RulesetEntry struct {
	Name   string `json:"name"`
	ID     string `json:"id"`
	Type   string `json:"type"`
	Format string `json:"format"`
	URL    string `json:"url"`
	Auth   string `json:"auth,omitempty"`
}

// RulesetCatalogItem pairs a ruleset entry with its catalog source ("builtin" or "user").
type RulesetCatalogItem struct {
	Source string
	Entry  RulesetEntry
}

// InferRulesetFormat mirrors luci-app-justclash lib/rulesets.js format inference.
func InferRulesetFormat(ruleType, location string) string {
	if ruleType == "ipcidr" {
		return "text"
	}
	path := location
	if hasHTTPScheme(location) {
		if u, err := url.Parse(location); err == nil {
			path = u.Path
		} else {
			path = ""
		}
	}
	lowerPath := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lowerPath, ".txt"), strings.HasSuffix(lowerPath, ".list"), strings.HasSuffix(lowerPath, ".lst"):
		return "text"
	case strings.HasSuffix(lowerPath, ".yaml"), strings.HasSuffix(lowerPath, ".yml"):
		return "yaml"
	default:
		return "mrs"
	}
}

// ValidateRulesetEntry validates a user ruleset entry using the same rules as LuCI.
func ValidateRulesetEntry(entry RulesetEntry) error {
	name := strings.TrimSpace(entry.Name)
	if name == "" {
		return errors.New("readable name (--name) is required")
	}
	if !rulesetReadableNamePattern.MatchString(name) {
		return errors.New("readable name may contain only letters, digits, spaces, underscores, and dashes")
	}

	id := strings.TrimSpace(entry.ID)
	if !namePattern.MatchString(id) {
		return errors.New("id (--id) must contain 1-64 ASCII letters, digits, underscores, or dashes")
	}

	ruleType := strings.TrimSpace(entry.Type)
	if ruleType != "domain" && ruleType != "ipcidr" {
		return fmt.Errorf("unsupported ruleset type %q (expected domain or ipcidr)", ruleType)
	}

	if err := validateRulesetLocation(strings.TrimSpace(entry.URL), ruleType); err != nil {
		return err
	}

	auth := strings.TrimSpace(entry.Auth)
	if len(auth) > policy.MaxRulesetAuthLen {
		return fmt.Errorf("auth header must not exceed %d characters", policy.MaxRulesetAuthLen)
	}
	if hasASCIIControl(auth) {
		return errors.New("auth header cannot contain control characters")
	}
	return nil
}

func validateRulesetLocation(loc, ruleType string) error {
	if loc == "" {
		return errors.New("URL or local path (--url) is required")
	}
	if len(loc) > policy.MaxRulesetLocationLen {
		return fmt.Errorf("URL/local path must not exceed %d characters", policy.MaxRulesetLocationLen)
	}
	if hasASCIIControl(loc) {
		return errors.New("URL/local path cannot contain control characters")
	}

	if hasHTTPScheme(loc) {
		u, err := url.Parse(loc)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil {
			return errors.New("use an HTTPS URL without embedded credentials")
		}
		if ruleType == "ipcidr" && !hasAnySuffix(u.Path, rulesetIPCIDRExts) {
			return errors.New("IP CIDR ruleset URL must end with .txt, .list, or .lst")
		}
		return nil
	}

	if !strings.HasPrefix(loc, "/") {
		return errors.New("URL/local path must be an HTTPS URL or an absolute path")
	}
	if strings.Contains(loc, "//") || hasDotSegment(loc) || rulesetLocalUnsafeChars.MatchString(loc) {
		return errors.New("local path contains unsafe characters or path segments")
	}

	allowed := rulesetDomainExts
	if ruleType == "ipcidr" {
		allowed = rulesetIPCIDRExts
	}
	if !hasAnySuffix(loc, allowed) {
		if ruleType == "domain" {
			return errors.New("domain ruleset local path must end with .mrs, .txt, .list, .lst, .yaml, or .yml")
		}
		return errors.New("IP CIDR ruleset local path must end with .txt, .list, or .lst")
	}
	return nil
}

// LoadRulesetCatalog loads required built-in rulesets and optional user rulesets into a single slice.
func LoadRulesetCatalog(builtInPath, userPath string) ([]RulesetEntry, error) {
	return RulesetSnapshot(nil).LoadCatalog(builtInPath, userPath)
}

// RulesetSnapshot holds the user files read during one reconcile, including missing files.
type RulesetSnapshot map[string]rulesetFile

type rulesetFile struct {
	entries []RulesetEntry
	digest  string
}

func SnapshotRulesets(paths ...string) (RulesetSnapshot, error) {
	files := make(RulesetSnapshot, len(paths))
	for _, path := range paths {
		if _, ok := files[path]; ok {
			continue
		}
		h := sha256.New()
		entries, err := readRulesetsFile(path, h)
		if errors.Is(err, os.ErrNotExist) {
			files[path] = rulesetFile{}
			continue
		}
		if err != nil {
			return nil, err
		}
		files[path] = rulesetFile{entries: entries, digest: hex.EncodeToString(h.Sum(nil))}
	}
	return files, nil
}

func (files RulesetSnapshot) Digest(path string) (string, error) {
	file, ok := files[path]
	if !ok {
		return fsutil.SHA256File(path)
	}
	if file.digest == "" {
		return "", os.ErrNotExist
	}
	return file.digest, nil
}

func (files RulesetSnapshot) Entries(path string) []RulesetEntry {
	return files[path].entries
}

func (files RulesetSnapshot) LoadCatalog(builtInPath, userPath string) ([]RulesetEntry, error) {
	builtIn, err := ReadRulesetsFile(builtInPath, false)
	if err != nil {
		return nil, err
	}
	if user, ok := files[userPath]; ok {
		return append(builtIn, user.entries...), nil
	}
	user, err := ReadRulesetsFile(userPath, true)
	if err != nil {
		return nil, err
	}
	return append(builtIn, user...), nil
}

// ListRulesets loads built-in and user rulesets from JSON files and labels each entry by source.
func ListRulesets(builtInPath, userPath string) ([]RulesetCatalogItem, error) {
	builtIn, err := ReadRulesetsFile(builtInPath, false)
	if err != nil {
		return nil, err
	}
	user, err := ReadRulesetsFile(userPath, true)
	if err != nil {
		return nil, err
	}
	items := make([]RulesetCatalogItem, 0, len(builtIn)+len(user))
	for _, e := range builtIn {
		items = append(items, RulesetCatalogItem{Source: "builtin", Entry: e})
	}
	for _, e := range user {
		items = append(items, RulesetCatalogItem{Source: "user", Entry: e})
	}
	return items, nil
}

// AddUserRuleset validates entry, rejects duplicate IDs against both catalogs,
// and atomically saves userPath with mode 0600.
func AddUserRuleset(builtInPath, userPath string, entry RulesetEntry) (RulesetEntry, error) {
	normalized := RulesetEntry{
		Name: strings.TrimSpace(entry.Name),
		ID:   strings.TrimSpace(entry.ID),
		Type: strings.TrimSpace(entry.Type),
		URL:  strings.TrimSpace(entry.URL),
		Auth: strings.TrimSpace(entry.Auth),
	}
	if err := ValidateRulesetEntry(normalized); err != nil {
		return RulesetEntry{}, err
	}
	normalized.Format = InferRulesetFormat(normalized.Type, normalized.URL)

	builtIn, err := ReadRulesetsFile(builtInPath, true)
	if err != nil {
		return RulesetEntry{}, err
	}
	for _, existing := range builtIn {
		if existing.ID == normalized.ID {
			return RulesetEntry{}, fmt.Errorf("ruleset id %q already exists in built-in catalog", normalized.ID)
		}
	}

	user, err := ReadRulesetsFile(userPath, true)
	if err != nil {
		return RulesetEntry{}, err
	}
	for _, existing := range user {
		if existing.ID == normalized.ID {
			return RulesetEntry{}, fmt.Errorf("ruleset id %q already exists in user catalog", normalized.ID)
		}
	}

	user = append(user, normalized)
	if err := writeRulesetsFile(userPath, user); err != nil {
		return RulesetEntry{}, err
	}
	return normalized, nil
}

// RemoveUserRuleset deletes the entry matching id from userPath and saves atomically with mode 0600.
func RemoveUserRuleset(userPath, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("ruleset id is required")
	}
	user, err := ReadRulesetsFile(userPath, false)
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(user, func(e RulesetEntry) bool { return e.ID == id })
	if idx < 0 {
		return fmt.Errorf("user ruleset %q not found", id)
	}
	user = slices.Delete(user, idx, idx+1)
	return writeRulesetsFile(userPath, user)
}

// ReadRulesetsFile decodes a ruleset catalog JSON array from path.
// When allowMissing is true, a missing file returns an empty non-nil slice.
func ReadRulesetsFile(path string, allowMissing bool) ([]RulesetEntry, error) {
	items, err := readRulesetsFile(path, nil)
	if allowMissing && errors.Is(err, os.ErrNotExist) {
		return []RulesetEntry{}, nil
	}
	return items, err
}

func readRulesetsFile(path string, digest io.Writer) ([]RulesetEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open rulesets %q: %w", path, err)
	}
	defer f.Close()
	var r io.Reader = f
	if digest != nil {
		r = io.TeeReader(f, digest)
	}
	rawItems, err := jsonutil.DecodeReader[[]*RulesetEntry](r)
	if err != nil {
		return nil, fmt.Errorf("read rulesets %q: %w", path, err)
	}
	if rawItems == nil {
		return nil, fmt.Errorf("decode rulesets %q: expected JSON array, got null", path)
	}
	items := make([]RulesetEntry, len(rawItems))
	for i, item := range rawItems {
		if item == nil {
			return nil, fmt.Errorf("decode rulesets %q: entry %d is null", path, i)
		}
		items[i] = *item
	}
	return items, nil
}

func writeRulesetsFile(path string, items []RulesetEntry) error {
	if items == nil {
		items = []RulesetEntry{}
	}
	raw, err := jsonutil.MarshalIndent(items, 2)
	if err != nil {
		return fmt.Errorf("encode rulesets %q: %w", path, err)
	}
	raw = append(raw, '\n')
	return fsutil.WriteFileAtomic(path, raw, fsutil.FileModePrivate)
}

func hasASCIIControl(s string) bool {
	for i := range len(s) {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func hasHTTPScheme(s string) bool {
	return (len(s) >= 7 && strings.EqualFold(s[:7], "http://")) ||
		(len(s) >= 8 && strings.EqualFold(s[:8], "https://"))
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, suf := range suffixes {
		if len(s) >= len(suf) && strings.EqualFold(s[len(s)-len(suf):], suf) {
			return true
		}
	}
	return false
}

func hasDotSegment(path string) bool {
	for seg := range strings.SplitSeq(path, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}
