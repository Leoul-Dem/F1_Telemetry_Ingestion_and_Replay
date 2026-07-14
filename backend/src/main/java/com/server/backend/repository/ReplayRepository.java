package com.server.backend.repository;

import io.r2dbc.spi.Row;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import org.springframework.r2dbc.core.DatabaseClient;
import org.springframework.stereotype.Repository;
import reactor.core.publisher.Flux;
import reactor.core.publisher.Mono;

@Repository
public class ReplayRepository {
    private final DatabaseClient database;

    public ReplayRepository(DatabaseClient database) {
        this.database = database;
    }

    public Mono<Map<String, Object>> snapshot(int sessionId, Instant at) {
        Mono<List<Map<String, Object>>> drivers = snapshotDrivers(sessionId).collectList();
        Mono<List<Map<String, Object>>> positions = latestPositions(sessionId, at).collectList();
        Mono<List<Map<String, Object>>> locations = latestLocations(sessionId, at).collectList();
        Mono<List<Map<String, Object>>> carData = latestCarData(sessionId, at).collectList();
        return Mono.zip(drivers, positions, locations, carData).map(values -> {
            List<Map<String, Object>> driverList = values.getT1();
            Map<Integer, Map<String, Object>> byId = new LinkedHashMap<>();
            driverList.forEach(driver -> byId.put((Integer) driver.get("driverId"), driver));
            apply(byId, values.getT2(), "position", event -> {
                event.put("positionSource", "POSITION_DATA");
                event.put("positionObservedAt", event.remove("observedAt"));
                return event;
            });
            apply(byId, values.getT3(), "location", event -> event);
            apply(byId, values.getT4(), "carData", event -> event);
            Map<String, Object> snapshot = new LinkedHashMap<>();
            snapshot.put("currentTime", at);
            snapshot.put("drivers", driverList);
            return snapshot;
        });
    }

    public Mono<Map<String, Object>> batch(int sessionId, Instant start, Instant end) {
        return Mono.zip(
            positions(sessionId, start, end).collectList(),
            locations(sessionId, start, end).collectList(),
            carData(sessionId, start, end).collectList()
        ).map(values -> {
            Map<String, Object> batch = new LinkedHashMap<>();
            batch.put("windowStart", start);
            batch.put("windowEnd", end);
            batch.put("currentTime", end);
            batch.put("positions", values.getT1());
            batch.put("locations", values.getT2());
            batch.put("carData", values.getT3());
            return batch;
        });
    }

    private Flux<Map<String, Object>> snapshotDrivers(int sessionId) {
        return database.sql("""
            SELECT sd.driver_id, sd.driver_number, sg.position AS grid_position
            FROM session_drivers sd
            LEFT JOIN starting_grid sg ON sg.session_id = sd.session_id AND sg.driver_id = sd.driver_id
            WHERE sd.session_id = :sessionId
            ORDER BY COALESCE(sg.position, 32767), sd.driver_number
            """).bind("sessionId", sessionId).map((row, metadata) -> {
                Map<String, Object> driver = new LinkedHashMap<>();
                driver.put("driverId", integer(row, "driver_id"));
                driver.put("driverNumber", integer(row, "driver_number"));
                Integer grid = integer(row, "grid_position");
                driver.put("position", grid);
                driver.put("positionObservedAt", null);
                driver.put("positionSource", grid == null ? "NONE" : "STARTING_GRID");
                driver.put("location", null);
                driver.put("carData", null);
                return driver;
            }).all();
    }

    private Flux<Map<String, Object>> latestPositions(int sessionId, Instant at) {
        return database.sql("""
            SELECT DISTINCT ON (p.driver_id) p.driver_id, p.observed_at, p.position
            FROM position_data p
            WHERE p.session_id = :sessionId AND p.observed_at <= :at
            ORDER BY p.driver_id, p.observed_at DESC
            """).bind("sessionId", sessionId).bind("at", utc(at))
            .map((row, metadata) -> position(row)).all();
    }

    private Flux<Map<String, Object>> latestLocations(int sessionId, Instant at) {
        return database.sql("""
            SELECT DISTINCT ON (p.driver_id) p.driver_id, p.observed_at, p.x, p.y, p.z
            FROM location_point p
            WHERE p.session_id = :sessionId AND p.observed_at <= :at
            ORDER BY p.driver_id, p.observed_at DESC
            """).bind("sessionId", sessionId).bind("at", utc(at))
            .map((row, metadata) -> location(row)).all();
    }

    private Flux<Map<String, Object>> latestCarData(int sessionId, Instant at) {
        return database.sql("""
            SELECT DISTINCT ON (p.driver_id) p.driver_id, p.observed_at, p.speed, p.rpm,
                   p.n_gear, p.throttle, p.brake
            FROM car_data p
            WHERE p.session_id = :sessionId AND p.observed_at <= :at
            ORDER BY p.driver_id, p.observed_at DESC
            """).bind("sessionId", sessionId).bind("at", utc(at))
            .map((row, metadata) -> carData(row)).all();
    }

