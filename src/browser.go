package main

import (
	"encoding/json"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

type runningProfile struct {
	cmd        *exec.Cmd
	done       chan struct{}
	profileID  string
	cookiePath string
}

var (
	runningMu       sync.Mutex
	runningProfiles = map[string]*runningProfile{}
)

// getRunningIDs returns a snapshot of currently running profile IDs.
// Caller must NOT hold runningMu.
func getRunningIDs() []string {
	runningMu.Lock()
	ids := make([]string, 0, len(runningProfiles))
	for id := range runningProfiles {
		ids = append(ids, id)
	}
	runningMu.Unlock()
	slices.Sort(ids)
	return ids
}

func findBrowserPath() string {
	local := filepath.Join("bin", "chromium", "chrome-wrapper")
	var candidates []string
	if runtime.GOOS == "windows" {
		local = filepath.Join("bin", "chromium", "chrome.exe")
		if managerPath, err := os.Executable(); err == nil {
			candidates = append(candidates, filepath.Join(filepath.Dir(managerPath), local))
		}
	}
	for _, name := range append(candidates, "chrome", local) {
		if p, err := exec.LookPath(name); err == nil {
			abs, _ := filepath.Abs(p)
			return abs
		}
	}
	return ""
}

const managerUIURL = "http://" + serverAddr

func managerUIArgs(profile string) []string {
	args := []string{
		"--app=" + managerUIURL,
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-mode",
	}
	if !hasManagerWindowPlacement(profile) {
		args = append(args, "--window-size=1280,800")
	}
	return args
}

func hasManagerWindowPlacement(profile string) bool {
	data, err := os.ReadFile(filepath.Join(profile, "Default", "Preferences"))
	if err != nil {
		return false
	}
	var preferences struct {
		Browser struct {
			AppWindowPlacement map[string]struct {
				Left, Top, Right, Bottom int
				Maximized                *bool
			} `json:"app_window_placement"`
		}
	}
	if err := json.Unmarshal(data, &preferences); err != nil {
		return false
	}

	// Chromium's app window name combines the URL host and path.
	placement := preferences.Browser.AppWindowPlacement[managerUIHost+"_/"]
	return placement.Maximized != nil && placement.Right > placement.Left &&
		placement.Bottom > placement.Top
}

func managerUIAvailable() bool {
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(managerUIURL)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// proxyInfo holds the fields we need from a proxy record.
type proxyInfo struct {
	URL      string
	Timezone string
	Lang     string
	Location string
}

// getProxyInfo fetches proxy info (url, timezone, lang) by proxy rowid.
// Returns zero-value struct when proxyRawID <= 0.
func getProxyInfo(proxyRawID int64) proxyInfo {
	if proxyRawID <= 0 {
		return proxyInfo{}
	}
	var info proxyInfo
	if err := db.QueryRow("SELECT url, timezone, lang, location FROM proxies WHERE id=?", proxyRawID).
		Scan(&info.URL, &info.Timezone, &info.Lang, &info.Location); err != nil {
		log.Printf("[DB] getProxyInfo(%d) error: %v", proxyRawID, err)
	}
	return info
}

// enrichFingerprint fills in Seed on new profiles.
func enrichFingerprint(p *Profile, isNew bool) {
	if isNew {
		p.Fingerprint.Seed = rand.Int32()
	}
}

// splitArgs splits a command-line string into arguments.
func splitArgs(s string) []string {
	parts := strings.Split(s, "--")
	var args []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			args = append(args, "--"+p)
		}
	}
	return args
}
