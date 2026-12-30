package utils

import (
	"context"
	"fmt"
	"log"

	pagerduty "github.com/PagerDuty/go-pagerduty"
)

type PagerdutyConfig struct {
	AuthToken string `yaml:"authToken"`
	ServiceId string `yaml:"serviceId"`
	From      string `yaml:"from"`
}

type IncidentOptions struct {
	BodyDetails string
	Title       string
	Urgency     string
	// IncidentKey identifies the issue, so an open incident can be found again.
	IncidentKey string
}

const (
	UrgencyLow  = "low"
	UrgencyHigh = "high"
)

func CreateIncident(options IncidentOptions, config *PagerdutyConfig, logger *log.Logger) (*pagerduty.Incident, error) {
	if config == nil {
		return nil, fmt.Errorf("Failed to load configuration file")
	}

	serviceRef := pagerduty.APIReference{
		ID:   config.ServiceId,
		Type: "service_reference",
	}

	incidentBody := pagerduty.APIDetails{
		Type:    "incident_body",
		Details: options.BodyDetails,
	}

	ctx := context.Background()
	client := pagerduty.NewClient(config.AuthToken)
	pagerDutyOptions := pagerduty.CreateIncidentOptions{
		Title:       options.Title,
		Service:     &serviceRef,
		Urgency:     options.Urgency,
		IncidentKey: options.IncidentKey,
		Body:        &incidentBody,
	}
	incident, err := client.CreateIncidentWithContext(ctx, config.From, &pagerDutyOptions)
	if err != nil {
		return nil, err
	}
	return incident, nil
}

// FindOpenIncidents returns the triggered or acknowledged incidents of the
// configured service that carry incidentKey.
func FindOpenIncidents(incidentKey string, config *PagerdutyConfig) ([]pagerduty.Incident, error) {
	client := pagerduty.NewClient(config.AuthToken)
	response, err := client.ListIncidentsWithContext(context.Background(), pagerduty.ListIncidentsOptions{
		ServiceIDs:  []string{config.ServiceId},
		Statuses:    []string{"triggered", "acknowledged"},
		IncidentKey: incidentKey,
		// Without this, long-running incidents fall outside the default time window.
		DateRange: "all",
	})
	if err != nil {
		return nil, err
	}
	return response.Incidents, nil
}

func ResolveIncident(incidentID string, config *PagerdutyConfig) error {
	client := pagerduty.NewClient(config.AuthToken)
	_, err := client.ManageIncidentsWithContext(context.Background(), config.From,
		[]pagerduty.ManageIncidentsOptions{{ID: incidentID, Status: "resolved"}})
	return err
}
