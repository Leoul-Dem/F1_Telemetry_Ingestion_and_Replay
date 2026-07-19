package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sort"
	"syscall"
	"time"

	"github.com/joho/godotenv"
)

const defaultDatabaseURL = "postgres://postgres:f1password@localhost:5432/telemetry_db?sslmode=disable"

type options struct {
	DatabaseURL      string
	Year             int
	SessionKey       int
	StartSessionKey  int
	EndSessionKey    int
	FullRefresh      bool
	WindowSize       time.Duration
	TelemetryPadding time.Duration
	RequestTimeout   time.Duration
	MaxRetries       int
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	_ = godotenv.Load()
	configuration := parseOptions()
	if err := configuration.validate(); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := ConnectDatabase(ctx, configuration.DatabaseURL)
	if err != nil {
		return err
	}
	defer database.Close()

	client := NewOpenF1Client(configuration.RequestTimeout, configuration.MaxRetries)
	var latestSessionStart *time.Time
	if !configuration.FullRefresh && configuration.SessionKey == 0 {
		latestSessionStart, err = database.LatestCompletedSessionStart(ctx)
		if err != nil {
			return err
		}
		if latestSessionStart != nil {
			log.Printf("Latest completed session starts at %s", latestSessionStart.UTC().Format(time.RFC3339))
		}
	}
	sessions, err := sessionsToIngest(ctx, client, configuration, latestSessionStart, time.Now().UTC())
	if err != nil {
		return err
	}
	if len(sessions) == 0 {
		log.Printf("No new sessions available")
		return nil
	}

	for index, session := range sessions {
		if session.IsCancelled {
			log.Printf("Skipping cancelled session %d", session.SessionKey)
			continue
		}
		sessionType, err := normalizeSessionType(session.SessionType, session.SessionName)
		if err != nil {
			log.Printf("Skipping session %d: %v", session.SessionKey, err)
			continue
		}
		if sessionType == "Practice" {
			log.Printf("Skipping practice session %d (%s)", session.SessionKey, session.SessionName)
			continue
		}
		log.Printf("Ingesting session %d (%s, %d/%d)",
			session.SessionKey, session.SessionName, index+1, len(sessions))
		if err := ingestSession(ctx, client, database, session, configuration); err != nil {
			return fmt.Errorf("ingest session %d: %w", session.SessionKey, err)
		}
	}
	return nil
}

func parseOptions() options {
	configuration := options{}
	flag.StringVar(&configuration.DatabaseURL, "database-url", envOrDefault("DATABASE_URL", defaultDatabaseURL),
		"PostgreSQL connection URL")
	flag.IntVar(&configuration.Year, "year", time.Now().UTC().Year(),
		"bootstrap or full-refresh season year")
	flag.IntVar(&configuration.SessionKey, "session-key", 0,
		"single OpenF1 session key; overrides -year")
	flag.IntVar(&configuration.StartSessionKey, "start-session-key", 0,
		"start a season range at this session key")
	flag.IntVar(&configuration.EndSessionKey, "end-session-key", 0,
		"end a season range at this session key, inclusive")
	flag.BoolVar(&configuration.FullRefresh, "full", false,
		"ignore database watermarks and reingest the selected sessions")
	flag.DurationVar(&configuration.WindowSize, "window", 30*time.Minute,
		"telemetry request window")
	flag.DurationVar(&configuration.TelemetryPadding, "padding", 30*time.Minute,
		"time fetched before and after official session bounds")
	flag.DurationVar(&configuration.RequestTimeout, "request-timeout", 2*time.Minute,
		"timeout for each OpenF1 request")
	flag.IntVar(&configuration.MaxRetries, "retries", 4,
		"number of retries for transient OpenF1 failures")
	flag.Parse()
	return configuration
}

func (configuration options) validate() error {
	if configuration.Year < 1950 || configuration.Year > 2200 {
		return fmt.Errorf("year must be between 1950 and 2200")
	}
	if configuration.SessionKey < 0 || configuration.StartSessionKey < 0 || configuration.EndSessionKey < 0 {
		return fmt.Errorf("session keys cannot be negative")
	}
	if configuration.SessionKey != 0 && (configuration.StartSessionKey != 0 || configuration.EndSessionKey != 0) {
		return fmt.Errorf("session-key cannot be combined with season range keys")
	}
	if configuration.WindowSize <= 0 {
		return fmt.Errorf("window must be positive")
	}
	if configuration.TelemetryPadding < 0 {
		return fmt.Errorf("padding cannot be negative")
	}
	if configuration.RequestTimeout <= 0 {
		return fmt.Errorf("request timeout must be positive")
	}
	if configuration.MaxRetries < 0 {
		return fmt.Errorf("retries cannot be negative")
	}
	return nil
}

