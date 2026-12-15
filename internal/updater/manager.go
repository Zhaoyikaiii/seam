// SPDX-License-Identifier: GPL-2.0-only

package updater

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Release struct {
	Tag          string   `json:"tag"`
	Version      string   `json:"version"`
	AssetName    string   `json:"assetName"`
	DownloadURL  string   `json:"downloadUrl"`
	ChecksumsURL string   `json:"checksumsUrl"`
	ReleaseURL   string   `json:"releaseUrl"`
	PublishedAt  string   `json:"publishedAt,omitempty"`
	Notes        string   `json:"notes,omitempty"`
	Changes      []string `json:"changes,omitempty"`
	IsNewer      bool     `json:"isNewer"`
	IsCurrent    bool     `json:"isCurrent"`
}

type State struct {
	CurrentVersion  string    `json:"currentVersion"`
	CurrentTag      string    `json:"currentTag"`
	Platform        string    `json:"platform"`
	Phase           string    `json:"phase"`
	CanInstall      bool      `json:"canInstall"`
	InstallDisabled string    `json:"installDisabled,omitempty"`
	Latest          *Release  `json:"latest,omitempty"`
	Selected        *Release  `json:"selected,omitempty"`
	Releases        []Release `json:"releases,omitempty"`
	DownloadedBytes int64     `json:"downloadedBytes,omitempty"`
	TotalBytes      int64     `json:"totalBytes,omitempty"`
	Progress        int       `json:"progress,omitempty"`
	CheckedAt       int64     `json:"checkedAt,omitempty"`
	Error           string    `json:"error,omitempty"`
}

type Options struct {
	Repo           string
	BaseURL        string
	CurrentVersion string
	GOOS           string
	GOARCH         string
	IsDev          bool
	ExePath        string
	PID            int
	HTTPClient     *http.Client
	Now            func() time.Time
	OnChange       func(State)
	OnQuit         func()
	OnRelaunch     func()
	OnOpenURL      func(string) error

	detectTarget func(exePath string, isDev bool) (string, string)
	installPkg   func(zipPath, workDir, target string, pid int) (*stagedInstall, bool, error)
	markRelaunch func(*stagedInstall) error
	quitRelaunch *bool
}

type Manager struct {
	repo           string
	baseURL        string
	currentVersion string
	currentTag     string
	goos           string
	goarch         string
	target         string
	pid            int
	httpClient     *http.Client
	now            func() time.Time
	onQuit         func()
	onRelaunch     func()
	onOpenURL      func(string) error
	installPkg     func(zipPath, workDir, target string, pid int) (*stagedInstall, bool, error)
	markRelaunch   func(*stagedInstall) error
	quitRelaunch   bool

	mu       sync.Mutex
	onChange func(State)
	state    State
	busy     bool
	staged   *stagedInstall
}

func New(opts Options) *Manager {
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = DefaultRepo
	}
	baseURL := strings.TrimSpace(opts.BaseURL)
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	curTag, curVer, err := NormalizeTag(opts.CurrentVersion)
	if err != nil {
		curVer = strings.TrimPrefix(strings.TrimSpace(opts.CurrentVersion), "v")
		if curVer == "" {
			curVer = "0.0.0"
		}
		curTag = "v" + curVer
	}
	exePath := opts.ExePath
	if exePath == "" {
		exePath, _ = os.Executable()
	}
	pid := opts.PID
	if pid == 0 {
		pid = os.Getpid()
	}
	client := opts.HTTPClient
	if client == nil {
		client = newDefaultHTTPClient()
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	detectFn := opts.detectTarget
	if detectFn == nil {
		detectFn = detectPlatformTarget
	}
	installFn := opts.installPkg
	if installFn == nil {
		installFn = installPlatformPackage
	}
	markFn := opts.markRelaunch
	if markFn == nil {
		markFn = markStagedRelaunch
	}
	quitRelaunch := usesQuitForRelaunch()
	if opts.quitRelaunch != nil {
		quitRelaunch = *opts.quitRelaunch
	}

	var target, disabled string
	if _, err := AssetNameForPlatform(goos, goarch, curVer); err != nil {
		disabled = "unsupported_platform"
	} else {
		target, disabled = detectFn(exePath, opts.IsDev)
	}

	return &Manager{
		repo:           repo,
		baseURL:        baseURL,
		currentVersion: curVer,
		currentTag:     curTag,
		goos:           goos,
		goarch:         goarch,
		target:         target,
		pid:            pid,
		httpClient:     client,
		now:            nowFn,
		onChange:       opts.OnChange,
		onQuit:         opts.OnQuit,
		onRelaunch:     opts.OnRelaunch,
		onOpenURL:      opts.OnOpenURL,
		installPkg:     installFn,
		markRelaunch:   markFn,
		quitRelaunch:   quitRelaunch,
		state: State{
			CurrentVersion:  curVer,
			CurrentTag:      curTag,
			Platform:        goos + "/" + goarch,
			Phase:           "idle",
			CanInstall:      disabled == "" && target != "",
			InstallDisabled: disabled,
		},
	}
}

