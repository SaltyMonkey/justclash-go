package schedule

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/SaltyMonkey/justclash-go/src/app/constants/defaults"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/paths"
	"github.com/SaltyMonkey/justclash-go/src/app/constants/policy"
	process "github.com/SaltyMonkey/justclash-go/src/internal/process"
	uci "github.com/SaltyMonkey/justclash-go/src/internal/uci"
)

const (
	// CrontabPath is the default OpenWrt root crontab path.
	CrontabPath = "/etc/crontabs/root"

	// CronInitdPath is the OpenWrt cron init script.
	CronInitdPath = "/etc/init.d/cron"
)

// BuildJobs converts Settings into the list of managed JustClash cron jobs.
func BuildJobs(s Settings) []Job {
	backupKeep := s.ConfigBackupKeep
	if backupKeep < 1 {
		backupKeep = defaults.ConfigBackupKeep
	}
	backupDir := strings.TrimSpace(s.ConfigBackupDir)
	if backupDir == "" {
		backupDir = paths.ConfigBackupDir
	}
	return []Job{
		{
			Name:     "Core autorestart",
			Pattern:  "# Core Autorestart",
			Schedule: s.AutorestartSchedule,
			Command:  fmt.Sprintf("[ -S %s ] && %s restart # Core Autorestart", paths.ControlSocketPath, paths.InitdPath),
			Enabled:  s.AutorestartEnabled,
		},
		{
			Name:     "Service data update",
			Pattern:  "# Service Data Update",
			Schedule: s.ServiceDataSchedule,
			Command:  fmt.Sprintf("if [ -S %s ]; then curl --unix-socket %s -fsS -m 5 -X POST http://localhost/data/update >/dev/null; else %s resources data update; fi # Service Data Update", paths.ControlSocketPath, paths.ControlSocketPath, paths.ProgPath),
			Enabled:  s.ServiceDataEnabled,
		},
		{
			Name:     "Scheduled work start",
			Pattern:  paths.InitdPath + " start # Scheduled Work",
			Schedule: s.ScheduledWorkStartSchedule,
			Command:  fmt.Sprintf("[ -S %s ] || %s start # Scheduled Work", paths.ControlSocketPath, paths.InitdPath),
			Enabled:  s.ScheduledWorkEnabled,
		},
		{
			Name:     "Scheduled work stop",
			Pattern:  paths.InitdPath + " stop # Scheduled Work",
			Schedule: s.ScheduledWorkStopSchedule,
			Command:  fmt.Sprintf("[ -S %s ] && %s stop # Scheduled Work", paths.ControlSocketPath, paths.InitdPath),
			Enabled:  s.ScheduledWorkEnabled,
		},
		{
			Name:     "Scheduled bypass on",
			Pattern:  "# Scheduled Bypass On",
			Schedule: s.ScheduledBypassOnSchedule,
			Command:  fmt.Sprintf("[ -S %s ] && curl --unix-socket %s -fsS -m 45 -X POST http://localhost/bypass/on >/dev/null # Scheduled Bypass On", paths.ControlSocketPath, paths.ControlSocketPath),
			Enabled:  s.ScheduledBypassEnabled,
		},
		{
			Name:     "Scheduled bypass off",
			Pattern:  "# Scheduled Bypass Off",
			Schedule: s.ScheduledBypassOffSchedule,
			Command:  fmt.Sprintf("[ -S %s ] && curl --unix-socket %s -fsS -m 45 -X POST http://localhost/bypass/off >/dev/null # Scheduled Bypass Off", paths.ControlSocketPath, paths.ControlSocketPath),
			Enabled:  s.ScheduledBypassEnabled,
		},
		{
			Name:     "Config backup",
			Pattern:  "# Config Backup",
			Schedule: s.ConfigBackupSchedule,
			Command:  fmt.Sprintf("if [ -S %s ]; then curl --unix-socket %s -fsS -m 15 -X POST http://localhost/backup >/dev/null; else %s config backup --dir %s --keep %d; fi # Config Backup", paths.ControlSocketPath, paths.ControlSocketPath, paths.ProgPath, backupDir, backupKeep),
			Enabled:  s.ConfigBackupEnabled,
		},
	}
}

