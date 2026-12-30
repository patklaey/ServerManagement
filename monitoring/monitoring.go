package main

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	"ServerManagement/utils"

	"gopkg.in/yaml.v3"
)

type configuration struct {
	Backup struct {
		Local  string `yaml:"local"`
		Remote string `yaml:"remote"`
	} `yaml:"backup"`
	Thresholds thresholds             `yaml:"thresholds"`
	PagerDuty  *utils.PagerdutyConfig `yaml:"pagerduty"`
}

// check is one independently alerted issue. run returns nil if all is well,
// otherwise an error describing the problem (including "could not check").
type check struct {
	key     string
	title   string
	run     func() error
	details func() string
}

type incidentStore interface {
	findOpen(key string) (ids []string, err error)
	create(options utils.IncidentOptions) error
	resolve(id string) error
}

type pagerDutyStore struct {
	config *utils.PagerdutyConfig
}

func (s pagerDutyStore) findOpen(key string) ([]string, error) {
	incidents, err := utils.FindOpenIncidents(key, s.config)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(incidents))
	for _, incident := range incidents {
		ids = append(ids, incident.ID)
	}
	return ids, nil
}

func (s pagerDutyStore) create(options utils.IncidentOptions) error {
	_, err := utils.CreateIncident(options, s.config, log.Default())
	return err
}

func (s pagerDutyStore) resolve(id string) error {
	return utils.ResolveIncident(id, s.config)
}

func main() {
	configPath := flag.String("config", "", "Path to configuration file")
	flag.StringVar(configPath, "c", "", "Path to configuration file (shorthand)")
	flag.Parse()
	log.SetOutput(os.Stdout)

	if *configPath == "" {
		log.Fatal("No configuration file passed! Use -c or --config")
	}

	config, err := loadConfig(*configPath)
	if err != nil {
		log.Fatal(err)
	}

	checks := []check{
		{
			key:     "monitoring-cpu",
			title:   "High CPU load",
			run:     func() error { return checkCPU("/proc/loadavg", config.Thresholds) },
			details: func() string { return commandOutput("top", "-n", "1", "-b") },
		},
		{
			key:   "monitoring-memory",
			title: "Low free memory",
			run:   func() error { return checkMemory("/proc/meminfo", config.Thresholds) },
			details: func() string {
				return commandOutput("free", "-m") + "\n" + commandOutput("top", "-o", "%MEM", "-n", "1", "-b")
			},
		},
		{
			key:     "monitoring-local-backup",
			title:   "Local backup problem",
			run:     func() error { return checkLocalBackup(config.Backup.Local, time.Now(), config.Thresholds) },
			details: func() string { return commandOutput("tail", "-n", "20", config.Backup.Local) },
		},
		{
			key:   "monitoring-remote-backup",
			title: "Remote backup problem",
			run:   func() error { return checkRemoteBackup(config.Backup.Remote, time.Now(), config.Thresholds) },
		},
	}

	if !runChecks(checks, pagerDutyStore{config.PagerDuty}) {
		os.Exit(1)
	}
}

// runChecks syncs PagerDuty with the outcome of every check and reports
// whether all PagerDuty calls succeeded.
func runChecks(checks []check, store incidentStore) bool {
	ok := true
	for _, c := range checks {
		if err := syncIncident(c, store); err != nil {
			log.Printf("%s: PagerDuty error: %v", c.key, err)
			ok = false
		}
	}
	return ok
}

// syncIncident opens an incident for a new problem, leaves an already open one
// untouched and resolves it once the problem is gone.
func syncIncident(c check, store incidentStore) error {
	problem := c.run()
	if problem != nil {
		log.Printf("%s: %v", c.key, problem)
	}

	open, err := store.findOpen(c.key)
	if err != nil {
		return fmt.Errorf("looking for open incidents: %w", err)
	}

	if problem == nil {
		for _, id := range open {
			if err := store.resolve(id); err != nil {
				return fmt.Errorf("resolving incident %s: %w", id, err)
			}
			log.Printf("%s: problem gone, resolved incident %s", c.key, id)
		}
		if len(open) == 0 {
			log.Printf("%s: OK", c.key)
		}
		return nil
	}

	if len(open) > 0 {
		log.Printf("%s: incident already open, leaving it untouched", c.key)
		return nil
	}

	body := problem.Error()
	if c.details != nil {
		body += "\n\n" + c.details()
	}
	host, _ := os.Hostname()
	if err := store.create(utils.IncidentOptions{
		Title:       fmt.Sprintf("%s on %s", c.title, host),
		BodyDetails: body,
		Urgency:     utils.UrgencyLow,
		IncidentKey: c.key,
	}); err != nil {
		return fmt.Errorf("creating incident: %w", err)
	}
	log.Printf("%s: incident created", c.key)
	return nil
}

// commandOutput returns at most the first 40 lines of a command's output.
func commandOutput(name string, args ...string) string {
	output, err := exec.Command(name, args...).CombinedOutput()
	lines := strings.SplitAfter(string(output), "\n")
	result := strings.Join(lines[:min(len(lines), 40)], "")
	if err != nil {
		result += fmt.Sprintf("\n%s failed: %v", name, err)
	}
	return result
}

func loadConfig(path string) (*configuration, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	config := configuration{Thresholds: defaultThresholds()}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	// Reject unknown keys, so a misspelled threshold is not silently ignored.
	decoder.KnownFields(true)
	if err := decoder.Decode(&config); err != nil {
		return nil, fmt.Errorf("parsing config file: %w", err)
	}

	if config.Backup.Local == "" || config.Backup.Remote == "" || config.PagerDuty == nil {
		return nil, fmt.Errorf("config needs backup.local, backup.remote and pagerduty")
	}
	return &config, nil
}
