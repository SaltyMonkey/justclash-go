package logs

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestParseLinesArg(t *testing.T) {
	if got, err := ParseLinesArg(""); err != nil || got != DefaultTailLines {
		t.Fatalf("ParseLinesArg(\"\") = %d, %v (want %d)", got, err, DefaultTailLines)
	}
	if got, err := ParseLinesArg("0"); err != nil || got != 0 {
		t.Fatalf("ParseLinesArg(\"0\") = %d, %v", got, err)
	}
	if got, err := ParseLinesArg("120"); err != nil || got != 120 {
		t.Fatalf("ParseLinesArg(\"120\") = %d, %v", got, err)
	}
	for _, bad := range []string{"-1", "+5", "abc", "10x", " 10"} {
		if _, err := ParseLinesArg(bad); err == nil {
			t.Errorf("ParseLinesArg(%q): expected error", bad)
		}
	}
}

func TestTailLinesGrowsWithInput(t *testing.T) {
	// A large request with a short log should still fit in a small router.
	got, err := tailLines(strings.NewReader("one\r\ntwo"), math.MaxInt)
	if err != nil || !slices.Equal(got, []string{"one", "two"}) {
		t.Fatal("unexpected result for a short log with a large limit")
	}

	lines := make([]string, 513)
	for i := range lines {
		lines[i] = strconv.Itoa(i)
	}
	for _, limit := range []int{1, 2, 128, 129, 171, 512, 513, 514} {
		got, err := tailLines(strings.NewReader(strings.Join(lines, "\n")), limit)
		if err != nil || !slices.Equal(got, lines[max(0, len(lines)-limit):]) {
			t.Errorf("incorrect tail for limit %d", limit)
		}
	}
}

func TestTailLines(t *testing.T) {
	if got, err := tailLines(strings.NewReader("a\nb\n"), 0); err != nil || got != nil {
		t.Fatalf("limit 0: got %v, %v", got, err)
	}
	if got, err := tailLines(strings.NewReader(""), 5); err != nil || got != nil {
		t.Fatalf("empty: got %v, %v", got, err)
	}

	got, err := tailLines(strings.NewReader("1\r\n2\n3\n4\n5"), 3)
	if err != nil {
		t.Fatalf("tailLines failed: %v", err)
	}
	want := []string{"3", "4", "5"}
	if !slices.Equal(got, want) {
		t.Fatalf("tailLines() = %v, want %v", got, want)
	}

	fewer, err := tailLines(strings.NewReader("only1\nonly2\n"), 5)
	if err != nil {
		t.Fatalf("tailLines(fewer) failed: %v", err)
	}
	if !slices.Equal(fewer, []string{"only1", "only2"}) {
		t.Fatalf("tailLines(fewer) = %v", fewer)
	}

	longLine := strings.Repeat("x", 128*1024)
	longGot, err := tailLines(strings.NewReader("old\n"+longLine+"\n"), 1)
	if err != nil {
		t.Fatalf("tailLines(long) failed: %v", err)
	}
	if len(longGot) != 1 || longGot[0] != longLine {
		t.Fatalf("tailLines(long) returned unexpected length %d", len(longGot))
	}
}
