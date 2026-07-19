package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Database struct {
	pool *pgxpool.Pool
}

type teamPeriod struct {
	TeamID    int
	StartDate time.Time
	EndDate   *time.Time
}

func ConnectDatabase(ctx context.Context, databaseURL string) (*Database, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	config.ConnConfig.RuntimeParams["application_name"] = "f1-telemetry-ingestor"

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return &Database{pool: pool}, nil
}

func (database *Database) Close() {
	if database != nil && database.pool != nil {
		database.pool.Close()
	}
}

func (database *Database) LatestCompletedSessionStart(ctx context.Context) (*time.Time, error) {
	var latest *time.Time
	if err := database.pool.QueryRow(ctx, `
		SELECT max(date_start)
		FROM sessions
		WHERE ingestion_completed_at IS NOT NULL
	`).Scan(&latest); err != nil {
		return nil, fmt.Errorf("query latest session: %w", err)
	}
	return latest, nil
}

func (database *Database) TelemetryWatermarks(
	ctx context.Context,
	sessionID int,
) (*time.Time, *time.Time, *time.Time, *time.Time, error) {
	var latestCarData *time.Time
	var latestLocation *time.Time
	var latestPosition *time.Time
	var latestInterval *time.Time
	err := database.pool.QueryRow(ctx, `
		SELECT
			(SELECT max(observed_at) FROM car_data WHERE session_id = $1),
			(SELECT max(observed_at) FROM location_point WHERE session_id = $1),
			(SELECT max(observed_at) FROM position_data WHERE session_id = $1),
			(SELECT max(observed_at) FROM interval_data WHERE session_id = $1)
	`, sessionID).Scan(&latestCarData, &latestLocation, &latestPosition, &latestInterval)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("query telemetry watermarks for session %d: %w", sessionID, err)
	}
	return latestCarData, latestLocation, latestPosition, latestInterval, nil
}

func (database *Database) UpsertSession(ctx context.Context, session Session) error {
	dateStart, err := parseTime(session.DateStart)
	if err != nil {
		return fmt.Errorf("session %d start time: %w", session.SessionKey, err)
	}
	dateEnd, err := parseOptionalTime(session.DateEnd)
	if err != nil {
		return fmt.Errorf("session %d end time: %w", session.SessionKey, err)
	}
	sessionType, err := normalizeSessionType(session.SessionType, session.SessionName)
	if err != nil {
		return err
	}
	circuitName := strings.TrimSpace(session.CircuitShortName)
	if circuitName == "" {
		circuitName = strings.TrimSpace(session.Location)
	}

	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin session transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	_, err = transaction.Exec(ctx, `
		INSERT INTO circuits (
			circuit_id, circuit_name, circuit_short_name, location,
			country_name, country_code
		)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (circuit_id) DO UPDATE SET
			circuit_name = EXCLUDED.circuit_name,
			circuit_short_name = EXCLUDED.circuit_short_name,
			location = EXCLUDED.location,
			country_name = EXCLUDED.country_name,
			country_code = EXCLUDED.country_code
	`, session.CircuitKey, circuitName, session.CircuitShortName, session.Location,
		session.CountryName, optionalString(session.CountryCode))
	if err != nil {
		return fmt.Errorf("upsert circuit %d: %w", session.CircuitKey, err)
	}

	_, err = transaction.Exec(ctx, `
		INSERT INTO sessions (
			session_id, circuit_id, session_type, date_start, date_end, year
		)
		VALUES ($1, $2, $3::session_t, $4, $5, $6)
		ON CONFLICT (session_id) DO UPDATE SET
			circuit_id = EXCLUDED.circuit_id,
			session_type = EXCLUDED.session_type,
			date_start = EXCLUDED.date_start,
			date_end = EXCLUDED.date_end,
			year = EXCLUDED.year,
			ingestion_completed_at = NULL
	`, session.SessionKey, session.CircuitKey, sessionType, dateStart, dateEnd, session.Year)
	if err != nil {
		return fmt.Errorf("upsert session %d: %w", session.SessionKey, err)
	}

	if err := transaction.Commit(ctx); err != nil {
		return fmt.Errorf("commit session %d: %w", session.SessionKey, err)
	}
	return nil
}

