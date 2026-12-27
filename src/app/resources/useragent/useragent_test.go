package useragent

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoadAndRandomFromPackagedFile(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "justclash", "files", "etc", "justclash", "user_agents.json")

	agents, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile(%s) failed: %v", path, err)
	}
	if len(agents) != 73 {
		t.Fatalf("got %d user agents, want 73", len(agents))
	}

	picked, err := PickRandom(agents)
	if err != nil {
		t.Fatalf("PickRandom failed: %v", err)
	}
	if !slices.Contains(agents, picked) {
		t.Fatalf("picked user agent %q not found in loaded list", picked)
	}
}

func TestPickRandomAndErrors(t *testing.T) {
	if _, err := PickRandom(nil); !errors.Is(err, ErrEmptyList) {
		t.Fatalf("expected ErrEmptyList, got %v", err)
	}

	single, err := PickRandom([]string{"JustClash/1.0"})
	if err != nil || single != "JustClash/1.0" {
		t.Fatalf("PickRandom(single) = %q, %v", single, err)
	}

	dir := t.TempDir()
	emptyPath := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(emptyPath, []byte(`["  ", ""]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(emptyPath); !errors.Is(err, ErrEmptyList) {
		t.Fatalf("expected ErrEmptyList for blank entries, got %v", err)
	}

	nullPath := filepath.Join(dir, "null.json")
	if err := os.WriteFile(nullPath, []byte(`null`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(nullPath); err == nil {
		t.Fatal("expected error for null JSON")
	}
}

func TestValidateAndLoadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	for _, tc := range []struct {
		input string
		valid bool
	}{
		{"null", false}, {"[]", false}, {`["  ", "" ]`, false}, {`[1]`, false}, {"{", false},
		{`["  first ", "", "second", " first"]`, true},
	} {
		if err := os.WriteFile(path, []byte(tc.input), 0o600); err != nil {
			t.Fatal(err)
		}
		if (ValidateFile(path) == nil) != tc.valid {
			t.Fatalf("validation mismatch for %s", tc.input)
		}
		got, err := LoadFile(path)
		if (err == nil) != tc.valid {
			t.Fatalf("load mismatch for %s", tc.input)
		}
		if tc.valid && !slices.Equal(got, []string{"first", "second", "first"}) {
			t.Fatal("unexpected trimmed entries")
		}
	}
}