// CleanLeftovers deletes leftover renamed binaries from prior Windows updates.
func CleanLeftovers() {
	if exe, err := os.Executable(); err == nil {
		cleanPlatformLeftovers(exe)
	}
}

func (m *Manager) SetOnChange(fn func(State)) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

func (m *Manager) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneState(m.state)
}

func (m *Manager) emitLocked() (State, func(State)) {
	return cloneState(m.state), m.onChange
}

func (m *Manager) notify(snap State, cb func(State)) {
	if cb != nil {
		cb(snap)
	}
}

// Check queries GitHub for the latest release tag and available release tags.
func (m *Manager) Check(ctx context.Context) (State, error) {
	return m.check(ctx, false)
}

// CheckSilent checks for updates in the background without overwriting a ready
// staged update or surfacing network errors as an error banner.
func (m *Manager) CheckSilent(ctx context.Context) (State, error) {
	return m.check(ctx, true)
}

func (m *Manager) check(ctx context.Context, silent bool) (State, error) {
	m.mu.Lock()
	if m.busy {
		snap := cloneState(m.state)
		m.mu.Unlock()
		return snap, nil
	}
	if silent && m.state.Phase == "ready" {
		snap := cloneState(m.state)
		m.mu.Unlock()
		return snap, nil
	}
	m.busy = true
	prevPhase := m.state.Phase
	if !silent {
		m.state.Phase = "checking"
		m.state.Error = ""
		snap, cb := m.emitLocked()
		m.mu.Unlock()
		m.notify(snap, cb)
	} else {
		m.mu.Unlock()
	}

	defer func() {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
	}()

	latestTag, latestErr := m.resolveLatestTag(ctx)
	releases, feedErr := m.listReleases(ctx)

	var latest *Release
	if latestErr == nil && latestTag != "" {
		rel, err := m.buildRelease(latestTag, "", "", nil)
		if err == nil {
			for _, item := range releases {
				if item.Tag == rel.Tag {
					rel.PublishedAt = item.PublishedAt
					rel.Notes = item.Notes
					rel.Changes = append([]string(nil), item.Changes...)
					break
				}
			}
			latest = &rel
		}
	}
	if latest == nil && len(releases) > 0 {
		rel := releases[0]
		latest = &rel
	}
	if latest != nil && len(latest.Changes) == 0 && latest.IsNewer {
		if commits := m.fetchCommitChanges(ctx, latest.Tag, m.currentTag); len(commits) > 0 {
			latest.Changes = commits
			latest.Notes = strings.Join(commits, "\n")
		}
	}
	if latest != nil {
		found := false
		for _, item := range releases {
			if item.Tag == latest.Tag {
				found = true
				break
			}
		}
		if !found {
			releases = append([]Release{*latest}, releases...)
		}
	}

	m.mu.Lock()
	if latest == nil {
		err := latestErr
		if err == nil {
			err = feedErr
		}
		if err == nil {
			err = ErrReleaseNotFound
		}
		if !silent {
			m.state.Phase = "error"
			m.state.Error = classifyError(err)
			snap, cb := m.emitLocked()
			m.mu.Unlock()
			m.notify(snap, cb)
			return snap, err
		}
		if m.state.Phase == "checking" {
			m.state.Phase = prevPhase
		}
		snap := cloneState(m.state)
		m.mu.Unlock()
		return snap, err
	}

	m.state.CheckedAt = m.now().UnixMilli()
	m.state.Latest = latest
	m.state.Releases = releases
	m.state.Error = ""
	if m.state.Phase != "ready" {
		if latest.IsNewer {
			m.state.Phase = "available"
		} else {
			m.state.Phase = "up_to_date"
		}
	}
	snap, cb := m.emitLocked()
	m.mu.Unlock()
	m.notify(snap, cb)
	return snap, nil
}

