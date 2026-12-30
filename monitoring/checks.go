package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The default output format of date(1), as written by backup.sh.
const dateLayout = "Mon Jan _2 15:04:05 MST 2006"

// thresholds are the limits of the checks, adjustable in the config file.
type thresholds struct {
	MaxLoad1      float64       `yaml:"maxLoad1"`
	MaxLoad5      float64       `yaml:"maxLoad5"`
	MaxLoad15     float64       `yaml:"maxLoad15"`
	MinFreeMemKB  int           `yaml:"minFreeMemKB"`
	MaxDiskUsage  int           `yaml:"maxDiskUsage"`
	LocalMaxAge   time.Duration `yaml:"localMaxAge"`
	RemoteMaxAge  time.Duration `yaml:"remoteMaxAge"`
	RunningMaxAge time.Duration `yaml:"runningMaxAge"`
}

// defaultThresholds apply to everything the config file does not set.
func defaultThresholds() thresholds {
	return thresholds{
		MaxLoad1:      1.0,
		MaxLoad5:      0.75,
		MaxLoad15:     0.5,
		MinFreeMemKB:  200000,
		MaxDiskUsage:  85,
		LocalMaxAge:   25 * time.Hour,
		RemoteMaxAge:  2 * time.Hour,
		RunningMaxAge: 4 * time.Hour,
	}
}

var (
	separatorLineRe = regexp.MustCompile(`^#+$`)
	backupDiskRe    = regexp.MustCompile(`^/.*/mnt/backup`)
	remoteLogRe     = regexp.MustCompile(`^(\d+)_(\w+)_(\w+)$`)
)

func checkCPU(path string, limits thresholds) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("could not read load: %w", err)
	}

	var load1, load5, load15 float64
	if _, err := fmt.Sscan(string(data), &load1, &load5, &load15); err != nil {
		return fmt.Errorf("could not parse load: %w", err)
	}

	if load1 > limits.MaxLoad1 || load5 > limits.MaxLoad5 || load15 > limits.MaxLoad15 {
		return fmt.Errorf("load average too high: %.2f %.2f %.2f", load1, load5, load15)
	}
	return nil
}

// checkMemory counts MemFree plus Cached as available memory.
func checkMemory(path string, limits thresholds) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("could not read memory info: %w", err)
	}

	free, found := 0, 0
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || (fields[0] != "MemFree:" && fields[0] != "Cached:") {
			continue
		}
		kb, err := strconv.Atoi(fields[1])
		if err != nil {
			return fmt.Errorf("could not parse memory info: %w", err)
		}
		free += kb
		found++
	}

	if found != 2 {
		return errors.New("could not parse memory info: MemFree or Cached missing")
	}
	if free < limits.MinFreeMemKB {
		return fmt.Errorf("only %d kB memory free or cached", free)
	}
	return nil
}

// checkLocalBackup verifies the tail of the log written by backup.sh, falling
// back to the rotated log if the current one is empty.
func checkLocalBackup(path string, now time.Time, limits thresholds) error {
	data, err := os.ReadFile(path)
	if err == nil && len(data) == 0 {
		data, err = os.ReadFile(path + ".1")
	}
	if err != nil {
		return fmt.Errorf("could not read backup log: %w", err)
	}

	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	last := len(lines) - 1
	if last < 2 || !separatorLineRe.MatchString(lines[last]) {
		return errors.New("backup log does not end with a finished run")
	}

	finished, err := time.ParseInLocation(dateLayout, lines[last-1], now.Location())
	if err != nil {
		return fmt.Errorf("no finish date in backup log: %q", lines[last-1])
	}
	if lines[last-2] != "Backup finished" {
		return fmt.Errorf("backup did not finish successfully: %q", lines[last-2])
	}
	if now.Sub(finished) > limits.LocalMaxAge {
		return fmt.Errorf("last backup is too old: %s", lines[last-1])
	}

	return checkBackupDisk(lines[:last-2], limits.MaxDiskUsage)
}

// checkBackupDisk searches backwards for the df line of the backup disk.
func checkBackupDisk(lines []string, maxUsage int) error {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "Filesystem") {
			break
		}
		if !backupDiskRe.MatchString(lines[i]) {
			continue
		}
		fields := strings.Fields(lines[i])
		if len(fields) < 5 {
			break
		}
		usage, err := strconv.Atoi(strings.TrimSuffix(fields[4], "%"))
		if err != nil {
			break
		}
		if usage >= maxUsage {
			return fmt.Errorf("low backup storage: disk is %d%% full", usage)
		}
		return nil
	}
	return errors.New("could not determine the usage of the backup disk")
}

// checkRemoteBackup looks at the newest log file in dir, named
// <unix timestamp>_<state>_<trigger>.
func checkRemoteBackup(dir string, now time.Time, limits thresholds) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("could not read remote backup logs: %w", err)
	}

	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, ".") && !strings.Contains(name, "tar.gz") {
			names = append(names, name)
		}
	}

	maxAge := limits.RemoteMaxAge
	for i := len(names) - 1; i >= 0; i-- {
		match := remoteLogRe.FindStringSubmatch(names[i])
		if match == nil {
			return fmt.Errorf("unexpected remote backup log name: %s", names[i])
		}

		// A run in progress says nothing yet, so judge the one before it.
		if match[2] == "Running" && i == len(names)-1 {
			maxAge = limits.RunningMaxAge
			continue
		}
		if match[2] != "Success" {
			return fmt.Errorf("last remote backup was not successful: %s", names[i])
		}

		timestamp, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil {
			return fmt.Errorf("unexpected timestamp in %s: %w", names[i], err)
		}
		if now.Sub(time.Unix(timestamp, 0)) > maxAge {
			return fmt.Errorf("last successful remote backup is too old: %s", names[i])
		}
		return nil
	}
	return errors.New("no finished remote backup found")
}