    private Flux<Map<String, Object>> positions(int sessionId, Instant start, Instant end) {
        return database.sql("""
            SELECT p.driver_id, sd.driver_number, p.observed_at, p.position
            FROM position_data p
            JOIN session_drivers sd ON sd.session_id = p.session_id AND sd.driver_id = p.driver_id
            WHERE p.session_id = :sessionId AND p.observed_at > :start AND p.observed_at <= :end
            ORDER BY p.observed_at, p.driver_id
            """).bind("sessionId", sessionId).bind("start", utc(start)).bind("end", utc(end))
            .map((row, metadata) -> positionWithNumber(row)).all();
    }

    private Flux<Map<String, Object>> locations(int sessionId, Instant start, Instant end) {
        return database.sql("""
            SELECT p.driver_id, sd.driver_number, p.observed_at, p.x, p.y, p.z
            FROM location_point p
            JOIN session_drivers sd ON sd.session_id = p.session_id AND sd.driver_id = p.driver_id
            WHERE p.session_id = :sessionId AND p.observed_at > :start AND p.observed_at <= :end
            ORDER BY p.observed_at, p.driver_id
            """).bind("sessionId", sessionId).bind("start", utc(start)).bind("end", utc(end))
            .map((row, metadata) -> withDriverNumber(location(row), row)).all();
    }

    private Flux<Map<String, Object>> carData(int sessionId, Instant start, Instant end) {
        return database.sql("""
            SELECT p.driver_id, sd.driver_number, p.observed_at, p.speed, p.rpm,
                   p.n_gear, p.throttle, p.brake
            FROM car_data p
            JOIN session_drivers sd ON sd.session_id = p.session_id AND sd.driver_id = p.driver_id
            WHERE p.session_id = :sessionId AND p.observed_at > :start AND p.observed_at <= :end
            ORDER BY p.observed_at, p.driver_id
            """).bind("sessionId", sessionId).bind("start", utc(start)).bind("end", utc(end))
            .map((row, metadata) -> withDriverNumber(carData(row), row)).all();
    }

    private void apply(Map<Integer, Map<String, Object>> drivers, List<Map<String, Object>> events,
                       String field, java.util.function.Function<Map<String, Object>, Map<String, Object>> mapper) {
        for (Map<String, Object> event : events) {
            Integer id = (Integer) event.remove("driverId");
            Map<String, Object> driver = drivers.get(id);
            if (driver == null) continue;
            if (field.equals("position")) {
                Map<String, Object> mapped = mapper.apply(event);
                driver.put("position", mapped.get("position"));
                driver.put("positionObservedAt", mapped.get("positionObservedAt"));
                driver.put("positionSource", mapped.get("positionSource"));
            } else {
                driver.put(field, mapper.apply(event));
            }
        }
    }

    private Map<String, Object> position(Row row) {
        Map<String, Object> value = base(row);
        value.put("observedAt", instant(row, "observed_at"));
        value.put("position", integer(row, "position"));
        return value;
    }

    private Map<String, Object> positionWithNumber(Row row) {
        return withDriverNumber(position(row), row);
    }

    private Map<String, Object> location(Row row) {
        Map<String, Object> value = base(row);
        value.put("observedAt", instant(row, "observed_at"));
        value.put("x", row.get("x", Double.class));
        value.put("y", row.get("y", Double.class));
        value.put("z", row.get("z", Double.class));
        return value;
    }

    private Map<String, Object> carData(Row row) {
        Map<String, Object> value = base(row);
        value.put("observedAt", instant(row, "observed_at"));
        value.put("speed", integer(row, "speed"));
        value.put("rpm", integer(row, "rpm"));
        value.put("gear", integer(row, "n_gear"));
        value.put("throttle", integer(row, "throttle"));
        value.put("brake", integer(row, "brake"));
        return value;
    }

    private Map<String, Object> base(Row row) {
        Map<String, Object> value = new LinkedHashMap<>();
        value.put("driverId", integer(row, "driver_id"));
        return value;
    }

    private Map<String, Object> withDriverNumber(Map<String, Object> value, Row row) {
        value.put("driverNumber", integer(row, "driver_number"));
        return value;
    }

    private static Instant instant(Row row, String name) {
        OffsetDateTime value = row.get(name, OffsetDateTime.class);
        return value == null ? null : value.toInstant();
    }

    private static Integer integer(Row row, String name) {
        Number value = (Number) row.get(name);
        return value == null ? null : value.intValue();
    }

    private static OffsetDateTime utc(Instant instant) {
        return instant.atOffset(ZoneOffset.UTC);
    }
}
