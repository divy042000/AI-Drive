package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/indexer"
	"github.com/divy042000/AI-Drive/internal/logx"
	"github.com/divy042000/AI-Drive/internal/service"
)

// runIndexer opens the index and keeps it fresh until ctx ends.
func runIndexer(ctx context.Context, interactive bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()

	var extra io.Writer
	if interactive {
		extra = os.Stderr
	}
	logger, closer, err := logx.New(filepath.Join(config.LogDir(), "aidrive.log"), extra)
	if err != nil {
		return fmt.Errorf("cannot open the log file: %w", err)
	}
	defer closer.Close()

	ix := indexer.New(st, cfg, logger)
	if interactive {
		fmt.Fprintln(os.Stderr, "AI-Drive indexer running. Press Ctrl+C to stop.")
		fmt.Fprintln(os.Stderr, "Settings:", config.Path())
	}
	return ix.Run(ctx)
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	asService := fs.Bool("service", false, "started by the Windows service manager (internal)")
	fs.Parse(args)
	if *asService || service.IsService() {
		return service.RunAsService(func(ctx context.Context) error { return runIndexer(ctx, false) })
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return runIndexer(ctx, true)
}

func cmdService(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: aidrive service install|uninstall|start|stop")
	}
	switch args[0] {
	case "install":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		exe, _ = filepath.Abs(exe)
		if err := service.Install(exe); err != nil {
			return err
		}
		fmt.Println("Service installed. Start it with: aidrive service start")
		fmt.Println("Data folder is now:", config.ServiceDir())
	case "uninstall":
		if err := service.Uninstall(); err != nil {
			return err
		}
		fmt.Println("Service removed. Your index and settings were kept.")
	case "start":
		return service.Start()
	case "stop":
		return service.Stop()
	default:
		return fmt.Errorf("unknown service command %q", args[0])
	}
	return nil
}