func (database *Database) MarkSessionComplete(ctx context.Context, sessionID int) error {
	command, err := database.pool.Exec(ctx, `
		UPDATE sessions
		SET ingestion_completed_at = now()
		WHERE session_id = $1
	`, sessionID)
	if err != nil {
		return fmt.Errorf("mark session %d complete: %w", sessionID, err)
	}
	if command.RowsAffected() != 1 {
		return fmt.Errorf("mark session %d complete: session not found", sessionID)
	}
	return nil
}

func (database *Database) UpsertAppearances(
	ctx context.Context,
	session Session,
	appearances []Appearance,
) (map[int]int, error) {
	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin appearance transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	driverIDs := make(map[int]int, len(appearances))
	seenDrivers := make(map[int]struct{}, len(appearances))
	for _, appearance := range appearances {
		var driverID int
		err := transaction.QueryRow(ctx, `
			INSERT INTO drivers (
				first_name, last_name, broadcast_name, headshot_url, name_acronym
			)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (first_name, last_name) DO UPDATE SET
				broadcast_name = EXCLUDED.broadcast_name,
				headshot_url = EXCLUDED.headshot_url,
				name_acronym = EXCLUDED.name_acronym
			RETURNING driver_id
		`, strings.TrimSpace(appearance.FirstName), strings.TrimSpace(appearance.LastName),
			appearance.BroadcastName, optionalString(appearance.HeadshotURL), appearance.NameAcronym).
			Scan(&driverID)
		if err != nil {
			return nil, fmt.Errorf("upsert driver %s: %w", appearance.FullName, err)
		}

		var teamID *int
		if teamName := strings.TrimSpace(appearance.TeamName); teamName != "" {
			var id int
			err := transaction.QueryRow(ctx, `
				INSERT INTO teams (team_name, team_color)
				VALUES ($1, $2)
				ON CONFLICT (team_name) DO UPDATE SET
					team_color = EXCLUDED.team_color
				RETURNING team_id
			`, teamName, optionalString(appearance.TeamColour)).Scan(&id)
			if err != nil {
				return nil, fmt.Errorf("upsert team %s: %w", teamName, err)
			}
			teamID = &id
		}

		_, err = transaction.Exec(ctx, `
			INSERT INTO session_drivers (driver_id, session_id, team_id, driver_number)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (session_id, driver_id) DO UPDATE SET
				team_id = EXCLUDED.team_id,
				driver_number = EXCLUDED.driver_number
		`, driverID, session.SessionKey, teamID, appearance.DriverNumber)
		if err != nil {
			return nil, fmt.Errorf("upsert driver %d in session %d: %w",
				appearance.DriverNumber, session.SessionKey, err)
		}

		driverIDs[appearance.DriverNumber] = driverID
		seenDrivers[driverID] = struct{}{}
	}

	driversForHistory := make([]int, 0, len(seenDrivers))
	for driverID := range seenDrivers {
		driversForHistory = append(driversForHistory, driverID)
	}
	sort.Ints(driversForHistory)
	for _, driverID := range driversForHistory {
		if err := refreshDriverTeamHistory(ctx, transaction, driverID); err != nil {
			return nil, err
		}
	}

	if err := transaction.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit appearances for session %d: %w", session.SessionKey, err)
	}
	return driverIDs, nil
}