func sessionsToIngest(
	ctx context.Context,
	client *OpenF1Client,
	configuration options,
	latestSessionStart *time.Time,
	now time.Time,
) ([]Session, error) {
	if configuration.SessionKey != 0 {
		session, err := client.FetchSession(ctx, configuration.SessionKey)
		if err != nil {
			return nil, err
		}
		return []Session{session}, nil
	}

	var sessions []Session
	var err error
	if latestSessionStart != nil && configuration.StartSessionKey == 0 && configuration.EndSessionKey == 0 {
		sessions, err = client.FetchSessionsAfter(ctx, *latestSessionStart)
	} else {
		sessions, err = client.FetchSessions(ctx, configuration.Year)
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(sessions, func(left, right int) bool {
		return sessions[left].DateStart < sessions[right].DateStart
	})
	startIndex := 0
	endIndex := len(sessions)
	if configuration.StartSessionKey != 0 {
		startIndex = sessionIndex(sessions, configuration.StartSessionKey)
		if startIndex < 0 {
			return nil, fmt.Errorf("start session %d was not found in season %d",
				configuration.StartSessionKey, configuration.Year)
		}
	}
	if configuration.EndSessionKey != 0 {
		index := sessionIndex(sessions, configuration.EndSessionKey)
		if index < 0 {
			return nil, fmt.Errorf("end session %d was not found in season %d",
				configuration.EndSessionKey, configuration.Year)
		}
		endIndex = index + 1
	}
	if startIndex >= endIndex {
		return nil, fmt.Errorf("season range starts after its end")
	}

	selected := make([]Session, 0, endIndex-startIndex)
	for _, session := range sessions[startIndex:endIndex] {
		dateStart, err := parseTime(session.DateStart)
		if err != nil {
			return nil, fmt.Errorf("session %d: %w", session.SessionKey, err)
		}
		if dateStart.After(now) {
			continue
		}
		selected = append(selected, session)
	}
	return selected, nil
}

func sessionIndex(sessions []Session, sessionKey int) int {
	for index, session := range sessions {
		if session.SessionKey == sessionKey {
			return index
		}
	}
	return -1
}

func ingestSession(
	ctx context.Context,
	client *OpenF1Client,
	database *Database,
	session Session,
	configuration options,
) error {
	if err := database.UpsertSession(ctx, session); err != nil {
		return err
	}

	appearances, err := client.FetchAppearances(ctx, session.SessionKey)
	if err != nil {
		return err
	}
	if len(appearances) == 0 {
		return fmt.Errorf("session has no driver appearances")
	}
	driverIDs, err := database.UpsertAppearances(ctx, session, appearances)
	if err != nil {
		return err
	}
	log.Printf("Session %d: upserted %d appearances", session.SessionKey, len(appearances))

	results, err := client.FetchSessionResults(ctx, session.SessionKey)
	if err != nil {
		return err
	}
	resultCount, err := database.UpsertSessionResults(ctx, session.SessionKey, results, driverIDs)
	if err != nil {
		return err
	}
	log.Printf("Session %d: upserted %d results", session.SessionKey, resultCount)

	startingGrid, err := client.FetchStartingGrid(ctx, session.SessionKey)
	if err != nil {
		return err
	}
	gridCount, err := database.UpsertStartingGrid(ctx, session.SessionKey, startingGrid, driverIDs)
	if err != nil {
		return err
	}
	log.Printf("Session %d: upserted %d starting grid entries", session.SessionKey, gridCount)

	stints, err := client.FetchStints(ctx, session.SessionKey)
	if err != nil {
		return err
	}
	stintRows, skippedStints := transformStints(stints, driverIDs)
	if skippedStints > 0 {
		log.Printf("Session %d stints: skipped %d unknown drivers",
			session.SessionKey, skippedStints)
	}
	stintCount, err := database.UpsertStints(ctx, stintRows)
	if err != nil {
		return err
	}
	log.Printf("Session %d: upserted %d stints", session.SessionKey, stintCount)

	start, err := parseTime(session.DateStart)
	if err != nil {
		return err
	}
	end, err := parseOptionalTime(session.DateEnd)
	if err != nil {
		return err
	}
	if end == nil {
		log.Printf("Session %d has no end time; skipping telemetry", session.SessionKey)
		return nil
	}
	var latestCarData *time.Time
	var latestLocation *time.Time
	var latestPosition *time.Time
	var latestInterval *time.Time
	if !configuration.FullRefresh {
		latestCarData, latestLocation, latestPosition, latestInterval, err =
			database.TelemetryWatermarks(ctx, session.SessionKey)
		if err != nil {
			return err
		}
	}

	telemetryStart := start.Add(-configuration.TelemetryPadding)
	telemetryEnd := end.Add(configuration.TelemetryPadding)
	carDataWindows, err := incrementalWindows(
		telemetryStart, telemetryEnd, latestCarData, configuration.WindowSize,
	)
	if err != nil {
		return err
	}
	locationWindows, err := incrementalWindows(
		telemetryStart, telemetryEnd, latestLocation, configuration.WindowSize,
	)
	if err != nil {
		return err
	}
	positionWindows, err := incrementalWindows(
		telemetryStart, telemetryEnd, latestPosition, configuration.WindowSize,
	)
	if err != nil {
		return err
	}
	intervalWindows, err := incrementalWindows(
		telemetryStart, telemetryEnd, latestInterval, configuration.WindowSize,
	)
	if err != nil {
		return err
	}

	if err := ingestCarData(ctx, client, database, session.SessionKey, carDataWindows, driverIDs); err != nil {
		return err
	}
	if err := ingestLocations(ctx, client, database, session.SessionKey, locationWindows, driverIDs); err != nil {
		return err
	}
	if err := ingestPositions(ctx, client, database, session.SessionKey, positionWindows, driverIDs); err != nil {
		return err
	}
	if err := ingestIntervals(ctx, client, database, session.SessionKey, intervalWindows, driverIDs); err != nil {
		return err
	}
	if err := database.MarkSessionComplete(ctx, session.SessionKey); err != nil {
		return err
	}
	return nil
}

func ingestCarData(
	ctx context.Context,
	client *OpenF1Client,
	database *Database,
	sessionID int,
	windows []timeWindow,
	driverIDs map[int]int,
) error {
	total := 0
	for index, window := range windows {
		data, err := client.FetchCarData(ctx, sessionID, window.Start, window.End)
		if err != nil {
			return err
		}
		rows, skipped, err := transformCarData(data, driverIDs)
		if err != nil {
			return fmt.Errorf("transform car data: %w", err)
		}
		if skipped > 0 {
			log.Printf("Session %d car data window %d: skipped %d unknown drivers",
				sessionID, index+1, skipped)
		}
		if err := database.UpsertCarData(ctx, rows); err != nil {
			return err
		}
		total += len(rows)
	}
	log.Printf("Session %d: upserted %d car data points", sessionID, total)
	return nil
}

func ingestPositions(
	ctx context.Context,
	client *OpenF1Client,
	database *Database,
	sessionID int,
	windows []timeWindow,
	driverIDs map[int]int,
) error {
	total := 0
	for index, window := range windows {
		positions, err := client.FetchPositions(ctx, sessionID, window.Start, window.End)
		if err != nil {
			return err
		}
		rows, skipped, err := transformPositions(positions, driverIDs)
		if err != nil {
			return fmt.Errorf("transform positions: %w", err)
		}
		if skipped > 0 {
			log.Printf("Session %d position window %d: skipped %d unknown drivers",
				sessionID, index+1, skipped)
		}
		if err := database.UpsertPositions(ctx, rows); err != nil {
			return err
		}
		total += len(rows)
	}
	log.Printf("Session %d: upserted %d position points", sessionID, total)
	return nil
}

func ingestIntervals(
	ctx context.Context,
	client *OpenF1Client,
	database *Database,
	sessionID int,
	windows []timeWindow,
	driverIDs map[int]int,
) error {
	total := 0
	for index, window := range windows {
		intervals, err := client.FetchIntervals(ctx, sessionID, window.Start, window.End)
		if err != nil {
			return err
		}
		rows, skipped, err := transformIntervals(intervals, driverIDs)
		if err != nil {
			return fmt.Errorf("transform intervals: %w", err)
		}
		if skipped > 0 {
			log.Printf("Session %d interval window %d: skipped %d unknown drivers",
				sessionID, index+1, skipped)
		}
		if err := database.UpsertIntervals(ctx, rows); err != nil {
			return err
		}
		total += len(rows)
	}
	log.Printf("Session %d: upserted %d interval points", sessionID, total)
	return nil
}

func ingestLocations(
	ctx context.Context,
	client *OpenF1Client,
	database *Database,
	sessionID int,
	windows []timeWindow,
	driverIDs map[int]int,
) error {
	total := 0
	for index, window := range windows {
		locations, err := client.FetchLocations(ctx, sessionID, window.Start, window.End)
		if err != nil {
			return err
		}
		rows, skipped, err := transformLocations(locations, driverIDs)
		if err != nil {
			return fmt.Errorf("transform locations: %w", err)
		}
		if skipped > 0 {
			log.Printf("Session %d location window %d: skipped %d unknown drivers",
				sessionID, index+1, skipped)
		}
		if err := database.UpsertLocations(ctx, rows); err != nil {
			return err
		}
		total += len(rows)
	}
	log.Printf("Session %d: upserted %d location points", sessionID, total)
	return nil
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