func restartCronIfEnabled(ctx context.Context) (bool, error) {
	if _, err := os.Stat(CronInitdPath); err != nil {
		return false, nil
	}

	if _, err := process.Run(ctx, process.RunSpec{
		Path:    CronInitdPath,
		Args:    []string{"enabled"},
		Timeout: policy.CronCmdTimeout,
	}); err != nil {
		return false, nil
	}

	if _, err := process.Run(ctx, process.RunSpec{
		Path:    CronInitdPath,
		Args:    []string{"restart"},
		Timeout: policy.CronCmdTimeout,
	}); err != nil {
		return false, fmt.Errorf("restart cron service: %w", err)
	}
	return true, nil
}

// LoadSettings reads scheduler options from configPath.
func LoadSettings(configPath string) (Settings, error) {
	cfg, err := uci.ParseFile(configPath)
	if err != nil {
		return Settings{}, err
	}
	return SettingsFromConfig(cfg)
}

// SettingsFromConfig extracts scheduler options from an already-parsed UCI config.
func SettingsFromConfig(cfg *uci.Config) (Settings, error) {
	sec, ok := cfg.Section("settings")
	if !ok {
		return Settings{}, errors.New("settings section not found in UCI config")
	}

	var s Settings
	if v, ok := sec.Get("mihomo_autorestart"); ok && strings.TrimSpace(v) != "" {
		b, err := sec.GetBool("mihomo_autorestart")
		if err != nil {
			return Settings{}, err
		}
		s.AutorestartEnabled = b
	}
	s.AutorestartSchedule = strings.TrimSpace(sec.GetOr("mihomo_cron_autorestart_string", ""))

	if v, ok := sec.Get("mihomo_service_data_autoupdate"); ok && strings.TrimSpace(v) != "" {
		b, err := sec.GetBool("mihomo_service_data_autoupdate")
		if err != nil {
			return Settings{}, err
		}
		s.ServiceDataEnabled = b
	}
	s.ServiceDataSchedule = strings.TrimSpace(sec.GetOr("mihomo_cron_service_data_update_string", ""))

	if v, ok := sec.Get("mihomo_scheduled_work"); ok && strings.TrimSpace(v) != "" {
		b, err := sec.GetBool("mihomo_scheduled_work")
		if err != nil {
			return Settings{}, err
		}
		s.ScheduledWorkEnabled = b
	}
	s.ScheduledWorkStartSchedule = strings.TrimSpace(sec.GetOr("mihomo_cron_scheduled_work_start_string", ""))
	s.ScheduledWorkStopSchedule = strings.TrimSpace(sec.GetOr("mihomo_cron_scheduled_work_stop_string", ""))

	if v, ok := sec.Get("mihomo_scheduled_bypass"); ok && strings.TrimSpace(v) != "" {
		b, err := sec.GetBool("mihomo_scheduled_bypass")
		if err != nil {
			return Settings{}, err
		}
		s.ScheduledBypassEnabled = b
	}
	s.ScheduledBypassOnSchedule = strings.TrimSpace(sec.GetOr("mihomo_cron_scheduled_bypass_on_string", ""))
	s.ScheduledBypassOffSchedule = strings.TrimSpace(sec.GetOr("mihomo_cron_scheduled_bypass_off_string", ""))

	if v, ok := sec.Get("config_autobackup"); ok && strings.TrimSpace(v) != "" {
		b, err := sec.GetBool("config_autobackup")
		if err != nil {
			return Settings{}, err
		}
		s.ConfigBackupEnabled = b
	}
	s.ConfigBackupSchedule = strings.TrimSpace(sec.GetOr("config_cron_backup_string", ""))
	s.ConfigBackupDir = strings.TrimSpace(sec.GetOr("config_backup_dir", paths.ConfigBackupDir))
	if s.ConfigBackupDir == "" {
		s.ConfigBackupDir = paths.ConfigBackupDir
	}
	s.ConfigBackupKeep = sec.GetIntOr("config_backup_keep", defaults.ConfigBackupKeep)

	return s, nil
}