func refreshDriverTeamHistory(ctx context.Context, transaction pgx.Tx, driverID int) error {
	if _, err := transaction.Exec(ctx, `SELECT pg_advisory_xact_lock(91701, $1)`, driverID); err != nil {
		return fmt.Errorf("lock team history for driver %d: %w", driverID, err)
	}

	rows, err := transaction.Query(ctx, `
		SELECT sd.team_id, s.date_start::date
		FROM session_drivers sd
		JOIN sessions s ON s.session_id = sd.session_id
		WHERE sd.driver_id = $1 AND sd.team_id IS NOT NULL
		ORDER BY s.date_start, s.session_id
	`, driverID)
	if err != nil {
		return fmt.Errorf("query team history for driver %d: %w", driverID, err)
	}
	defer rows.Close()

	periods := make([]teamPeriod, 0)
	for rows.Next() {
		var teamID int
		var startDate time.Time
		if err := rows.Scan(&teamID, &startDate); err != nil {
			return fmt.Errorf("scan team history for driver %d: %w", driverID, err)
		}
		if len(periods) == 0 {
			periods = append(periods, teamPeriod{TeamID: teamID, StartDate: startDate})
			continue
		}

		current := &periods[len(periods)-1]
		if current.TeamID == teamID {
			continue
		}
		if current.StartDate.Equal(startDate) {
			current.TeamID = teamID
			continue
		}
		endDate := startDate
		current.EndDate = &endDate
		periods = append(periods, teamPeriod{TeamID: teamID, StartDate: startDate})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read team history for driver %d: %w", driverID, err)
	}
	rows.Close()

	if _, err := transaction.Exec(ctx, `DELETE FROM drives_for WHERE driver_id = $1`, driverID); err != nil {
		return fmt.Errorf("clear team history for driver %d: %w", driverID, err)
	}
	for _, period := range periods {
		_, err := transaction.Exec(ctx, `
			INSERT INTO drives_for (driver_id, team_id, start_date, end_date)
			VALUES ($1, $2, $3, $4)
		`, driverID, period.TeamID, period.StartDate, period.EndDate)
		if err != nil {
			return fmt.Errorf("insert team history for driver %d: %w", driverID, err)
		}
	}
	return nil
}

func (database *Database) UpsertSessionResults(
	ctx context.Context,
	sessionID int,
	results []SessionResults,
	driverIDs map[int]int,
) (int, error) {
	if len(results) == 0 {
		return 0, nil
	}
	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin results transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	upserted := 0
	for _, result := range results {
		driverID, found := driverIDs[result.DriverNumber]
		if !found {
			continue
		}
		duration, err := marshalOptionalJSON(result.Duration)
		if err != nil {
			return upserted, fmt.Errorf("marshal duration for driver %d: %w", result.DriverNumber, err)
		}
		gapToLeader, err := marshalOptionalJSON(result.GapToLeader)
		if err != nil {
			return upserted, fmt.Errorf("marshal gap for driver %d: %w", result.DriverNumber, err)
		}

		_, err = transaction.Exec(ctx, `
			INSERT INTO session_results (
				session_id, driver_id, position, number_of_laps,
				dnf, dns, dsq, duration, gap_to_leader
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb)
			ON CONFLICT (session_id, driver_id) DO UPDATE SET
				position = EXCLUDED.position,
				number_of_laps = EXCLUDED.number_of_laps,
				dnf = EXCLUDED.dnf,
				dns = EXCLUDED.dns,
				dsq = EXCLUDED.dsq,
				duration = EXCLUDED.duration,
				gap_to_leader = EXCLUDED.gap_to_leader
		`, sessionID, driverID, result.Position, result.NumberOfLaps,
			result.DNF, result.DNS, result.DSQ, duration, gapToLeader)
		if err != nil {
			return upserted, fmt.Errorf("upsert result for driver %d: %w", result.DriverNumber, err)
		}
		upserted++
	}

	if err := transaction.Commit(ctx); err != nil {
		return upserted, fmt.Errorf("commit results for session %d: %w", sessionID, err)
	}
	return upserted, nil
}

func (database *Database) UpsertStartingGrid(
	ctx context.Context,
	sessionID int,
	grid []StartingGrid,
	driverIDs map[int]int,
) (int, error) {
	if len(grid) == 0 {
		return 0, nil
	}
	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin starting grid transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	upserted := 0
	for _, entry := range grid {
		driverID, found := driverIDs[entry.DriverNumber]
		if !found {
			continue
		}
		_, err = transaction.Exec(ctx, `
			INSERT INTO starting_grid (session_id, driver_id, position, lap_duration)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (session_id, driver_id) DO UPDATE SET
				position = EXCLUDED.position,
				lap_duration = EXCLUDED.lap_duration
		`, sessionID, driverID, entry.Position, entry.LapDuration)
		if err != nil {
			return upserted, fmt.Errorf("upsert starting grid for driver %d: %w", entry.DriverNumber, err)
		}
		upserted++
	}

	if err := transaction.Commit(ctx); err != nil {
		return upserted, fmt.Errorf("commit starting grid for session %d: %w", sessionID, err)
	}
	return upserted, nil
}

