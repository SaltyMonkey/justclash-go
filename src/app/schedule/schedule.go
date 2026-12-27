package schedule

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	fsutil "github.com/SaltyMonkey/justclash-go/src/internal/fsutil"
)

var cronFieldPattern = regexp.MustCompile(`^(\*|([0-5]?\d)) (\*|([01]?\d|2[0-3])) (\*|(0?[1-9]|[12]\d|3[01])) (\*|(0?[1-9]|1[0-2])) (\*|[0-6])$`)

// Settings holds the cron configuration for JustClash.
type Settings struct {
	AutorestartEnabled  bool
	AutorestartSchedule string

	ServiceDataEnabled  bool
	ServiceDataSchedule string

	ScheduledWorkEnabled       bool
	ScheduledWorkStartSchedule string
	ScheduledWorkStopSchedule  string

	ScheduledBypassEnabled     bool
	ScheduledBypassOnSchedule  string
	ScheduledBypassOffSchedule string

	ConfigBackupEnabled  bool
	ConfigBackupSchedule string
	ConfigBackupDir      string
	ConfigBackupKeep     int
}

// Job defines a managed crontab entry and its match pattern.
type Job struct {
	Name     string
	Pattern  string
	Schedule string
	Command  string
	Enabled  bool
}

// Result reports whether crontab changed and whether cron was restarted.
type Result struct {
	Changed   bool
	Restarted bool
}

// ValidateBackupDir ensures dir is a safe absolute path suitable for crontab execution.
func ValidateBackupDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if !strings.HasPrefix(dir, "/") {
		return fmt.Errorf("expected absolute path, got %q", dir)
	}
	if strings.ContainsAny(dir, " \t\r\n'\"`$;&|<>()\\#*?[]~") {
		return fmt.Errorf("backup directory %q contains unsupported whitespace or shell characters", dir)
	}
	for seg := range strings.SplitSeq(dir, "/") {
		if seg == ".." {
			return fmt.Errorf("backup directory %q must not contain parent directory traversal", dir)
		}
	}
	for i := range len(dir) {
		if dir[i] < 0x20 || dir[i] == 0x7f {
			return fmt.Errorf("backup directory %q contains control characters", dir)
		}
	}
	return nil
}

// ValidateCron validates a 5-field cron expression matching LuCI's format rules.
func ValidateCron(expr string) bool {
	return cronFieldPattern.MatchString(strings.TrimSpace(expr))
}

// Sync reconciles JustClash cron entries in CrontabPath according to s and restarts cron if changed.
func Sync(ctx context.Context, s Settings) (Result, error) {
	if s.ConfigBackupEnabled {
		dir := strings.TrimSpace(s.ConfigBackupDir)
		if dir == "" {
			dir = paths.ConfigBackupDir
		}
		if err := ValidateBackupDir(dir); err != nil {
			return Result{}, fmt.Errorf("Config backup directory is invalid: %w", err)
		}
	}
	return ApplyJobs(ctx, CrontabPath, BuildJobs(s), restartCronIfEnabled)
}

// Remove deletes all JustClash-managed cron entries from CrontabPath and restarts cron if changed.
func Remove(ctx context.Context) (Result, error) {
	return ApplyJobs(ctx, CrontabPath, BuildJobs(Settings{}), restartCronIfEnabled)
}

// List returns current JustClash-managed lines from crontabPath (defaulting to CrontabPath).
func List(crontabPath string) ([]string, error) {
	if strings.TrimSpace(crontabPath) == "" {
		crontabPath = CrontabPath
	}
	raw, err := os.ReadFile(crontabPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read crontab %q: %w", crontabPath, err)
	}
	jobs := BuildJobs(Settings{})
	var matched []string
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		if matchesAnyPattern(line, jobs) {
			matched = append(matched, line)
		}
	}
	return matched, nil
}

// ApplyJobs updates crontabPath atomically for the provided managed jobs and calls restartFn only when changed.
func ApplyJobs(ctx context.Context, crontabPath string, jobs []Job, restartFn func(context.Context) (bool, error)) (Result, error) {
	for _, job := range jobs {
		if !job.Enabled {
			continue
		}
		if strings.TrimSpace(job.Schedule) == "" {
			return Result{}, fmt.Errorf("%s cron schedule is empty", job.Name)
		}
		if !ValidateCron(job.Schedule) {
			return Result{}, fmt.Errorf("%s cron schedule %q is invalid", job.Name, job.Schedule)
		}
		if strings.ContainsAny(job.Command, "\r\n") {
			return Result{}, fmt.Errorf("%s cron command contains newline", job.Name)
		}
	}

	raw, err := os.ReadFile(crontabPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("read crontab %q: %w", crontabPath, err)
	}

	existing := strings.ReplaceAll(string(raw), "\r\n", "\n")
	updated := MergeCrontab(existing, jobs)
	if updated == existing {
		return Result{}, nil
	}

	if err := os.MkdirAll(filepath.Dir(crontabPath), 0o755); err != nil {
		return Result{}, fmt.Errorf("create crontab directory: %w", err)
	}
	if err := fsutil.WriteFileAtomic(crontabPath, []byte(updated), fsutil.FileModePrivate); err != nil {
		return Result{}, fmt.Errorf("write crontab %q: %w", crontabPath, err)
	}

	res := Result{Changed: true}
	if restartFn != nil {
		restarted, err := restartFn(ctx)
		if err != nil {
			return res, err
		}
		res.Restarted = restarted
	}
	return res, nil
}

// MergeCrontab replaces/removes lines matching job patterns while preserving unrelated entries.
func MergeCrontab(content string, jobs []Job) string {
	var kept []string
	for line := range strings.Lines(content) {
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			continue
		}
		if matchesAnyPattern(line, jobs) {
			continue
		}
		kept = append(kept, line)
	}

	for _, job := range jobs {
		if !job.Enabled {
			continue
		}
		kept = append(kept, strings.TrimSpace(job.Schedule)+" "+job.Command)
	}

	if len(kept) == 0 {
		return ""
	}
	return strings.Join(kept, "\n") + "\n"
}

func matchesAnyPattern(line string, jobs []Job) bool {
	for _, job := range jobs {
		if job.Pattern != "" && strings.Contains(line, job.Pattern) {
			return true
		}
	}
	return false
}
