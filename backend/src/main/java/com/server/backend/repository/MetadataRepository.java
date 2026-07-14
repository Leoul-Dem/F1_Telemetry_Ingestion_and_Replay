package com.server.backend.repository;

import tools.jackson.databind.ObjectMapper;
import io.r2dbc.spi.Row;
import java.time.OffsetDateTime;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import org.springframework.r2dbc.core.DatabaseClient;
import org.springframework.stereotype.Repository;
import reactor.core.publisher.Flux;
import reactor.core.publisher.Mono;

@Repository
public class MetadataRepository {
    private final DatabaseClient database;
    private final ObjectMapper json;

    public MetadataRepository(DatabaseClient database, ObjectMapper json) {
        this.database = database;
        this.json = json;
    }

    public Flux<Integer> seasons() {
        return database.sql("SELECT DISTINCT year FROM sessions ORDER BY year DESC")
            .map((row, metadata) -> number(row, "year").intValue()).all();
    }

    public Flux<Map<String, Object>> circuits(Integer year) {
        String sql = """
            SELECT DISTINCT c.circuit_id, c.circuit_name, c.circuit_short_name, c.location,
                   c.country_name, c.country_code, c.country_flag_url, c.circuit_image_url
            FROM circuits c
            %s
            ORDER BY c.country_name, c.circuit_name
            """.formatted(year == null ? "" : "JOIN sessions s ON s.circuit_id = c.circuit_id WHERE s.year = :year");
        DatabaseClient.GenericExecuteSpec query = database.sql(sql);
        if (year != null) query = query.bind("year", year);
        return query.map((row, metadata) -> circuit(row)).all();
    }

    public Flux<Map<String, Object>> sessions(Integer year, Integer circuitId, String type, boolean replayableOnly) {
        List<String> conditions = new ArrayList<>();
        if (year != null) conditions.add("s.year = :year");
        if (circuitId != null) conditions.add("s.circuit_id = :circuitId");
        if (type != null && !type.isBlank()) conditions.add("s.session_type::text = :type");
        if (replayableOnly) conditions.add(replayableCondition("s"));
        String where = conditions.isEmpty() ? "" : " WHERE " + String.join(" AND ", conditions);
        String sql = sessionSelect() + where + " ORDER BY s.date_start DESC";
        DatabaseClient.GenericExecuteSpec query = database.sql(sql);
        if (year != null) query = query.bind("year", year);
        if (circuitId != null) query = query.bind("circuitId", circuitId);
        if (type != null && !type.isBlank()) query = query.bind("type", type);
        return query.map((row, metadata) -> session(row)).all();
    }

    public Mono<Map<String, Object>> session(int sessionId) {
        return database.sql(sessionSelect() + " WHERE s.session_id = :sessionId")
            .bind("sessionId", sessionId)
            .map((row, metadata) -> session(row)).one()
            .flatMap(session -> Mono.zip(
                sessionDrivers(sessionId).collectList(), telemetryBounds(sessionId),
                (drivers, bounds) -> {
                    session.put("telemetryStart", bounds.get("startTime"));
                    session.put("telemetryEnd", bounds.get("endTime"));
                    session.put("drivers", drivers);
                    return session;
                }));
    }

    public Flux<Map<String, Object>> sessionDrivers(int sessionId) {
        return database.sql("""
            SELECT d.driver_id, sd.driver_number, d.first_name, d.last_name, d.broadcast_name,
                   d.name_acronym, d.headshot_url, t.team_id, t.team_name, t.team_color
            FROM session_drivers sd
            JOIN drivers d ON d.driver_id = sd.driver_id
            LEFT JOIN teams t ON t.team_id = sd.team_id
            WHERE sd.session_id = :sessionId
            ORDER BY sd.driver_number
            """).bind("sessionId", sessionId).map((row, metadata) -> driver(row)).all();
    }

    public Flux<Map<String, Object>> results(int sessionId) {
        return database.sql("""
            SELECT sr.position, sr.number_of_laps, sr.dnf, sr.dns, sr.dsq,
                   sr.duration::text AS duration, sr.gap_to_leader::text AS gap_to_leader,
                   d.driver_id, sd.driver_number, d.first_name, d.last_name, d.broadcast_name,
                   d.name_acronym, d.headshot_url, t.team_id, t.team_name, t.team_color
            FROM session_results sr
            JOIN session_drivers sd ON sd.session_id = sr.session_id AND sd.driver_id = sr.driver_id
            JOIN drivers d ON d.driver_id = sr.driver_id
            LEFT JOIN teams t ON t.team_id = sd.team_id
            WHERE sr.session_id = :sessionId
            ORDER BY sr.position
            """).bind("sessionId", sessionId).map((row, metadata) -> {
                Map<String, Object> result = driver(row);
                result.put("position", integer(row, "position"));
                result.put("numberOfLaps", integer(row, "number_of_laps"));
                result.put("dnf", row.get("dnf", Boolean.class));
                result.put("dns", row.get("dns", Boolean.class));
                result.put("dsq", row.get("dsq", Boolean.class));
                result.put("duration", parseJson(row.get("duration", String.class)));
                result.put("gapToLeader", parseJson(row.get("gap_to_leader", String.class)));
                return result;
            }).all();
    }

