package config

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

const (
	redactedMarker = "***REDACTED***"
)

var redactedToken = jsontext.String(redactedMarker)

var (
	redactSkipOptionPattern = regexp.MustCompile(`^[ \t]*(option|list)[ \t]+(core_ntp_server|api_tls_key|check_url|health_check_url|header_user_agent)[ \t]`)
	redactValuePattern      = regexp.MustCompile(`^([ \t]*(?:option|list)[ \t]+[a-zA-Z0-9_]*(?:password|secret|key|uuid|short_id|certificate|token|username|server|auth|subscription|proxy_link|url|header|age)[a-zA-Z0-9_]*[ \t]+).*$`)
)

// RedactServiceConfig masks sensitive option and list values using the same rules as diagnostics.sh.
func RedactServiceConfig(content string) string {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if redactSkipOptionPattern.MatchString(line) || strings.Contains(line, "nameserver") {
			continue
		}
		if m := redactValuePattern.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + "'***REDACTED***'"
		}
	}
	return strings.Join(lines, "\n")
}

// ReadServiceConfig reads configPath and optionally redacts sensitive fields.
func ReadServiceConfig(configPath string, unsafe bool) (string, error) {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return "", fmt.Errorf("service config file %q: %w", configPath, err)
	}
	if unsafe {
		return string(raw), nil
	}
	return RedactServiceConfig(string(raw)), nil
}

// ReadMihomoConfig reads the generated Mihomo JSON config file at configPath
// and pretty-prints it when valid JSON, falling back to raw contents otherwise.
func ReadMihomoConfig(configPath string) (string, error) {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return "", fmt.Errorf("mihomo config file %q: %w", configPath, err)
	}
	if formatted, err := jsonutil.Format(raw, 2); err == nil {
		return string(formatted) + "\n", nil
	}
	return string(raw), nil
}

// ReadMihomoConfigRedacted reads the generated Mihomo JSON config file at configPath
// and returns a pretty-printed copy with sensitive values masked, preserving key order.
func ReadMihomoConfigRedacted(configPath string) (string, error) {
	f, err := os.Open(configPath)
	if err != nil {
		return "", fmt.Errorf("mihomo config file %q: %w", configPath, err)
	}
	defer f.Close()

	var out bytes.Buffer
	if err := redactMihomoJSON(f, &out); err != nil {
		return "", fmt.Errorf("redact mihomo config %q: %w", configPath, err)
	}
	if b := out.Bytes(); len(b) == 0 || b[len(b)-1] != '\n' {
		out.WriteByte('\n')
	}
	return out.String(), nil
}

// RedactMihomoConfig streams a Mihomo JSON document, masks sensitive fields recursively
// while preserving object key order, rejects trailing tokens, and returns indented JSON
// without HTML escaping.
func RedactMihomoConfig(raw []byte) ([]byte, error) {
	var out bytes.Buffer
	out.Grow(len(raw))
	if err := redactMihomoJSON(bytes.NewReader(raw), &out); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

type mihomoRedactor struct {
	dec *jsontext.Decoder
	enc *jsontext.Encoder
}

func redactMihomoJSON(src io.Reader, dst *bytes.Buffer) error {
	dec := jsontext.NewDecoder(src)
	enc := jsontext.NewEncoder(dst, jsontext.WithIndent("  "))
	r := mihomoRedactor{dec: dec, enc: enc}

	tok, err := dec.ReadToken()
	if err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if err := r.writeValue(tok, "", "", false); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		if err == nil {
			return errors.New("invalid JSON: unexpected trailing data")
		}
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

func (r *mihomoRedactor) writeValue(tok jsontext.Token, key, parentKey string, redact bool) error {
	switch tok.Kind() {
	case '{':
		return r.writeObject(key, parentKey, redact)
	case '[':
		return r.writeArray(key, parentKey, redact)
	case 'n':
		return r.enc.WriteToken(jsontext.Null)
	case '"', '0', 't', 'f':
		if redact {
			return r.enc.WriteToken(redactedToken)
		}
		return r.enc.WriteToken(tok)
	default:
		return fmt.Errorf("unexpected token kind %q", tok.Kind())
	}
}

func (r *mihomoRedactor) writeObject(key, parentKey string, redact bool) error {
	if err := r.enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for r.dec.PeekKind() != '}' {
		keyTok, err := r.dec.ReadToken()
		if err != nil {
			return err
		}
		if keyTok.Kind() != '"' {
			return fmt.Errorf("expected object key string, got %q", keyTok.Kind())
		}
		fieldKey := keyTok.String()
		if err := r.enc.WriteToken(keyTok); err != nil {
			return err
		}

		nextRedact := redact
		nextKey, nextParent := key, parentKey
		if !redact {
			lower := strings.ToLower(fieldKey)
			if shouldRedactMihomoKey(lower, key, parentKey) {
				nextRedact = true
			} else {
				nextKey, nextParent = lower, key
			}
		}

		valTok, err := r.dec.ReadToken()
		if err != nil {
			return err
		}
		if err := r.writeValue(valTok, nextKey, nextParent, nextRedact); err != nil {
			return err
		}
	}
	endTok, err := r.dec.ReadToken()
	if err != nil {
		return err
	}
	if endTok.Kind() != '}' {
		return fmt.Errorf("expected '}', got %q", endTok.Kind())
	}
	return r.enc.WriteToken(jsontext.EndObject)
}

func (r *mihomoRedactor) writeArray(key, parentKey string, redact bool) error {
	if err := r.enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for r.dec.PeekKind() != ']' {
		if redact {
			if err := r.dec.SkipValue(); err != nil {
				return err
			}
			if err := r.enc.WriteToken(redactedToken); err != nil {
				return err
			}
			continue
		}
		elemTok, err := r.dec.ReadToken()
		if err != nil {
			return err
		}
		if err := r.writeValue(elemTok, key, parentKey, false); err != nil {
			return err
		}
	}
	endTok, err := r.dec.ReadToken()
	if err != nil {
		return err
	}
	if endTok.Kind() != ']' {
		return fmt.Errorf("expected ']', got %q", endTok.Kind())
	}
	return r.enc.WriteToken(jsontext.EndArray)
}

func shouldRedactMihomoKey(key, parentKey, grandParentKey string) bool {
	if parentKey == "ntp" && key == "server" {
		return false
	}
	if parentKey == "header" && (grandParentKey != "" && key != "") {
		return true
	}
	if key == "url" && (grandParentKey == "proxy-providers" || grandParentKey == "rule-providers") {
		return true
	}
	if key == "config" && parentKey == "ech-opts" {
		return true
	}
	switch key {
	case "secret", "password", "uuid", "token", "key", "private-key", "private_key",
		"public-key", "public_key", "short-id", "short_id", "server", "servername", "sni",
		"username", "authentication", "authorization", "cookie", "proxy-authorization",
		"host-key", "users", "psk", "pre-shared-key", "auth", "auth-str", "auth_str",
		"address", "proxy-url", "x-hwid", "x-device-os", "x-ver-os", "x-device-model",
		"x-age-public-key":
		return true
	}
	for _, needle := range []string{
		"password", "secret", "token", "private-key", "private_key",
		"public-key", "public_key", "uuid", "short-id", "short_id",
		"authorization", "auth-str", "passphrase", "psk", "hwid", "age-public-key",
	} {
		if strings.Contains(key, needle) {
			return true
		}
	}
	return false
}