func (database *Database) UpsertStints(ctx context.Context, rows []stintRow) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin stints transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	upserted := 0
	for _, row := range rows {
		_, err = transaction.Exec(ctx, `
			INSERT INTO stints (
				session_id, driver_id, stint_number, compound,
				lap_start, lap_end, tire_age_at_start
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (session_id, driver_id, stint_number) DO UPDATE SET
				compound = EXCLUDED.compound,
				lap_start = EXCLUDED.lap_start,
				lap_end = EXCLUDED.lap_end,
				tire_age_at_start = EXCLUDED.tire_age_at_start
		`, row.SessionID, row.DriverID, row.StintNumber, optionalString(row.Compound),
			row.LapStart, row.LapEnd, row.TireAgeAtStart)
		if err != nil {
			return upserted, fmt.Errorf("upsert stint %d for driver %d: %w",
				row.StintNumber, row.DriverID, err)
		}
		upserted++
	}

	if err := transaction.Commit(ctx); err != nil {
		return upserted, fmt.Errorf("commit stints: %w", err)
	}
	return upserted, nil
}

func marshalOptionalJSON(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return string(encoded), nil
}

func (database *Database) UpsertPositions(ctx context.Context, rows []positionRow) error {
	if len(rows) == 0 {
		return nil
	}
	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin position transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	_, err = transaction.Exec(ctx, `
		CREATE TEMP TABLE ingest_position_data (
			LIKE position_data INCLUDING DEFAULTS
		) ON COMMIT DROP
	`)
	if err != nil {
		return fmt.Errorf("create position staging table: %w", err)
	}

	_, err = transaction.CopyFrom(
		ctx,
		pgx.Identifier{"ingest_position_data"},
		[]string{"session_id", "driver_id", "observed_at", "position"},
		pgx.CopyFromSlice(len(rows), func(index int) ([]any, error) {
			row := rows[index]
			return []any{row.SessionID, row.DriverID, row.ObservedAt, row.Position}, nil
		}),
	)
	if err != nil {
		return fmt.Errorf("stage positions: %w", err)
	}

	_, err = transaction.Exec(ctx, `
		INSERT INTO position_data (session_id, driver_id, observed_at, position)
		SELECT DISTINCT ON (session_id, driver_id, observed_at)
			session_id, driver_id, observed_at, position
		FROM ingest_position_data
		ORDER BY session_id, driver_id, observed_at
		ON CONFLICT (session_id, driver_id, observed_at) DO UPDATE SET
			position = EXCLUDED.position
	`)
	if err != nil {
		return fmt.Errorf("upsert positions: %w", err)
	}

	if err := transaction.Commit(ctx); err != nil {
		return fmt.Errorf("commit positions: %w", err)
	}
	return nil
}

func (database *Database) UpsertCarData(ctx context.Context, rows []carDataRow) error {
	if len(rows) == 0 {
		return nil
	}
	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin car data transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	_, err = transaction.Exec(ctx, `
		CREATE TEMP TABLE ingest_car_data (
			LIKE car_data INCLUDING DEFAULTS
		) ON COMMIT DROP
	`)
	if err != nil {
		return fmt.Errorf("create car data staging table: %w", err)
	}

	_, err = transaction.CopyFrom(
		ctx,
		pgx.Identifier{"ingest_car_data"},
		[]string{"session_id", "driver_id", "observed_at", "speed", "rpm", "n_gear", "throttle", "brake"},
		pgx.CopyFromSlice(len(rows), func(index int) ([]any, error) {
			row := rows[index]
			return []any{row.SessionID, row.DriverID, row.ObservedAt, row.Speed, row.RPM,
				row.NGear, row.Throttle, row.Brake}, nil
		}),
	)
	if err != nil {
		return fmt.Errorf("stage car data: %w", err)
	}

	_, err = transaction.Exec(ctx, `
		INSERT INTO car_data (
			session_id, driver_id, observed_at, speed, rpm, n_gear, throttle, brake
		)
		SELECT DISTINCT ON (session_id, driver_id, observed_at)
			session_id, driver_id, observed_at, speed, rpm, n_gear, throttle, brake
		FROM ingest_car_data
		ORDER BY session_id, driver_id, observed_at
		ON CONFLICT (session_id, driver_id, observed_at) DO UPDATE SET
			speed = EXCLUDED.speed,
			rpm = EXCLUDED.rpm,
			n_gear = EXCLUDED.n_gear,
			throttle = EXCLUDED.throttle,
			brake = EXCLUDED.brake
	`)
	if err != nil {
		return fmt.Errorf("upsert car data: %w", err)
	}

	if err := transaction.Commit(ctx); err != nil {
		return fmt.Errorf("commit car data: %w", err)
	}
	return nil
}