    public Flux<Map<String, Object>> startingGrid(int sessionId) {
        return database.sql("""
            SELECT sg.position, sg.lap_duration, d.driver_id, sd.driver_number, d.first_name,
                   d.last_name, d.broadcast_name, d.name_acronym, d.headshot_url,
                   t.team_id, t.team_name, t.team_color
            FROM starting_grid sg
            JOIN session_drivers sd ON sd.session_id = sg.session_id AND sd.driver_id = sg.driver_id
            JOIN drivers d ON d.driver_id = sg.driver_id
            LEFT JOIN teams t ON t.team_id = sd.team_id
            WHERE sg.session_id = :sessionId
            ORDER BY sg.position
            """).bind("sessionId", sessionId).map((row, metadata) -> {
                Map<String, Object> entry = driver(row);
                entry.put("position", integer(row, "position"));
                entry.put("lapDuration", row.get("lap_duration", Double.class));
                return entry;
            }).all();
    }

    public Mono<Map<String, Object>> replayBounds(int sessionId) {
        return database.sql("""
            SELECT s.session_id,
                   (SELECT min(value) FROM (VALUES
                       ((SELECT min(observed_at) FROM location_point WHERE session_id = s.session_id)),
                       ((SELECT min(observed_at) FROM car_data WHERE session_id = s.session_id)),
                       ((SELECT min(observed_at) FROM position_data WHERE session_id = s.session_id))
                   ) starts(value)) AS telemetry_start,
                   (SELECT max(value) FROM (VALUES
                       ((SELECT max(observed_at) FROM location_point WHERE session_id = s.session_id)),
                       ((SELECT max(observed_at) FROM car_data WHERE session_id = s.session_id)),
                       ((SELECT max(observed_at) FROM position_data WHERE session_id = s.session_id))
                   ) ends(value)) AS telemetry_end,
                   (s.ingestion_completed_at IS NOT NULL AND s.date_end IS NOT NULL
                    AND EXISTS (SELECT 1 FROM session_drivers sd WHERE sd.session_id = s.session_id)
                    AND (EXISTS (SELECT 1 FROM location_point lp WHERE lp.session_id = s.session_id)
                         OR EXISTS (SELECT 1 FROM car_data cd WHERE cd.session_id = s.session_id))) AS replayable
            FROM sessions s WHERE s.session_id = :sessionId
            """).bind("sessionId", sessionId).map((row, metadata) -> {
                Map<String, Object> result = new LinkedHashMap<>();
                result.put("sessionId", sessionId);
                result.put("replayable", row.get("replayable", Boolean.class));
                result.put("startTime", instant(row, "telemetry_start"));
                result.put("endTime", instant(row, "telemetry_end"));
                return result;
            }).one();
    }

    public Mono<Map<String, Object>> replayInfo(int sessionId) {
        return database.sql("""
            SELECT s.session_id, s.date_start, s.date_end, s.ingestion_completed_at,
                   (SELECT min(value) FROM (VALUES
                       ((SELECT min(observed_at) FROM location_point WHERE session_id = s.session_id)),
                       ((SELECT min(observed_at) FROM car_data WHERE session_id = s.session_id)),
                       ((SELECT min(observed_at) FROM position_data WHERE session_id = s.session_id))
                   ) starts(value)) AS telemetry_start,
                   (SELECT max(value) FROM (VALUES
                       ((SELECT max(observed_at) FROM location_point WHERE session_id = s.session_id)),
                       ((SELECT max(observed_at) FROM car_data WHERE session_id = s.session_id)),
                       ((SELECT max(observed_at) FROM position_data WHERE session_id = s.session_id))
                   ) ends(value)) AS telemetry_end,
                   (SELECT count(*) FROM session_drivers WHERE session_id = s.session_id) AS driver_count,
                   (SELECT count(*) FROM location_point WHERE session_id = s.session_id) AS location_points,
                   (SELECT count(*) FROM car_data WHERE session_id = s.session_id) AS car_data_points,
                   (SELECT count(*) FROM position_data WHERE session_id = s.session_id) AS position_points
            FROM sessions s WHERE s.session_id = :sessionId
            """).bind("sessionId", sessionId).map((row, metadata) -> {
                OffsetDateTime start = row.get("telemetry_start", OffsetDateTime.class);
                OffsetDateTime end = row.get("telemetry_end", OffsetDateTime.class);
                boolean complete = row.get("ingestion_completed_at", OffsetDateTime.class) != null;
                boolean hasDrivers = number(row, "driver_count").longValue() > 0;
                boolean hasMovement = number(row, "location_points").longValue() > 0
                    || number(row, "car_data_points").longValue() > 0;
                boolean replayable = complete && row.get("date_end", OffsetDateTime.class) != null
                    && hasDrivers && hasMovement && start != null && end != null;
                Map<String, Object> result = new LinkedHashMap<>();
                result.put("sessionId", sessionId);
                result.put("replayable", replayable);
                result.put("startTime", start == null ? null : start.toInstant());
                result.put("endTime", end == null ? null : end.toInstant());
                result.put("locationPoints", number(row, "location_points").longValue());
                result.put("carDataPoints", number(row, "car_data_points").longValue());
                result.put("positionPoints", number(row, "position_points").longValue());
                return result;
            }).one();
    }

