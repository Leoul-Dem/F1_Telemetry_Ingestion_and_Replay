package main

import (
	"fmt"
	"strings"
	"time"
)

type timeWindow struct {
	Start time.Time
	End   time.Time
}

type stintRow struct {
	SessionID      int
	DriverID       int
	StintNumber    int
	Compound       string
	LapStart       int
	LapEnd         *int
	TireAgeAtStart *int
}

type positionRow struct {
	SessionID  int
	DriverID   int
	ObservedAt time.Time
	Position   int
}

type carDataRow struct {
	SessionID  int
	DriverID   int
	ObservedAt time.Time
	Speed      int
	RPM        int
	NGear      int
	Throttle   int
	Brake      int
}

type locationRow struct {
	SessionID  int
	DriverID   int
	ObservedAt time.Time
	X          float64
	Y          float64
	Z          float64
}

type intervalRow struct {
	SessionID   int
	DriverID    int
	ObservedAt  time.Time
	Interval    any
	GapToLeader any
}

func parseTime(value string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse timestamp %q: %w", value, err)
	}
	return parsed, nil
}

func parseOptionalTime(value string) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	parsed, err := parseTime(value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func splitTimeRange(start, end time.Time, size time.Duration) ([]timeWindow, error) {
	if !end.After(start) {
		return nil, fmt.Errorf("end time %s must follow start time %s", end, start)
	}
	if size <= 0 {
		return nil, fmt.Errorf("window size must be positive")
	}

	windows := make([]timeWindow, 0, int(end.Sub(start)/size)+1)
	for windowStart := start; windowStart.Before(end); {
		windowEnd := windowStart.Add(size)
		if windowEnd.After(end) {
			windowEnd = end
		}
		windows = append(windows, timeWindow{Start: windowStart, End: windowEnd})
		windowStart = windowEnd
	}
	return windows, nil
}

func incrementalWindows(
	start time.Time,
	end time.Time,
	latest *time.Time,
	size time.Duration,
) ([]timeWindow, error) {
	if latest != nil && !latest.Before(start) {
		// OpenF1 emits microseconds but truncates comparison filters to
		// milliseconds. Start at the next millisecond to avoid replaying the
		// watermark row.
		start = latest.Truncate(time.Millisecond).Add(time.Millisecond)
	}
	if !start.Before(end) {
		return nil, nil
	}
	return splitTimeRange(start, end, size)
}

func normalizeSessionType(sessionType, sessionName string) (string, error) {
	switch strings.TrimSpace(sessionName) {
	case "Sprint Qualifying", "Sprint Shootout":
		return "Sprint Qualifying", nil
	case "Sprint", "Sprint Race":
		return "Sprint", nil
	}

	switch strings.TrimSpace(sessionType) {
	case "Practice":
		return "Practice", nil
	case "Qualifying":
		return "Qualifying", nil
	case "Race":
		return "Race", nil
	case "Sprint Qualifying", "Sprint Shootout":
		return "Sprint Qualifying", nil
	case "Sprint", "Sprint Race":
		return "Sprint", nil
	default:
		return "", fmt.Errorf("unsupported session type %q", sessionType)
	}
}

func optionalString(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func transformStints(data []Stint, driverIDs map[int]int) ([]stintRow, int) {
	rows := make([]stintRow, 0, len(data))
	skipped := 0
	for _, stint := range data {
		driverID, found := driverIDs[stint.DriverNumber]
		if !found {
			skipped++
			continue
		}
		rows = append(rows, stintRow{
			SessionID:      stint.SessionKey,
			DriverID:       driverID,
			StintNumber:    stint.StintNumber,
			Compound:       strings.TrimSpace(stint.Compound),
			LapStart:       stint.LapStart,
			LapEnd:         stint.LapEnd,
			TireAgeAtStart: stint.TyreAgeAtStart,
		})
	}
	return rows, skipped
}

func transformPositions(data []PositionData, driverIDs map[int]int) ([]positionRow, int, error) {
	rows := make([]positionRow, 0, len(data))
	skipped := 0
	for _, point := range data {
		driverID, found := driverIDs[point.DriverNumber]
		if !found {
			skipped++
			continue
		}
		observedAt, err := parseTime(point.Date)
		if err != nil {
			return nil, skipped, err
		}
		rows = append(rows, positionRow{
			SessionID:  point.SessionKey,
			DriverID:   driverID,
			ObservedAt: observedAt,
			Position:   point.Position,
		})
	}
	return rows, skipped, nil
}

func transformCarData(data []CarData, driverIDs map[int]int) ([]carDataRow, int, error) {
	rows := make([]carDataRow, 0, len(data))
	skipped := 0
	for _, point := range data {
		driverID, found := driverIDs[point.DriverNumber]
		if !found {
			skipped++
			continue
		}
		observedAt, err := parseTime(point.Date)
		if err != nil {
			return nil, skipped, err
		}
		rows = append(rows, carDataRow{
			SessionID:  point.SessionKey,
			DriverID:   driverID,
			ObservedAt: observedAt,
			Speed:      point.Speed,
			RPM:        point.RPM,
			NGear:      point.NGear,
			Throttle:   point.Throttle,
			Brake:      point.Brake,
		})
	}
	return rows, skipped, nil
}

func transformLocations(data []LocationPoint, driverIDs map[int]int) ([]locationRow, int, error) {
	rows := make([]locationRow, 0, len(data))
	skipped := 0
	for _, point := range data {
		driverID, found := driverIDs[point.DriverNumber]
		if !found {
			skipped++
			continue
		}
		observedAt, err := parseTime(point.Date)
		if err != nil {
			return nil, skipped, err
		}
		rows = append(rows, locationRow{
			SessionID:  point.SessionKey,
			DriverID:   driverID,
			ObservedAt: observedAt,
			X:          point.X,
			Y:          point.Y,
			Z:          point.Z,
		})
	}
	return rows, skipped, nil
}

func transformIntervals(data []Interval, driverIDs map[int]int) ([]intervalRow, int, error) {
	rows := make([]intervalRow, 0, len(data))
	skipped := 0
	for _, point := range data {
		driverID, found := driverIDs[point.DriverNumber]
		if !found {
			skipped++
			continue
		}
		observedAt, err := parseTime(point.Date)
		if err != nil {
			return nil, skipped, err
		}
		rows = append(rows, intervalRow{
			SessionID:   point.SessionKey,
			DriverID:    driverID,
			ObservedAt:  observedAt,
			Interval:    point.IntervalValue,
			GapToLeader: point.GapToLeader,
		})
	}
	return rows, skipped, nil
}