// InstallTag resolves rawTag (or the latest release tag when rawTag is empty),
// downloads the matching platform archive, verifies its SHA-256 checksum
// against SHA256SUMS.txt, and stages or installs it atomically.
func (m *Manager) InstallTag(ctx context.Context, rawTag string) (State, error) {
	m.mu.Lock()
	if !m.state.CanInstall {
		reason := m.state.InstallDisabled
		if reason == "" {
			reason = "not_writable"
		}
		snap := cloneState(m.state)
		m.mu.Unlock()
		return snap, errors.New(reason)
	}
	if m.busy {
		snap := cloneState(m.state)
		m.mu.Unlock()
		return snap, errors.New("update_in_progress")
	}
	m.busy = true
	cachedLatest := m.state.Latest
	cachedReleases := append([]Release(nil), m.state.Releases...)
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
	}()

	var targetRelease Release
	trimmed := strings.TrimSpace(rawTag)
	if trimmed == "" {
		if cachedLatest != nil {
			targetRelease = *cachedLatest
		} else {
			tag, err := m.resolveLatestTag(ctx)
			if err != nil {
				return m.failInstall(err)
			}
			rel, err := m.buildRelease(tag, "", "", nil)
			if err != nil {
				return m.failInstall(err)
			}
			targetRelease = rel
		}
	} else {
		rel, err := m.buildRelease(trimmed, "", "", nil)
		if err != nil {
			return m.failInstall(err)
		}
		for _, item := range cachedReleases {
			if item.Tag == rel.Tag {
				rel.PublishedAt = item.PublishedAt
				rel.Notes = item.Notes
				rel.Changes = append([]string(nil), item.Changes...)
				break
			}
		}
		targetRelease = rel
	}

	if targetRelease.AssetName == "" || targetRelease.DownloadURL == "" {
		return m.failInstall(ErrUnsupportedPlatform)
	}

	m.mu.Lock()
	relCopy := targetRelease
	m.state.Phase = "downloading"
	m.state.Selected = &relCopy
	m.state.DownloadedBytes = 0
	m.state.TotalBytes = 0
	m.state.Progress = 0
	m.state.Error = ""
	snap, cb := m.emitLocked()
	m.mu.Unlock()
	m.notify(snap, cb)

	expectedSHA, err := m.fetchExpectedChecksum(ctx, targetRelease)
	if err != nil {
		return m.failInstall(err)
	}

	workDir, err := os.MkdirTemp(filepath.Dir(m.target), workPattern(m.target))
	if err != nil {
		return m.failInstall(fmt.Errorf("not_writable: %w", err))
	}
	keepWork := false
	defer func() {
		if !keepWork {
			_ = os.RemoveAll(workDir)
		}
	}()

	zipPath := filepath.Join(workDir, targetRelease.AssetName)
	err = m.downloadAndVerify(ctx, targetRelease, zipPath, expectedSHA, func(downloaded, total int64) {
		m.mu.Lock()
		m.state.DownloadedBytes = downloaded
		m.state.TotalBytes = total
		if total > 0 {
			pct := int(downloaded * 100 / total)
			m.state.Progress = min(100, max(0, pct))
		}
		s, c := m.emitLocked()
		m.mu.Unlock()
		m.notify(s, c)
	})
	if err != nil {
		return m.failInstall(err)
	}

	m.mu.Lock()
	m.state.Phase = "installing"
	m.state.Progress = 100
	snap, cb = m.emitLocked()
	m.mu.Unlock()
	m.notify(snap, cb)

	staged, keepDir, err := m.installPkg(zipPath, workDir, m.target, m.pid)
	if err != nil {
		return m.failInstall(err)
	}
	keepWork = keepDir

	m.mu.Lock()
	oldStaged := m.staged
	m.staged = staged
	m.state.Phase = "ready"
	m.state.Progress = 100
	m.state.Error = ""
	snap, cb = m.emitLocked()
	m.mu.Unlock()

	if oldStaged != nil && oldStaged != staged {
		cancelStagedInstall(oldStaged)
	}
	m.notify(snap, cb)
	return snap, nil
}

