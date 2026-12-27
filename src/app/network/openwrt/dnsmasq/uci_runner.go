package dnsmasq

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

// Runner executes OpenWrt uci commands and dnsmasq service restarts.
type Runner interface {
	UCI(ctx context.Context, args ...string) (string, error)
	Restart(ctx context.Context) error
}

// BatchRunner is an optional Runner extension that runs multiple UCI mutations
// in a single `uci batch` invocation.
type BatchRunner interface {
	Batch(ctx context.Context, cmds [][]string) error
}

// ExecRunner invokes the system uci binary and /etc/init.d/dnsmasq.
type ExecRunner struct {
	UCIBin    string
	InitdPath string
}

// NewExecRunner returns an ExecRunner using default OpenWrt paths.
func NewExecRunner() *ExecRunner {
	return &ExecRunner{
		UCIBin:    "uci",
		InitdPath: DefaultInitdPath,
	}
}

// UCI runs the uci binary with args and maps "Entry not found" (exit code 1 on get/show) to ErrNotFound.
func (r *ExecRunner) UCI(ctx context.Context, args ...string) (string, error) {
	cli := uci.ExecCLIRunner{
		Bin:     r.UCIBin,
		Timeout: policy.UCICommandTimeout,
	}
	out, err := cli.Run(ctx, args...)
	if errors.Is(err, uci.ErrEntryNotFound) {
		return "", ErrNotFound
	}
	return out, err
}

// Batch executes staging commands via `uci batch` over stdin.
// OpenWrt's `uci batch` always exits 0 and keeps running after sub-command errors,
// so do not pass -q and do not include `commit` inside cmds; any output is treated as an error.
func (r *ExecRunner) Batch(ctx context.Context, cmds [][]string) error {
	if len(cmds) == 0 {
		return nil
	}
	script, err := formatUCIBatch(cmds)
	if err != nil {
		return err
	}
	bin := r.UCIBin
	if bin == "" {
		bin = "uci"
	}
	res, err := process.Run(ctx, process.RunSpec{
		Path:          bin,
		Args:          []string{"batch"},
		Stdin:         strings.NewReader(script),
		Timeout:       policy.UCICommandTimeout,
		CombineOutput: true,
	})
	if err != nil {
		return err
	}
	if out := strings.TrimSpace(string(res.Stdout)); out != "" {
		return fmt.Errorf("uci batch failed: %s", out)
	}
	return nil
}

// Restart restarts the dnsmasq service via its init script.
func (r *ExecRunner) Restart(ctx context.Context) error {
	initd := r.InitdPath
	if initd == "" {
		initd = DefaultInitdPath
	}
	_, err := process.Run(ctx, process.RunSpec{
		Path:          initd,
		Args:          []string{"restart"},
		Timeout:       policy.UCICommandTimeout,
		CombineOutput: true,
	})
	if err != nil {
		return fmt.Errorf("restart dnsmasq: %w", err)
	}
	return nil
}

type optionalValue struct {
	present bool
	value   string
}

type uciSnapshot struct {
	sections []string
	types    map[string]string
	values   map[string]optionalValue
}

func (s *uciSnapshot) get(key string) optionalValue {
	if s == nil {
		return optionalValue{}
	}
	return s.values[key]
}

