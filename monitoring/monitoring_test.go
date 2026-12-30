package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ServerManagement/utils"
)

type fakeStore struct {
	open     map[string]string
	created  []string
	resolved []string
	findErr  error
}

func (f *fakeStore) findOpen(key string) ([]string, error) {
	if id, ok := f.open[key]; ok {
		return []string{id}, nil
	}
	return nil, f.findErr
}

func (f *fakeStore) create(options utils.IncidentOptions) error {
	f.created = append(f.created, options.IncidentKey)
	f.open[options.IncidentKey] = "id-" + options.IncidentKey
	return nil
}

func (f *fakeStore) resolve(id string) error {
	f.resolved = append(f.resolved, id)
	for key, openID := range f.open {
		if openID == id {
			delete(f.open, key)
		}
	}
	return nil
}

func TestIncidentLifecycle(t *testing.T) {
	var localProblem, remoteProblem error
	checks := []check{
		{key: "local", run: func() error { return localProblem }},
		{key: "remote", run: func() error { return remoteProblem }},
	}
	store := &fakeStore{open: map[string]string{}}
	expect := func(created, resolved int) {
		t.Helper()
		if !runChecks(checks, store) {
			t.Fatal("runChecks() = false")
		}
		if len(store.created) != created || len(store.resolved) != resolved {
			t.Fatalf("created %v, resolved %v, want %d and %d", store.created, store.resolved, created, resolved)
		}
	}

	expect(0, 0)
	localProblem = errors.New("broken")
	expect(1, 0)
	expect(1, 0)
	remoteProblem = errors.New("broken too")
	expect(2, 0)
	localProblem = nil
	expect(2, 1)
	if _, ok := store.open["remote"]; !ok {
		t.Error("remote incident should still be open")
	}
}

func TestNothingIsCreatedWhenLookupFails(t *testing.T) {
	store := &fakeStore{open: map[string]string{}, findErr: errors.New("api down")}
	checks := []check{{key: "cpu", run: func() error { return errors.New("high") }}}

	if runChecks(checks, store) || len(store.created) != 0 {
		t.Errorf("expected failure without new incidents, created %v", store.created)
	}
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckCPU(t *testing.T) {
	if err := checkCPU(writeFile(t, "0.90 0.70 0.40 1/200 1234\n"), defaultThresholds()); err != nil {
		t.Errorf("normal load: %v", err)
	}
	if err := checkCPU(writeFile(t, "0.10 0.10 0.60 1/200 1234\n"), defaultThresholds()); err == nil {
		t.Error("expected a problem for high 15 minute load")
	}
}

func TestLoadConfigThresholds(t *testing.T) {
	const base = "backup:\n  local: a\n  remote: b\npagerduty:\n  from: c\n"

	config, err := loadConfig(writeFile(t, base))
	if err != nil || config.Thresholds != defaultThresholds() {
		t.Fatalf("without thresholds: %+v, %v", config, err)
	}

	config, err = loadConfig(writeFile(t, base+"thresholds:\n  maxLoad1: 4\n  localMaxAge: 48h\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := defaultThresholds()
	want.MaxLoad1 = 4
	want.LocalMaxAge = 48 * time.Hour
	if config.Thresholds != want {
		t.Errorf("partial thresholds = %+v, want %+v", config.Thresholds, want)
	}

	if _, err := loadConfig(writeFile(t, base+"thresholds:\n  maxLaod1: 4\n")); err == nil {
		t.Error("expected an error for a misspelled threshold")
	}
}

// The shipped example must stay loadable and match the defaults.
func TestExampleConfigMatchesDefaults(t *testing.T) {
	config, err := loadConfig("monitoring.yaml")
	if err != nil || config.Thresholds != defaultThresholds() {
		t.Errorf("example config: %+v, %v", config, err)
	}
}

func TestCheckMemory(t *testing.T) {
	const format = "MemFree: %d kB\nCached: %d kB\nSwapCached: 999999 kB\n"
	if err := checkMemory(writeFile(t, fmt.Sprintf(format, 150000, 60000)), defaultThresholds()); err != nil {
		t.Errorf("enough memory: %v", err)
	}
	if err := checkMemory(writeFile(t, fmt.Sprintf(format, 100000, 50000)), defaultThresholds()); err == nil {
		t.Error("expected a low memory problem")
	}
}

func TestCheckLocalBackup(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	log := func(usage, result, date string) string {
		return "Filesystem      Size  Used Avail Use% Mounted on\n" +
			"/dev/sdb1       1.8T  1.0T  800G  " + usage + " /mnt/backup\n" +
			"\n" + result + "\n" + date + "\n########\n"
	}
	const fresh = "Wed Dec  9 03:00:00 UTC 2026"

	tests := []struct {
		name    string
		content string
		wantOK  bool
	}{
		{"success", log("56%", "Backup finished", fresh), true},
		{"disk full", log("85%", "Backup finished", fresh), false},
		{"errors", log("56%", "Backup finished with errors", fresh), false},
		{"too old", log("56%", "Backup finished", "Mon Dec  7 03:00:00 UTC 2026"), false},
		{"still running", "########\nStarting backup\n" + fresh + "\n", false},
		{"no disk line", "Backup finished\n" + fresh + "\n########\n", false},
	}

	for _, tt := range tests {
		err := checkLocalBackup(writeFile(t, tt.content), now, defaultThresholds())
		if (err == nil) != tt.wantOK {
			t.Errorf("%s: err = %v, wantOK %v", tt.name, err, tt.wantOK)
		}
	}
}

func TestCheckRemoteBackup(t *testing.T) {
	now := time.Unix(1800000000, 0)
	name := func(age time.Duration, state string) string {
		return fmt.Sprintf("%d_%s_Scheduled", now.Add(-age).Unix(), state)
	}

	tests := []struct {
		name   string
		files  []string
		wantOK bool
	}{
		{"recent success", []string{name(time.Hour, "Success")}, true},
		{"old success", []string{name(3*time.Hour, "Success")}, false},
		{"failure", []string{name(time.Hour, "Failure")}, false},
		{"running after success", []string{name(3*time.Hour, "Success"), name(time.Minute, "Running")}, true},
		{"only running", []string{name(time.Minute, "Running")}, false},
		{"empty", nil, false},
	}

	for _, tt := range tests {
		dir := t.TempDir()
		for _, file := range tt.files {
			if err := os.WriteFile(filepath.Join(dir, file), nil, 0644); err != nil {
				t.Fatal(err)
			}
		}
		err := checkRemoteBackup(dir, now, defaultThresholds())
		if (err == nil) != tt.wantOK {
			t.Errorf("%s: err = %v, wantOK %v", tt.name, err, tt.wantOK)
		}
	}
}
