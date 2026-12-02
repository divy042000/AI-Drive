// Package winutil has small Windows helpers: process priority, power state, admin check.
package winutil

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// LowerPriority makes the current process yield to normal programs.
func LowerPriority() error {
	return windows.SetPriorityClass(windows.CurrentProcess(), windows.BELOW_NORMAL_PRIORITY_CLASS)
}

var procGetSystemPowerStatus = syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

type powerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

// OnBattery reports whether the computer is running on battery power.
// It returns false when it cannot tell.
func OnBattery() bool {
	var s powerStatus
	r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s)))
	if r == 0 {
		return false
	}
	return s.ACLineStatus == 0 // 0 = offline (battery), 1 = online, 255 = unknown
}

// IsAdmin reports whether the process is elevated (an administrator session).
func IsAdmin() bool {
	var sid *windows.SID
	if err := windows.AllocateAndInitializeSid(&windows.SECURITY_NT_AUTHORITY, 2,
		windows.SECURITY_BUILTIN_DOMAIN_RID, windows.DOMAIN_ALIAS_RID_ADMINS, 0, 0, 0, 0, 0, 0, &sid); err != nil {
		return false
	}
	defer windows.FreeSid(sid)
	member, err := windows.Token(0).IsMember(sid)
	return err == nil && member
}

// LongPath expands 8.3 short names (for example C:\Users\RUNNER~1) to the long
// form that the NTFS change journal and the file system report. It returns the
// path unchanged when it cannot be expanded (for example when it does not exist).
func LongPath(p string) string {
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, 512)
	n, err := windows.GetLongPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		return p
	}
	if int(n) > len(buf) {
		buf = make([]uint16, n)
		n, err = windows.GetLongPathName(in, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 || int(n) > len(buf) {
			return p
		}
	}
	return windows.UTF16ToString(buf[:n])
}
