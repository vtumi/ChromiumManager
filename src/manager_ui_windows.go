package main

import (
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	procThreadAttributeJobList = 0x0002000d
	jobObjectQuery             = 0x0004
)

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	procOpenJobObject  = kernel32.NewProc("OpenJobObjectW")
	procIsProcessInJob = kernel32.NewProc("IsProcessInJob")
	procAttachConsole  = kernel32.NewProc("AttachConsole")
)

func attachParentConsole() {
	const parentProcess = ^uint32(0)
	attached, _, _ := procAttachConsole.Call(uintptr(parentProcess))
	if attached == 0 {
		return
	}
	stderr, err := windows.GetStdHandle(windows.STD_ERROR_HANDLE)
	if err != nil || stderr == 0 {
		return
	}
	if os.Stderr != nil && os.Stderr.Fd() == uintptr(stderr) {
		return
	}
	if output := os.NewFile(uintptr(stderr), "stderr"); output != nil {
		os.Stderr = output
		log.SetOutput(output)
	}
}

func managerUIJobName() (*uint16, error) {
	dir, err := filepath.EvalSymlinks(dataDir)
	if err != nil {
		return nil, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(strings.ToLower(dir)))
	return windows.UTF16PtrFromString(fmt.Sprintf(`Local\ChromiumManager.UI.%x`, key))
}

func openExistingManagerUI() error {
	name, err := managerUIJobName()
	if err != nil {
		return err
	}
	handle, _, err := procOpenJobObject.Call(jobObjectQuery, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		return fmt.Errorf("find Manager window job: %w", err)
	}
	defer windows.CloseHandle(windows.Handle(handle))

	var found bool
	cb := syscall.NewCallback(func(hwnd syscall.Handle, _ uintptr) uintptr {
		if !isMainWindow(hwnd) {
			return 1
		}
		process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, getWindowPID(hwnd))
		if err != nil {
			return 1
		}
		var inJob uint32
		ok, _, _ := procIsProcessInJob.Call(uintptr(process), handle, uintptr(unsafe.Pointer(&inJob)))
		windows.CloseHandle(process)
		if ok == 0 || inJob == 0 {
			return 1
		}
		activateWindow(hwnd)
		found = true
		return 0
	})
	procEnumWindows.Call(cb, 0)
	if !found {
		return fmt.Errorf("Manager window is not ready")
	}
	return nil
}

func startManagerUI() (<-chan struct{}, func(), error) {
	name, err := managerUIJobName()
	if err != nil {
		return nil, nil, err
	}
	job, err := windows.CreateJobObject(nil, name)
	if err != nil {
		return nil, nil, fmt.Errorf("create Manager window job: %w", err)
	}
	process, err := startManagerBrowser(job)
	if err != nil {
		windows.CloseHandle(job)
		return nil, nil, err
	}
	windows.CloseHandle(process.Thread)

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer windows.CloseHandle(process.Process)
		if _, err := windows.WaitForSingleObject(process.Process, windows.INFINITE); err != nil {
			log.Printf("[Manager UI] wait for Chromium: %v", err)
			return
		}
		var code uint32
		if err := windows.GetExitCodeProcess(process.Process, &code); err == nil && code != 0 {
			log.Printf("[Manager UI] Chromium exited with code %d", code)
		}
	}()

	return done, func() {
		defer windows.CloseHandle(job)
		select {
		case <-done:
			return
		default:
		}
		closeWindowsByPID(process.ProcessId)
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
		}
	}, nil
}

func startManagerBrowser(job windows.Handle) (windows.ProcessInformation, error) {
	var process windows.ProcessInformation
	chromePath := findBrowserPath()
	if chromePath == "" {
		return process, fmt.Errorf("Chromium executable not found")
	}
	profile, err := filepath.Abs(filepath.Join(dataDir, "manager-ui"))
	if err != nil {
		return process, err
	}
	args := append([]string{chromePath}, managerUIArgs(profile)...)
	executable, err := windows.UTF16PtrFromString(chromePath)
	if err != nil {
		return process, err
	}
	commandLine, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err != nil {
		return process, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return process, fmt.Errorf("configure Manager window job: %w", err)
	}

	// Attach Chromium to the job at creation, before it can start child processes.
	attributes, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return process, err
	}
	defer attributes.Delete()
	if err := attributes.Update(procThreadAttributeJobList, unsafe.Pointer(&job), unsafe.Sizeof(job)); err != nil {
		return process, err
	}
	info := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	info.Cb = uint32(unsafe.Sizeof(info))
	if err := windows.CreateProcess(executable, commandLine, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT, nil, nil, &info.StartupInfo, &process); err != nil {
		return process, fmt.Errorf("run Manager window: %w", err)
	}
	return process, nil
}
