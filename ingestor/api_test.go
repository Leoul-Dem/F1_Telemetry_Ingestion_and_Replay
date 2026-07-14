package main

import (
	"strings"
	"testing"
	"time"
)

func TestSessionsAfterURLUsesStrictDateComparison(t *testing.T) {
	latest := time.Date(2024, time.December, 8, 13, 0, 0, 0, time.UTC)

	requestURL := sessionsAfterURL(latest)
	if strings.Contains(requestURL, "date_start%3E=") {
		t.Fatalf("sessions URL contains key/value separator after comparison operator: %s", requestURL)
	}
	if !strings.Contains(requestURL, "date_start%3E2024-12-08T13%3A00%3A00Z") {
		t.Fatalf("sessions URL lacks strict lower bound: %s", requestURL)
	}
}

func TestTelemetryURLUsesOpenF1ComparisonSyntax(t *testing.T) {
	start := time.Date(2024, time.March, 2, 15, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)

	requestURL := telemetryURL(baseCarDataURL, 9472, start, end)
	if strings.Contains(requestURL, "date%3E%3D=") || strings.Contains(requestURL, "date%3C=") {
		t.Fatalf("telemetry URL contains key/value separator after comparison operator: %s", requestURL)
	}
	if !strings.Contains(requestURL, "date%3E%3D2024-03-02T15%3A00%3A00Z") {
		t.Fatalf("telemetry URL lacks lower bound: %s", requestURL)
	}
	if !strings.Contains(requestURL, "date%3C2024-03-02T15%3A30%3A00Z") {
		t.Fatalf("telemetry URL lacks upper bound: %s", requestURL)
	}

	positionURL := telemetryURL(basePositionURL, 9472, start, end)
	if !strings.HasPrefix(positionURL, basePositionURL+"?session_key=9472") {
		t.Fatalf("position URL uses wrong endpoint or session: %s", positionURL)
	}
}
