package logs

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// DefaultTailLines matches the default line count from help.sh and logging.sh.
const DefaultTailLines = 40

// ParseLinesArg parses an optional non-negative line count argument.
// When raw is empty, DefaultTailLines is returned.
func ParseLinesArg(raw string) (int, error) {
	if raw == "" {
		return DefaultTailLines, nil
	}
	for i := range len(raw) {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, fmt.Errorf("invalid line count %q: expected non-negative integer", raw)
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid line count %q: %w", raw, err)
	}
	return n, nil
}

// tailLines grows the ring as lines arrive, up to limit.
func tailLines(r io.Reader, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}

	reader := bufio.NewReader(r)
	ring := make([]string, 0, min(limit, 128))
	next := 0

	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if len(ring) < limit {
				ring = append(ring, line)
			} else {
				ring[next] = line
				next = (next + 1) % limit
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
	}

	if len(ring) == 0 {
		return nil, nil
	}
	if next != 0 {
		// Rotate the oldest line to the front without allocating a second slice.
		slices.Reverse(ring[:next])
		slices.Reverse(ring[next:])
		slices.Reverse(ring)
	}
	return ring, nil
}
