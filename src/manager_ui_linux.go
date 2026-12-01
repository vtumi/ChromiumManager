//go:build linux && !android

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const managerWindowClass = "ChromiumManager"

func attachParentConsole() {}

func startManagerUI() (<-chan struct{}, func(), error) {
	chromePath := findBrowserPath()
	if chromePath == "" {
		return nil, nil, fmt.Errorf("Chromium executable not found")
	}
	profile, err := filepath.Abs(filepath.Join(dataDir, "manager-ui"))
	if err != nil {
		return nil, nil, err
	}
	args := append(managerUIArgs(profile), "--class="+managerWindowClass)
	if os.Getenv("DISPLAY") != "" {
		args = append(args, "--ozone-platform=x11")
	}
	cmd := exec.Command(chromePath, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start Manager window: %w", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := cmd.Wait(); err != nil {
			log.Printf("[Manager UI] %v", err)
		}
	}()
	return done, func() {
		select {
		case <-done:
			return
		default:
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			_ = cmd.Process.Kill()
		}
	}, nil
}

func openExistingManagerUI() error {
	return activateManagerWindow()
}
