package main

import (
	"testing"
	"time"
)

func TestSplitTimeRange(t *testing.T) {
	start := time.Date(2026, time.July, 9, 12, 0, 0, 0, time.UTC)
	end := start.Add(12 * time.Minute)

	windows, err := splitTimeRange(start, end, 5*time.Minute)
	if err != nil {
		t.Fatalf("splitTimeRange returned an error: %v", err)
	}
	if len(windows) != 3 {
		t.Fatalf("got %d windows, want 3", len(windows))
	}
	if !windows[0].Start.Equal(start) || !windows[2].End.Equal(end) {
		t.Fatalf("windows do not cover requested range: %#v", windows)
	}
	for index := 1; index < len(windows); index++ {
		if !windows[index-1].End.Equal(windows[index].Start) {
			t.Fatalf("windows %d and %d are not contiguous", index-1, index)
		}
	}
}

func TestIncrementalWindowsStartAfterLatestPoint(t *testing.T) {
	start := time.Date(2026, time.July, 9, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	latest := start.Add(12 * time.Minute)

	windows, err := incrementalWindows(start, end, &latest, 5*time.Minute)
	if err != nil {
		t.Fatalf("incrementalWindows returned an error: %v", err)
	}
	if len(windows) != 4 {
		t.Fatalf("got %d windows, want 4", len(windows))
	}
	if !windows[0].Start.Equal(latest.Truncate(time.Millisecond).Add(time.Millisecond)) {
		t.Fatalf("first window starts at %s, want after %s", windows[0].Start, latest)
	}
	if !windows[len(windows)-1].End.Equal(end) {
		t.Fatalf("last window ends at %s, want %s", windows[len(windows)-1].End, end)
	}
}

func TestIncrementalWindowsReturnsEmptyWhenComplete(t *testing.T) {
	start := time.Date(2026, time.July, 9, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	latest := end

	windows, err := incrementalWindows(start, end, &latest, 5*time.Minute)
	if err != nil {
		t.Fatalf("incrementalWindows returned an error: %v", err)
	}
	if len(windows) != 0 {
		t.Fatalf("got %d windows, want none", len(windows))
	}
}

func TestNormalizeSessionType(t *testing.T) {
	tests := []struct {
		sessionType string
		sessionName string
		expected    string
	}{
		{sessionType: "Practice", sessionName: "Practice 1", expected: "Practice"},
		{sessionType: "Qualifying", sessionName: "Qualifying", expected: "Qualifying"},
		{sessionType: "Race", sessionName: "Race", expected: "Race"},
		{sessionType: "Qualifying", sessionName: "Sprint Qualifying", expected: "Sprint Qualifying"},
		{sessionType: "Race", sessionName: "Sprint", expected: "Sprint"},
	}
	for _, test := range tests {
		actual, err := normalizeSessionType(test.sessionType, test.sessionName)
		if err != nil {
			t.Errorf("normalizeSessionType(%q, %q): %v", test.sessionType, test.sessionName, err)
			continue
		}
		if actual != test.expected {
			t.Errorf("normalizeSessionType(%q, %q) = %q, want %q",
				test.sessionType, test.sessionName, actual, test.expected)
		}
	}
}

func TestTransformStints(t *testing.T) {
	lapEnd := 20
	tireAge := 3
	data := []Stint{
		{
			SessionKey: 9158, DriverNumber: 1, StintNumber: 1,
			Compound: " SOFT ", LapStart: 1, LapEnd: &lapEnd, TyreAgeAtStart: &tireAge,
		},
		{SessionKey: 9158, DriverNumber: 99, StintNumber: 1, LapStart: 1},
	}

	rows, skipped := transformStints(data, map[int]int{1: 42})
	if len(rows) != 1 || skipped != 1 {
		t.Fatalf("got %d rows and %d skipped, want 1 and 1", len(rows), skipped)
	}
	row := rows[0]
	if row.DriverID != 42 || row.SessionID != 9158 || row.StintNumber != 1 ||
		row.Compound != "SOFT" || row.LapStart != 1 || row.LapEnd == nil || *row.LapEnd != 20 ||
		row.TireAgeAtStart == nil || *row.TireAgeAtStart != 3 {
		t.Fatalf("unexpected transformed row: %#v", row)
	}
}

func TestTransformPositions(t *testing.T) {
	data := []PositionData{
		{
			SessionKey: 9158, DriverNumber: 1,
			Date: "2023-09-15T09:30:00.295000+00:00", Position: 1,
		},
		{
			SessionKey: 9158, DriverNumber: 99,
			Date: "2023-09-15T09:30:00.295000+00:00", Position: 2,
		},
	}

	rows, skipped, err := transformPositions(data, map[int]int{1: 42})
	if err != nil {
		t.Fatalf("transformPositions returned an error: %v", err)
	}
	if len(rows) != 1 || skipped != 1 {
		t.Fatalf("got %d rows and %d skipped, want 1 and 1", len(rows), skipped)
	}
	if rows[0].DriverID != 42 || rows[0].SessionID != 9158 || rows[0].Position != 1 {
		t.Fatalf("unexpected transformed row: %#v", rows[0])
	}
}

func TestTransformCarData(t *testing.T) {
	data := []CarData{
		{
			SessionKey: 9158, DriverNumber: 1, Date: "2023-09-15T09:30:00.295000+00:00",
			Speed: 300, RPM: 12000, NGear: 8, Throttle: 100, Brake: 0,
		},
		{SessionKey: 9158, DriverNumber: 99, Date: "2023-09-15T09:30:00.295000+00:00"},
	}

	rows, skipped, err := transformCarData(data, map[int]int{1: 42})
	if err != nil {
		t.Fatalf("transformCarData returned an error: %v", err)
	}
	if len(rows) != 1 || skipped != 1 {
		t.Fatalf("got %d rows and %d skipped, want 1 and 1", len(rows), skipped)
	}
	if rows[0].DriverID != 42 || rows[0].SessionID != 9158 || rows[0].Speed != 300 {
		t.Fatalf("unexpected transformed row: %#v", rows[0])
	}
}

func TestTransformIntervals(t *testing.T) {
	data := []Interval{
		{
			SessionKey: 9158, DriverNumber: 1, Date: "2023-09-15T09:30:00.295000+00:00",
			IntervalValue: 1.234, GapToLeader: "+1 LAP",
		},
		{SessionKey: 9158, DriverNumber: 99, Date: "2023-09-15T09:30:00.295000+00:00"},
	}

	rows, skipped, err := transformIntervals(data, map[int]int{1: 42})
	if err != nil {
		t.Fatalf("transformIntervals returned an error: %v", err)
	}
	if len(rows) != 1 || skipped != 1 {
		t.Fatalf("got %d rows and %d skipped, want 1 and 1", len(rows), skipped)
	}
	if rows[0].DriverID != 42 || rows[0].SessionID != 9158 || rows[0].Interval != 1.234 ||
		rows[0].GapToLeader != "+1 LAP" {
		t.Fatalf("unexpected transformed row: %#v", rows[0])
	}
}
