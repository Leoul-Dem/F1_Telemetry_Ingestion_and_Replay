package main

import (
	"strings"
	"testing"
	"time"
)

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
}