func (m *Manager) failInstall(err error) (State, error) {
	m.mu.Lock()
	m.state.Phase = "error"
	m.state.Error = classifyError(err)
	snap, cb := m.emitLocked()
	m.mu.Unlock()
	m.notify(snap, cb)
	return snap, err
}

// Restart finishes applying a staged update and restarts the application.
func (m *Manager) Restart() error {
	m.mu.Lock()
	if m.state.Phase != "ready" {
		m.mu.Unlock()
		return errors.New("update_not_ready")
	}
	staged := m.staged
	m.mu.Unlock()

	if m.quitRelaunch {
		if err := m.markRelaunch(staged); err != nil {
			return err
		}
		if m.onQuit != nil {
			m.onQuit()
		}
		return nil
	}
	if m.onRelaunch != nil {
		m.onRelaunch()
	}
	return nil
}

// OpenReleasePage opens the GitHub Releases page for rawTag (or latest/releases).
func (m *Manager) OpenReleasePage(rawTag string) error {
	base := strings.TrimRight(m.baseURL, "/") + "/" + m.repo
	targetURL := base + "/releases"
	if trimmed := strings.TrimSpace(rawTag); trimmed != "" {
		tag, _, err := NormalizeTag(trimmed)
		if err != nil {
			return err
		}
		targetURL = fmt.Sprintf("%s/releases/tag/%s", base, tag)
	} else if st := m.State(); st.Latest != nil && st.Latest.ReleaseURL != "" {
		targetURL = st.Latest.ReleaseURL
	}
	if m.onOpenURL == nil {
		return errors.New("open_url_unavailable")
	}
	return m.onOpenURL(targetURL)
}

// RunBackground periodically checks for new releases without disturbing the user.
func (m *Manager) RunBackground(ctx context.Context) {
	initial := time.NewTimer(15 * time.Second)
	defer initial.Stop()
	select {
	case <-ctx.Done():
		return
	case <-initial.C:
		_, _ = m.CheckSilent(ctx)
	}
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = m.CheckSilent(ctx)
		}
	}
}

func workPattern(target string) string {
	name := filepath.Base(target)
	if name == "" || name == "." || strings.ContainsAny(name, `/\`) {
		name = "deskflow-go"
	}
	return "." + name + ".update-"
}

func isDirWritable(dir string) bool {
	probe, err := os.MkdirTemp(dir, ".deskflow-update-probe-")
	if err != nil {
		return false
	}
	_ = os.Remove(probe)
	return true
}

func classifyError(err error) string {
	switch {
	case errors.Is(err, ErrInvalidTag):
		return "invalid_tag"
	case errors.Is(err, ErrUnsupportedPlatform):
		return "unsupported_platform"
	case errors.Is(err, ErrReleaseNotFound):
		return "release_not_found"
	case errors.Is(err, ErrAssetNotFound):
		return "asset_not_found"
	case errors.Is(err, ErrChecksumMissing):
		return "checksum_missing"
	case errors.Is(err, ErrChecksumMismatch):
		return "checksum_mismatch"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		msg := err.Error()
		if strings.HasPrefix(msg, "not_writable") {
			return "not_writable"
		}
		return msg
	}
}

func cloneState(s State) State {
	out := s
	if s.Latest != nil {
		cp := *s.Latest
		cp.Changes = append([]string(nil), s.Latest.Changes...)
		out.Latest = &cp
	}
	if s.Selected != nil {
		cp := *s.Selected
		cp.Changes = append([]string(nil), s.Selected.Changes...)
		out.Selected = &cp
	}
	if len(s.Releases) > 0 {
		out.Releases = make([]Release, len(s.Releases))
		for i, r := range s.Releases {
			r.Changes = append([]string(nil), r.Changes...)
			out.Releases[i] = r
		}
	}
	return out
}
