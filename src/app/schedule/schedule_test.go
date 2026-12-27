package schedule

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateCron(t *testing.T) {
	for _, ok := range []string{"0 5 * * *", "0 4 * * 0", "30 23 1 12 6", "0 0 01 01 0", "59 23 31 12 6"} {
		if !ValidateCron(ok) {
			t.Errorf("ValidateCron(%q) = false, want true", ok)
		}
	}
	for _, bad := range []string{"", "60 5 * * *", "0 24 * * *", "0 5 0 * *", "0 5 00 * *", "0 5 * 0 *", "0 5 * 00 *", "0 5 32 * *", "0 5 * 13 *", "0 5 * * 7", "0 5 * * *\n* * * * * id"} {
		if ValidateCron(bad) {
			t.Errorf("ValidateCron(%q) = true, want false", bad)
		}
	}
}

func TestApplyJobsSyncIdempotentAndRemove(t *testing.T) {
	dir := t.TempDir()
	crontabPath := filepath.Join(dir, "root")
	initial := "0 3 * * * /usr/bin/backup # user job\n0 4 * * 0 /usr/bin/justclash.sh resources data update # Service Data Update\n0 5 * * 0 [ -S /tmp/justclash/control.sock ] && /etc/init.d/justclash reload # Core Autorestart\n"
	if err := os.WriteFile(crontabPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	var restarts int
	restartFn := func(_ context.Context) (bool, error) {
		restarts++
		return true, nil
	}

	settings := Settings{
		AutorestartEnabled:         true,
		AutorestartSchedule:        "0 5 * * 0",
		ServiceDataEnabled:         true,
		ServiceDataSchedule:        "0 4 * * 0",
		ScheduledBypassEnabled:     true,
		ScheduledBypassOnSchedule:  "0 23 * * *",
		ScheduledBypassOffSchedule: "0 5 * * *",
		ConfigBackupEnabled:        true,
		ConfigBackupSchedule:       "0 3 * * 0",
		ConfigBackupKeep:           7,
	}

	res, err := ApplyJobs(context.Background(), crontabPath, BuildJobs(settings), restartFn)
	if err != nil {
		t.Fatalf("ApplyJobs(sync) failed: %v", err)
	}
	if !res.Changed || !res.Restarted || restarts != 1 {
		t.Fatalf("unexpected sync result: %+v restarts=%d", res, restarts)
	}

	// Second sync with same settings must be a no-op without restarting cron.
	res2, err := ApplyJobs(context.Background(), crontabPath, BuildJobs(settings), restartFn)
	if err != nil {
		t.Fatalf("second ApplyJobs(sync) failed: %v", err)
	}
	if res2.Changed || res2.Restarted || restarts != 1 {
		t.Fatalf("expected idempotent no-op, got %+v restarts=%d", res2, restarts)
	}

	data, err := os.ReadFile(crontabPath)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "/usr/bin/backup # user job") {
		t.Fatalf("unrelated cron job was lost: %q", content)
	}
	if strings.Contains(content, "justclash.sh") {
		t.Fatalf("legacy justclash.sh cron job was not replaced: %q", content)
	}
	if strings.Contains(content, "pgrep") {
		t.Fatalf("unexpected pgrep in generated cron job: %q", content)
	}
	if !strings.Contains(content, "[ -S /tmp/justclash/control.sock ] && /etc/init.d/justclash restart # Core Autorestart") {
		t.Fatalf("expected restart command for autorestart job: %q", content)
	}
	if strings.Contains(content, "/etc/init.d/justclash reload # Core Autorestart") {
		t.Fatalf("legacy reload autorestart job was not replaced: %q", content)
	}
	wantBypassOn := "0 23 * * * [ -S /tmp/justclash/control.sock ] && curl --unix-socket /tmp/justclash/control.sock -fsS -m 45 -X POST http://localhost/bypass/on >/dev/null # Scheduled Bypass On"
	if !strings.Contains(content, wantBypassOn) {
		t.Fatalf("scheduled bypass on cron job missing: %q", content)
	}
	wantBypassOff := "0 5 * * * [ -S /tmp/justclash/control.sock ] && curl --unix-socket /tmp/justclash/control.sock -fsS -m 45 -X POST http://localhost/bypass/off >/dev/null # Scheduled Bypass Off"
	if !strings.Contains(content, wantBypassOff) {
		t.Fatalf("scheduled bypass off cron job missing: %q", content)
	}
	wantDataCmd := "if [ -S /tmp/justclash/control.sock ]; then curl --unix-socket /tmp/justclash/control.sock -fsS -m 5 -X POST http://localhost/data/update >/dev/null; else /usr/bin/justclash resources data update; fi # Service Data Update"
	if !strings.Contains(content, wantDataCmd) {
		t.Fatalf("new data update cron job missing: %q", content)
	}
	wantBackupCmd := "0 3 * * 0 if [ -S /tmp/justclash/control.sock ]; then curl --unix-socket /tmp/justclash/control.sock -fsS -m 15 -X POST http://localhost/backup >/dev/null; else /usr/bin/justclash config backup --dir /tmp --keep 7; fi # Config Backup"
	if !strings.Contains(content, wantBackupCmd) {
		t.Fatalf("config backup cron job missing: %q", content)
	}

	// Remove all managed jobs while keeping user job intact.
	res3, err := ApplyJobs(context.Background(), crontabPath, BuildJobs(Settings{}), restartFn)
	if err != nil {
		t.Fatalf("ApplyJobs(remove) failed: %v", err)
	}
	if !res3.Changed || restarts != 2 {
		t.Fatalf("unexpected remove result: %+v restarts=%d", res3, restarts)
	}
	afterRemove, err := os.ReadFile(crontabPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterRemove) != "0 3 * * * /usr/bin/backup # user job\n" {
		t.Fatalf("unexpected crontab after remove: %q", afterRemove)
	}
}

func TestLoadSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "justclash")
	const conf = `
config main 'settings'
    option mihomo_autorestart '1'
    option mihomo_cron_autorestart_string '0 5 * * 0'
    option mihomo_service_data_autoupdate '0'
    option mihomo_cron_service_data_update_string '0 4 * * 0'
    option mihomo_scheduled_work '1'
    option mihomo_cron_scheduled_work_start_string '0 6 * * *'
    option mihomo_cron_scheduled_work_stop_string '0 23 * * *'
    option mihomo_scheduled_bypass '1'
    option mihomo_cron_scheduled_bypass_on_string '0 22 * * *'
    option mihomo_cron_scheduled_bypass_off_string '0 7 * * *'
    option config_autobackup '1'
    option config_cron_backup_string '0 3 * * 0'
    option config_backup_dir '/root/jc-backups'
    option config_backup_keep '4'
`
	if err := os.WriteFile(path, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings failed: %v", err)
	}
	if !s.AutorestartEnabled || s.AutorestartSchedule != "0 5 * * 0" || s.ServiceDataEnabled || !s.ScheduledWorkEnabled || !s.ScheduledBypassEnabled || s.ScheduledBypassOnSchedule != "0 22 * * *" || s.ScheduledBypassOffSchedule != "0 7 * * *" || !s.ConfigBackupEnabled || s.ConfigBackupSchedule != "0 3 * * 0" || s.ConfigBackupDir != "/root/jc-backups" || s.ConfigBackupKeep != 4 {
		t.Fatalf("unexpected settings: %+v", s)
	}

	if err := ValidateBackupDir("/tmp"); err != nil {
		t.Fatalf("ValidateBackupDir(/tmp) failed: %v", err)
	}
	for _, bad := range []string{"", "relative/dir", "/tmp/bad dir", "/tmp/a;id", "/tmp/a\nid", "/tmp/a\\b", "/tmp/../etc", "/tmp/a\x00b", "/tmp/a#comment", "/tmp/a*", "/tmp/a?", "/tmp/a[0]", "/tmp/~backup"} {
		if err := ValidateBackupDir(bad); err == nil {
			t.Errorf("ValidateBackupDir(%q) = nil, want error", bad)
		}
	}
}

func TestListManagedJobs(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	lines, err := List(missing)
	if err != nil || len(lines) != 0 {
		t.Fatalf("List(missing) = (%v, %v), want empty nil error", lines, err)
	}

	crontabPath := filepath.Join(dir, "root")
	content := strings.Join([]string{
		"0 3 * * * /usr/bin/backup # user job",
		"0 5 * * 0 [ -S /tmp/justclash/control.sock ] && /etc/init.d/justclash reload # Core Autorestart",
		"0 4 * * 0 /usr/bin/justclash resources data update # Service Data Update",
		"0 6 * * * [ -S /tmp/justclash/control.sock ] || /etc/init.d/justclash start # Scheduled Work",
		"",
	}, "\n")
	if err := os.WriteFile(crontabPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := List(crontabPath)
	if err != nil {
		t.Fatalf("List() failed: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("List() returned %d lines, want 3: %v", len(got), got)
	}
	if !strings.Contains(got[0], "# Core Autorestart") || !strings.Contains(got[1], "# Service Data Update") || !strings.Contains(got[2], "# Scheduled Work") {
		t.Fatalf("unexpected managed lines: %v", got)
	}
}
