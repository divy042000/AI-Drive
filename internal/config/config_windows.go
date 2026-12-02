package config

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// defaultRoots is the user's profile plus every other fixed local drive.
func defaultRoots() []string {
	var roots []string
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		roots = append(roots, home)
	}
	sysDrive := os.Getenv("SystemDrive")
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return roots
	}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		root := letter + `:\`
		if windows.GetDriveType(windows.StringToUTF16Ptr(root)) != windows.DRIVE_FIXED {
			continue
		}
		if sysDrive != "" && (letter+":") == sysDrive {
			continue // the system drive is covered by the profile folder
		}
		roots = append(roots, root)
	}
	return roots
}

func defaultExcludePaths() []string {
	var out []string
	if w := os.Getenv("SystemRoot"); w != "" {
		out = append(out, w)
	}
	for _, k := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		if v := os.Getenv(k); v != "" {
			out = append(out, v)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		out = append(out, filepath.Join(home, "go", "pkg")) // Go module and build cache
	}
	return out
}

// serviceDataDir returns the shared data folder when the Windows service is
// installed (marker file written by "aidrive service install").
func serviceDataDir() string {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		return ""
	}
	dir := filepath.Join(pd, "AIDrive")
	if _, err := os.Stat(filepath.Join(dir, "service.marker")); err == nil {
		return dir
	}
	return ""
}

// ServiceDir is the shared data folder used by the Windows service.
func ServiceDir() string {
	return filepath.Join(os.Getenv("ProgramData"), "AIDrive")
}
