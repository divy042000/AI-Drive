// Package service installs and runs the indexer as a Windows service, so the
// index stays fresh from boot, with the rights the NTFS change journal needs.
package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/winutil"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// Name is the service name.
const Name = "AIDriveIndexer"

// IsService reports whether this process was started by the service manager.
func IsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// Install registers the service (start at boot, restart after a crash).
// It needs an administrator terminal.
func Install(exe string) error {
	if !winutil.IsAdmin() {
		return errors.New("installing a service needs an administrator terminal (right-click the terminal, \"Run as administrator\")")
	}
	// The service runs as SYSTEM, which has a different profile folder. Use the
	// installing user's settings and keep the index in a folder every user can read.
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	dir := config.ServiceDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if out, err := exec.Command("icacls", dir, "/grant", "*S-1-5-32-545:(OI)(CI)M").CombinedOutput(); err != nil {
		return fmt.Errorf("could not share the data folder with your account: %v: %s", err, out)
	}
	if err := config.Save(filepath.Join(dir, "config.toml"), cfg); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "service.marker"), []byte("installed\n"), 0o644); err != nil {
		return err
	}

	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if s, err := m.OpenService(Name); err == nil {
		s.Close()
		return fmt.Errorf("the service %s is already installed", Name)
	}
	s, err := m.CreateService(Name, exe, mgr.Config{
		DisplayName: "AI-Drive Indexer",
		Description: "Keeps AI-Drive's map of your files up to date. Read-only: it never changes your files.",
		StartType:   mgr.StartAutomatic,
	}, "run", "--service")
	if err != nil {
		return err
	}
	defer s.Close()
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: time.Minute},
	}, 3600)
	return nil
}

// Uninstall removes the service. The index and settings are left in place.
func Uninstall() error {
	if !winutil.IsAdmin() {
		return errors.New("removing a service needs an administrator terminal")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err != nil {
		return fmt.Errorf("the service %s is not installed", Name)
	}
	defer s.Close()
	_, _ = s.Control(svc.Stop)
	if err := s.Delete(); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(config.ServiceDir(), "service.marker"))
	return nil
}

// Start starts the installed service.
func Start() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err != nil {
		return fmt.Errorf("the service %s is not installed", Name)
	}
	defer s.Close()
	return s.Start()
}

// Stop stops the service.
func Stop() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(Name)
	if err != nil {
		return fmt.Errorf("the service %s is not installed", Name)
	}
	defer s.Close()
	_, err = s.Control(svc.Stop)
	return err
}

type handler struct{ run func(ctx context.Context) error }

func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: accepted}
	for {
		select {
		case err := <-done:
			if err != nil {
				return true, 1
			}
			return false, 0
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case <-done:
				case <-time.After(20 * time.Second):
				}
				return false, 0
			}
		}
	}
}

// RunAsService hands control to the service manager and runs fn until told to stop.
func RunAsService(fn func(ctx context.Context) error) error {
	return svc.Run(Name, &handler{run: fn})
}