    public Mono<Boolean> sessionExists(int sessionId) {
        return database.sql("SELECT EXISTS(SELECT 1 FROM sessions WHERE session_id = :id) AS found")
            .bind("id", sessionId).map((row, metadata) -> row.get("found", Boolean.class)).one();
    }

    private Mono<Map<String, Object>> telemetryBounds(int sessionId) {
        return replayBounds(sessionId).defaultIfEmpty(new LinkedHashMap<>());
    }

    private String sessionSelect() {
        return """
            SELECT s.session_id, s.year, s.session_type::text AS session_type, s.date_start, s.date_end,
                   s.ingestion_completed_at, c.circuit_id, c.circuit_name, c.circuit_short_name,
                   c.location, c.country_name, c.country_code, c.country_flag_url, c.circuit_image_url,
                   (%s) AS replayable
            FROM sessions s JOIN circuits c ON c.circuit_id = s.circuit_id
            """.formatted(replayableCondition("s"));
    }

    private String replayableCondition(String alias) {
        return alias + ".ingestion_completed_at IS NOT NULL AND " + alias + ".date_end IS NOT NULL AND " +
            "EXISTS (SELECT 1 FROM session_drivers ready_sd WHERE ready_sd.session_id = " + alias + ".session_id) AND " +
            "(EXISTS (SELECT 1 FROM location_point ready_lp WHERE ready_lp.session_id = " + alias + ".session_id) OR " +
            " EXISTS (SELECT 1 FROM car_data ready_cd WHERE ready_cd.session_id = " + alias + ".session_id))";
    }

    private Map<String, Object> session(Row row) {
        Map<String, Object> value = new LinkedHashMap<>();
        value.put("sessionId", integer(row, "session_id"));
        value.put("year", integer(row, "year"));
        value.put("type", row.get("session_type", String.class));
        value.put("dateStart", instant(row, "date_start"));
        value.put("dateEnd", instant(row, "date_end"));
        value.put("ingestionCompletedAt", instant(row, "ingestion_completed_at"));
        value.put("replayable", row.get("replayable", Boolean.class));
        value.put("circuit", circuit(row));
        return value;
    }

    private Map<String, Object> circuit(Row row) {
        Map<String, Object> value = new LinkedHashMap<>();
        value.put("circuitId", integer(row, "circuit_id"));
        value.put("name", row.get("circuit_name", String.class));
        value.put("shortName", row.get("circuit_short_name", String.class));
        value.put("location", row.get("location", String.class));
        value.put("countryName", row.get("country_name", String.class));
        value.put("countryCode", row.get("country_code", String.class));
        value.put("countryFlagUrl", row.get("country_flag_url", String.class));
        value.put("imageUrl", row.get("circuit_image_url", String.class));
        return value;
    }

    private Map<String, Object> driver(Row row) {
        Map<String, Object> value = new LinkedHashMap<>();
        value.put("driverId", integer(row, "driver_id"));
        value.put("driverNumber", integer(row, "driver_number"));
        value.put("firstName", row.get("first_name", String.class));
        value.put("lastName", row.get("last_name", String.class));
        value.put("broadcastName", row.get("broadcast_name", String.class));
        value.put("nameAcronym", row.get("name_acronym", String.class));
        value.put("headshotUrl", row.get("headshot_url", String.class));
        Map<String, Object> team = new LinkedHashMap<>();
        team.put("teamId", integer(row, "team_id"));
        team.put("name", row.get("team_name", String.class));
        team.put("color", row.get("team_color", String.class));
        value.put("team", team);
        return value;
    }

    private Object parseJson(String value) {
        if (value == null) return null;
        try {
            return json.readTree(value);
        } catch (Exception exception) {
            throw new IllegalStateException("Invalid JSONB value", exception);
        }
    }

    private static java.time.Instant instant(Row row, String name) {
        OffsetDateTime value = row.get(name, OffsetDateTime.class);
        return value == null ? null : value.toInstant();
    }

    private static Integer integer(Row row, String name) {
        Number value = number(row, name);
        return value == null ? null : value.intValue();
    }

    private static Number number(Row row, String name) {
        return (Number) row.get(name);
    }
}