func (database *Database) UpsertIntervals(ctx context.Context, rows []intervalRow) error {
	if len(rows) == 0 {
		return nil
	}
	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin interval transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	_, err = transaction.Exec(ctx, `
		CREATE TEMP TABLE ingest_interval_data (
			LIKE interval_data INCLUDING DEFAULTS
		) ON COMMIT DROP
	`)
	if err != nil {
		return fmt.Errorf("create interval staging table: %w", err)
	}

	_, err = transaction.CopyFrom(
		ctx,
		pgx.Identifier{"ingest_interval_data"},
		[]string{"session_id", "driver_id", "observed_at", "interval", "gap_to_leader"},
		pgx.CopyFromSlice(len(rows), func(index int) ([]any, error) {
			row := rows[index]
			interval, err := marshalOptionalJSON(row.Interval)
			if err != nil {
				return nil, fmt.Errorf("marshal interval: %w", err)
			}
			gapToLeader, err := marshalOptionalJSON(row.GapToLeader)
			if err != nil {
				return nil, fmt.Errorf("marshal gap to leader: %w", err)
			}
			return []any{row.SessionID, row.DriverID, row.ObservedAt, interval, gapToLeader}, nil
		}),
	)
	if err != nil {
		return fmt.Errorf("stage intervals: %w", err)
	}

	_, err = transaction.Exec(ctx, `
		INSERT INTO interval_data (
			session_id, driver_id, observed_at, "interval", gap_to_leader
		)
		SELECT DISTINCT ON (session_id, driver_id, observed_at)
			session_id, driver_id, observed_at, "interval", gap_to_leader
		FROM ingest_interval_data
		ORDER BY session_id, driver_id, observed_at
		ON CONFLICT (session_id, driver_id, observed_at) DO UPDATE SET
			"interval" = EXCLUDED."interval",
			gap_to_leader = EXCLUDED.gap_to_leader
	`)
	if err != nil {
		return fmt.Errorf("upsert intervals: %w", err)
	}

	if err := transaction.Commit(ctx); err != nil {
		return fmt.Errorf("commit intervals: %w", err)
	}
	return nil
}

func (database *Database) UpsertLocations(ctx context.Context, rows []locationRow) error {
	if len(rows) == 0 {
		return nil
	}
	transaction, err := database.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin location transaction: %w", err)
	}
	defer func() { _ = transaction.Rollback(ctx) }()

	_, err = transaction.Exec(ctx, `
		CREATE TEMP TABLE ingest_location_point (
			LIKE location_point INCLUDING DEFAULTS
		) ON COMMIT DROP
	`)
	if err != nil {
		return fmt.Errorf("create location staging table: %w", err)
	}

	_, err = transaction.CopyFrom(
		ctx,
		pgx.Identifier{"ingest_location_point"},
		[]string{"session_id", "driver_id", "observed_at", "x", "y", "z"},
		pgx.CopyFromSlice(len(rows), func(index int) ([]any, error) {
			row := rows[index]
			return []any{row.SessionID, row.DriverID, row.ObservedAt, row.X, row.Y, row.Z}, nil
		}),
	)
	if err != nil {
		return fmt.Errorf("stage locations: %w", err)
	}

	_, err = transaction.Exec(ctx, `
		INSERT INTO location_point (session_id, driver_id, observed_at, x, y, z)
		SELECT DISTINCT ON (session_id, driver_id, observed_at)
			session_id, driver_id, observed_at, x, y, z
		FROM ingest_location_point
		ORDER BY session_id, driver_id, observed_at
		ON CONFLICT (session_id, driver_id, observed_at) DO UPDATE SET
			x = EXCLUDED.x,
			y = EXCLUDED.y,
			z = EXCLUDED.z
	`)
	if err != nil {
		return fmt.Errorf("upsert locations: %w", err)
	}

	if err := transaction.Commit(ctx); err != nil {
		return fmt.Errorf("commit locations: %w", err)
	}
	return nil
}
