package useragent

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"

	jsonutil "github.com/SaltyMonkey/justclash-go/src/internal/jsonutil"
)

// ErrEmptyList is returned when no non-empty User-Agent entries are available.
var ErrEmptyList = errors.New("user agent list is empty")

// LoadFile reads and validates a JSON array of User-Agent strings.
func LoadFile(path string) ([]string, error) {
	raw, err := jsonutil.DecodeFile[[]string](path)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, fmt.Errorf("decode user agents %q: expected JSON array, got null", path)
	}

	agents := raw[:0]
	for _, entry := range raw {
		trimmed := strings.TrimSpace(entry)
		if trimmed != "" {
			agents = append(agents, trimmed)
		}
	}
	if len(agents) == 0 {
		return nil, fmt.Errorf("load user agents %q: %w", path, ErrEmptyList)
	}
	clear(raw[len(agents):])
	return agents, nil
}

// PickRandom returns a random entry from list.
func PickRandom(list []string) (string, error) {
	if len(list) == 0 {
		return "", ErrEmptyList
	}
	return list[rand.IntN(len(list))], nil
}

// ValidateFile applies the same checks as the generator when staging an update.
func ValidateFile(path string) error {
	_, err := LoadFile(path)
	return err
}
