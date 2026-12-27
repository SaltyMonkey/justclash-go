package sysinfo

import (
	"os"
	"strings"
)

const (
	osReleasePath    = "/etc/os-release"
	modelPath        = "/tmp/sysinfo/model"
	boardNamePath    = "/tmp/sysinfo/board_name"
	defaultBoardName = "OWRT Router"
)

// ReadOSRelease parses /etc/os-release without invoking a shell.
func ReadOSRelease() OSRelease {
	data, err := os.ReadFile(osReleasePath)
	if err != nil {
		return OSRelease{}
	}
	return ParseOSRelease(string(data))
}

// ParseOSRelease extracts OpenWrt fields from os-release file contents.
func ParseOSRelease(content string) OSRelease {
	var info OSRelease
	for line := range strings.Lines(content) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		val = unquoteValue(strings.TrimSpace(val))
		switch strings.TrimSpace(key) {
		case "OPENWRT_ARCH":
			info.Arch = val
		case "NAME":
			info.Name = val
		case "VERSION_ID":
			info.Version = val
		case "OPENWRT_RELEASE":
			info.VersionFull = val
		}
	}
	return info
}

func unquoteValue(val string) string {
	if len(val) >= 2 {
		if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
			return val[1 : len(val)-1]
		}
	}
	return val
}

// Model returns the hardware model name from /tmp/sysinfo/model.
func Model() string {
	data, err := os.ReadFile(modelPath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func readBoardName() string {
	return readBoardNameFrom(boardNamePath)
}

func readBoardNameFrom(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return defaultBoardName
	}
	name := strings.TrimSpace(string(data))
	if name == "" {
		return defaultBoardName
	}
	return name
}
