package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/yaml.v3"
)

// uiPrefs holds lightweight local layout preferences outside review files so
// agents never see or contend on them.
type uiPrefs struct {
	SidebarRatio     float64 `json:"sidebar_ratio,omitempty"`
	ReviewSplitRatio float64 `json:"review_split_ratio,omitempty"`
	HideResolved     bool    `json:"hide_resolved,omitempty"`
}

// reviewUIState tracks per-review local UI state outside review files:
// the pinned turn-compare baseline, last viewed snapshot, unread thread
// markers, and archive flag.
type reviewUIState struct {
	LastReviewedSnapshot  string                     `json:"last_reviewed_snapshot,omitempty"`
	LastSeenSnapshot      string                     `json:"last_seen_snapshot,omitempty"`
	UnreadThreads         map[string]int             `json:"unread_threads,omitempty"`
	Archived              bool                       `json:"archived,omitempty"`
	ActiveWalkthrough     string                     `json:"active_walkthrough,omitempty"`
	LatestWalkthrough     string                     `json:"latest_walkthrough,omitempty"`
	WalkthroughHidden     bool                       `json:"walkthrough_hidden,omitempty"`
	DismissedWalkthroughs map[string]bool            `json:"dismissed_walkthroughs,omitempty"`
	WalkthroughDone       map[string]map[string]bool `json:"walkthrough_done,omitempty"`
}

func (s ReviewStore) seenFilesPath() string   { return filepath.Join(s.Dir, "ui", "seen_files.json") }
func (s ReviewStore) prefsPath() string       { return filepath.Join(s.Dir, "ui", "prefs.json") }
func (s ReviewStore) reviewStatePath() string { return filepath.Join(s.Dir, "ui", "review_state.json") }

func (s ReviewStore) LoadAllReviewUIStates() map[string]reviewUIState {
	all := map[string]reviewUIState{}
	if s.Dir == "" {
		return all
	}
	if data, err := os.ReadFile(s.reviewStatePath()); err == nil {
		_ = json.Unmarshal(data, &all)
	}
	return all
}

func (s ReviewStore) LoadReviewUIState(reviewID string) reviewUIState {
	if s.Dir == "" || reviewID == "" {
		return reviewUIState{}
	}
	return s.LoadAllReviewUIStates()[reviewID]
}

func (s ReviewStore) UpdateReviewUIState(reviewID string, fn func(*reviewUIState)) error {
	if s.Dir == "" || !reviewIDPattern.MatchString(reviewID) {
		return nil
	}
	path := s.reviewStatePath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ok, err := lock.TryLockContext(ctx, 10*time.Millisecond); err != nil || !ok {
		return errors.New("review UI state is busy; retry")
	}
	defer lock.Unlock()
	all := s.LoadAllReviewUIStates()
	st := all[reviewID]
	fn(&st)
	all[reviewID] = st
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, ".review-state-*")
}

// SeenFiles returns the persisted file-path -> diff-fingerprint map for one review.
func (s ReviewStore) SeenFiles(reviewID string) map[string]string {
	out := map[string]string{}
	if s.Dir == "" || reviewID == "" {
		return out
	}
	all := s.readAllSeenFiles()
	for k, v := range all[reviewID] {
		out[k] = v
	}
	return out
}

func (s ReviewStore) readAllSeenFiles() map[string]map[string]string {
	all := map[string]map[string]string{}
	if s.Dir == "" {
		return all
	}
	if data, err := os.ReadFile(s.seenFilesPath()); err == nil {
		_ = json.Unmarshal(data, &all)
	}
	return all
}

// SaveSeenFiles atomically updates the seen file fingerprints for one review.
func (s ReviewStore) SaveSeenFiles(reviewID string, seen map[string]string) error {
	if s.Dir == "" || !reviewIDPattern.MatchString(reviewID) {
		return nil
	}
	path := s.seenFilesPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ok, err := lock.TryLockContext(ctx, 10*time.Millisecond); err != nil || !ok {
		return errors.New("seen file markers are busy; retry")
	}
	defer lock.Unlock()

	all := s.readAllSeenFiles()
	if len(seen) == 0 {
		delete(all, reviewID)
	} else {
		copied := make(map[string]string, len(seen))
		for k, v := range seen {
			copied[k] = v
		}
		all[reviewID] = copied
	}
	data, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, ".seen-files-*")
}

// LoadUIPrefs reads persisted layout preferences; missing or invalid files
// return zero values so startup always succeeds.
func (s ReviewStore) LoadUIPrefs() uiPrefs {
	var prefs uiPrefs
	if s.Dir == "" {
		return prefs
	}
	if data, err := os.ReadFile(s.prefsPath()); err == nil {
		_ = json.Unmarshal(data, &prefs)
	}
	return prefs
}

// SaveUIPrefs atomically writes local layout preferences.
func (s ReviewStore) SaveUIPrefs(prefs uiPrefs) error {
	if s.Dir == "" {
		return nil
	}
	path := s.prefsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if ok, err := lock.TryLockContext(ctx, 10*time.Millisecond); err != nil || !ok {
		return errors.New("ui preferences are busy; retry")
	}
	defer lock.Unlock()

	data, err := json.Marshal(prefs)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, ".prefs-*")
}

func atomicWriteFile(path string, data []byte, pattern string) error {
	f, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Close()
	} else {
		f.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// saveStartupConfig writes view/theme/wrap defaults to config.yaml atomically,
// preserving existing fields such as open-unread when present.
func saveStartupConfig(path string, cfg startupConfig) error {
	if path == "" {
		return errors.New("no config file path available")
	}
	if existing, err := readStartupConfig(path, false); err == nil {
		if cfg.SidebarGradient == nil && existing.SidebarGradient != nil {
			cfg.SidebarGradient = existing.SidebarGradient
		}
		if cfg.OpenUnread == nil && existing.OpenUnread != nil {
			cfg.OpenUnread = existing.OpenUnread
		}
		if cfg.NerdFonts == nil && existing.NerdFonts != nil {
			cfg.NerdFonts = existing.NerdFonts
		}
		if cfg.Launcher == nil && existing.Launcher != nil {
			cfg.Launcher = existing.Launcher
		}
		if cfg.OpenCommand == nil && existing.OpenCommand != nil {
			cfg.OpenCommand = existing.OpenCommand
		}
		if cfg.FocusCommand == nil && existing.FocusCommand != nil {
			cfg.FocusCommand = existing.FocusCommand
		}
		if cfg.SendCommand == nil && existing.SendCommand != nil {
			cfg.SendCommand = existing.SendCommand
		}
		if cfg.SiblingsCommand == nil && existing.SiblingsCommand != nil {
			cfg.SiblingsCommand = existing.SiblingsCommand
		}
		if cfg.ReuseScope == nil && existing.ReuseScope != nil {
			cfg.ReuseScope = existing.ReuseScope
		}
		if cfg.AutoApplyUpdates == nil && existing.AutoApplyUpdates != nil {
			cfg.AutoApplyUpdates = existing.AutoApplyUpdates
		}
		if cfg.GitStatusInterval == nil {
			cfg.GitStatusInterval = existing.GitStatusInterval
		}
	}
	if err := validateStartupConfig(path, cfg); err != nil {
		return err
	}
	// Write through a symlinked config, such as one kept in a dotfiles repo.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := yaml.Marshal(&cfg)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, ".config-*")
}