func parseUCIShow(pkg, output string) (*uciSnapshot, error) {
	snap := &uciSnapshot{
		types:  make(map[string]string),
		values: make(map[string]optionalValue),
	}
	prefix := pkg + "."
	normalized := strings.ReplaceAll(output, "\r\n", "\n")
	for pos := 0; pos < len(normalized); {
		nl := strings.IndexByte(normalized[pos:], '\n')
		eq := strings.IndexByte(normalized[pos:], '=')
		// Blank line or line without '=' before the next newline.
		if eq < 0 || (nl >= 0 && nl < eq) {
			if nl < 0 {
				break
			}
			pos += nl + 1
			continue
		}
		lhs := strings.TrimSpace(normalized[pos : pos+eq])
		rhs, nextPos, rhsErr := scanUCIShowRHS(normalized, pos+eq+1)
		pos = nextPos
		if lhs == "" {
			continue
		}
		rest, hasPkg := strings.CutPrefix(lhs, prefix)
		if !hasPkg {
			continue
		}
		secName, _, hasOpt := strings.Cut(rest, ".")
		if !hasOpt {
			if !isValidUCISectionName(rest) {
				continue
			}
			if rhsErr != nil {
				return nil, fmt.Errorf("parse uci show section %q: %w", lhs, rhsErr)
			}
			secType, err := parseUCIShowValue(rhs)
			if err != nil {
				return nil, fmt.Errorf("parse uci show section %q: %w", lhs, err)
			}
			if _, seen := snap.types[lhs]; !seen && secType == "dnsmasq" {
				snap.sections = append(snap.sections, lhs)
			}
			snap.types[lhs] = secType
			continue
		}
		// Skip options outside dnsmasq sections so unrelated entries (including multiline values)
		// cannot fail parsing or consume memory.
		if snap.types[prefix+secName] != "dnsmasq" {
			continue
		}
		if rhsErr != nil {
			return nil, fmt.Errorf("parse uci show option %q: %w", lhs, rhsErr)
		}
		val, err := parseUCIShowValue(rhs)
		if err != nil {
			return nil, fmt.Errorf("parse uci show option %q: %w", lhs, err)
		}
		snap.values[lhs] = optionalValue{present: true, value: val}
	}
	return snap, nil
}

// scanUCIShowRHS reads a single `uci show` value up to the next unquoted newline,
// keeping multiline single-quoted values (and '\” escapes) intact.
func scanUCIShowRHS(s string, start int) (rhs string, next int, err error) {
	i := start
	inQuote := false
	for i < len(s) {
		c := s[i]
		if inQuote {
			if c == '\'' {
				if strings.HasPrefix(s[i:], `'\''`) {
					i += 4
					continue
				}
				inQuote = false
			}
			i++
			continue
		}
		if c == '\'' {
			inQuote = true
			i++
			continue
		}
		if c == '\n' {
			return s[start:i], i + 1, nil
		}
		i++
	}
	if inQuote {
		return s[start:], len(s), errors.New("unterminated single quote")
	}
	return s[start:], len(s), nil
}

func isValidUCISectionName(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		c := name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if !isAlphaNum {
			return false
		}
	}
	return true
}

func parseUCIShowValue(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	var tokens []string
	i := 0
	for i < len(raw) {
		for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t') {
			i++
		}
		if i >= len(raw) {
			break
		}
		if raw[i] == '\'' {
			var b strings.Builder
			i++
			closed := false
			for i < len(raw) {
				if raw[i] == '\'' {
					if strings.HasPrefix(raw[i:], `'\''`) {
						b.WriteByte('\'')
						i += 4
						continue
					}
					i++
					closed = true
					break
				}
				b.WriteByte(raw[i])
				i++
			}
			if !closed {
				return "", errors.New("unterminated single quote")
			}
			tokens = append(tokens, b.String())
			continue
		}
		start := i
		for i < len(raw) && raw[i] != ' ' && raw[i] != '\t' {
			i++
		}
		tokens = append(tokens, raw[start:i])
	}
	return strings.Join(tokens, " "), nil
}

func formatUCIBatch(cmds [][]string) (string, error) {
	var b strings.Builder
	for _, cmd := range cmds {
		if len(cmd) == 0 {
			continue
		}
		op := cmd[0]
		b.WriteString(op)
		for _, arg := range cmd[1:] {
			if strings.ContainsAny(arg, "\r\n\x00") {
				return "", fmt.Errorf("uci batch %s contains control character", op)
			}
			b.WriteByte(' ')
			if (op == "set" || op == "add_list" || op == "del_list") && strings.ContainsRune(arg, '=') {
				k, v, _ := strings.Cut(arg, "=")
				b.WriteString(k)
				b.WriteByte('=')
				b.WriteByte('\'')
				b.WriteString(strings.ReplaceAll(v, "'", `'\''`))
				b.WriteByte('\'')
			} else {
				b.WriteString(arg)
			}
		}
		b.WriteByte('\n')
	}
	return b.String(), nil
}

type uciTx struct {
	runner Runner
	pkg    string
	snap   *uciSnapshot
	cmds   [][]string
}

func newUCITx(runner Runner, pkg string, snap *uciSnapshot) *uciTx {
	return &uciTx{
		runner: runner,
		pkg:    pkg,
		snap:   snap,
	}
}

func (tx *uciTx) set(key, value string) {
	tx.cmds = append(tx.cmds, []string{"set", key + "=" + value})
	tx.snap.values[key] = optionalValue{present: true, value: value}
}

func (tx *uciTx) delete(key string) {
	if !tx.snap.get(key).present {
		return
	}
	tx.cmds = append(tx.cmds, []string{"delete", key})
	delete(tx.snap.values, key)
}

func (tx *uciTx) addList(key, value string) {
	tx.cmds = append(tx.cmds, []string{"add_list", key + "=" + value})
	cur := strings.Fields(tx.snap.get(key).value)
	if value != "" {
		cur = append(cur, value)
	}
	tx.snap.values[key] = optionalValue{present: true, value: strings.Join(cur, " ")}
}

func (tx *uciTx) delList(key, value string) {
	tx.cmds = append(tx.cmds, []string{"del_list", key + "=" + value})
	cur := strings.Fields(tx.snap.get(key).value)
	cur = slices.DeleteFunc(cur, func(s string) bool { return s == value })
	if len(cur) == 0 {
		delete(tx.snap.values, key)
	} else {
		tx.snap.values[key] = optionalValue{present: true, value: strings.Join(cur, " ")}
	}
}

func (tx *uciTx) writeOption(key, value, optName string) error {
	if optName != "server" {
		tx.set(key, value)
		return nil
	}
	if strings.ContainsRune(value, '\'') {
		return ErrUnsupportedListFormat
	}
	tx.delete(key)
	servers := strings.Fields(value)
	if len(servers) == 0 {
		tx.addList(key, "")
		return nil
	}
	for _, server := range servers {
		tx.addList(key, server)
	}
	return nil
}

func (tx *uciTx) editServers(key string, remove, add []string) {
	curList := strings.Fields(tx.snap.get(key).value)
	for _, srv := range remove {
		if !slices.Contains(curList, srv) {
			continue
		}
		if len(curList) == 1 && curList[0] == srv {
			tx.delete(key)
			curList = nil
		} else {
			tx.delList(key, srv)
			curList = slices.DeleteFunc(curList, func(s string) bool { return s == srv })
		}
	}
	for _, srv := range add {
		if slices.Contains(curList, srv) {
			continue
		}
		tx.addList(key, srv)
		curList = append(curList, srv)
	}
}

func (tx *uciTx) revert(ctx context.Context) {
	// Detach cancellation so a canceled caller ctx still cleans up staged /tmp/.uci changes.
	revertCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), policy.UCICommandTimeout)
	defer cancel()
	_, _ = tx.runner.UCI(revertCtx, "-q", "revert", tx.pkg)
}

func (tx *uciTx) commit(ctx context.Context) error {
	if len(tx.cmds) == 0 {
		return nil
	}
	cmds := tx.cmds
	tx.cmds = nil

	if br, ok := tx.runner.(BatchRunner); ok {
		// Keep commit outside `uci batch` because OpenWrt continues after errors and exits 0.
		if err := br.Batch(ctx, cmds); err != nil {
			tx.revert(ctx)
			return err
		}
		if _, err := tx.runner.UCI(ctx, "commit", tx.pkg); err != nil {
			tx.revert(ctx)
			return err
		}
		return nil
	}

	for _, cmd := range cmds {
		if _, err := tx.runner.UCI(ctx, cmd...); err != nil {
			tx.revert(ctx)
			return err
		}
	}
	if _, err := tx.runner.UCI(ctx, "commit", tx.pkg); err != nil {
		tx.revert(ctx)
		return err
	}
	return nil
}
