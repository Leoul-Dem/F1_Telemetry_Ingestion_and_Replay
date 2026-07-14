package com.server.backend.websocket;

import tools.jackson.databind.JsonNode;
import tools.jackson.databind.ObjectMapper;
import com.server.backend.config.BackendProperties;
import com.server.backend.repository.MetadataRepository;
import com.server.backend.repository.ReplayRepository;
import java.time.Duration;
import java.time.Instant;
import java.time.OffsetDateTime;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.concurrent.atomic.AtomicInteger;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.stereotype.Component;
import org.springframework.web.reactive.socket.CloseStatus;
import org.springframework.web.reactive.socket.WebSocketHandler;
import org.springframework.web.reactive.socket.WebSocketSession;
import reactor.core.Disposable;
import reactor.core.publisher.Flux;
import reactor.core.publisher.Mono;
import reactor.core.publisher.Sinks;
import reactor.util.concurrent.Queues;

@Component
public class TelemetryWebSocketHandler implements WebSocketHandler {
    private static final Logger log = LoggerFactory.getLogger(TelemetryWebSocketHandler.class);
    private final MetadataRepository metadata;
    private final ReplayRepository replay;
    private final ObjectMapper json;
    private final BackendProperties properties;
    private final AtomicInteger connections = new AtomicInteger();

    public TelemetryWebSocketHandler(MetadataRepository metadata, ReplayRepository replay,
                                     ObjectMapper json, BackendProperties properties) {
        this.metadata = metadata;
        this.replay = replay;
        this.json = json;
        this.properties = properties;
    }

    @Override
    public Mono<Void> handle(WebSocketSession session) {
        Integer sessionId = sessionId(session);
        if (sessionId == null) return session.close(CloseStatus.BAD_DATA);
        if (connections.incrementAndGet() > properties.replay().maxConnections()) {
            connections.decrementAndGet();
            return session.close(CloseStatus.POLICY_VIOLATION);
        }

        return metadata.replayBounds(sessionId)
            .switchIfEmpty(Mono.error(new MissingSessionException()))
            .flatMap(info -> {
                if (!Boolean.TRUE.equals(info.get("replayable"))) {
                    return session.close(new CloseStatus(1008, "Session is not replayable"));
                }
                Instant start = instant(info.get("startTime"));
                Instant end = instant(info.get("endTime"));
                ReplayClient client = new ReplayClient(sessionId, start, end, session);
                log.info("Replay connection opened: connectionId={}, sessionId={}", session.getId(), sessionId);
                client.emit("CONNECTED", null, Map.of("sessionId", sessionId, "startTime", start, "endTime", end));
                client.emitState(null);
                client.emitSnapshot();

                Mono<Void> receive = session.receive()
                    .map(message -> message.getPayloadAsText())
                    .concatMap(payload -> client.command(payload))
                    .doFinally(signal -> client.close())
                    .then();
                Mono<Void> send = session.send(client.outbound.asFlux().map(session::textMessage));
                return Mono.when(receive, send);
            })
            .onErrorResume(MissingSessionException.class,
                failure -> session.close(new CloseStatus(1008, "Session not found")))
            .doFinally(signal -> connections.decrementAndGet());
    }

    private final class ReplayClient {
        private final int sessionId;
        private final Instant start;
        private final Instant end;
        private final WebSocketSession socket;
        private final Sinks.Many<String> outbound = Sinks.many().unicast()
            .onBackpressureBuffer(Queues.<String>get(256).get());
        private String status = "READY";
        private Instant current;
        private Instant cursor;
        private double speed = 1.0;
        private long anchorNanos;
        private Instant anchorReplay;
        private long generation;
        private Disposable ticker;

        private ReplayClient(int sessionId, Instant start, Instant end, WebSocketSession socket) {
            this.sessionId = sessionId;
            this.start = start;
            this.end = end;
            this.socket = socket;
            this.current = start;
            this.cursor = start;
        }

        Mono<Void> command(String payload) {
            if (payload.getBytes(java.nio.charset.StandardCharsets.UTF_8).length > properties.replay().commandMaxBytes()) {
                return error(null, "MESSAGE_TOO_LARGE", "Command exceeds configured size limit");
            }
            try {
                JsonNode command = json.readTree(payload);
                String type = requiredText(command, "type").toUpperCase();
                log.debug("Replay command: connectionId={}, sessionId={}, type={}", socket.getId(), sessionId, type);
                String requestId = command.path("requestId").isTextual() ? command.path("requestId").asText() : null;
                JsonNode data = command.path("data");
                return switch (type) {
                    case "GET_STATE" -> { emitState(requestId); yield Mono.empty(); }
                    case "PLAY" -> play(requestId, data);
                    case "PAUSE" -> pause(requestId);
                    case "STOP" -> stop(requestId);
                    case "SEEK" -> seek(requestId, data);
                    case "SET_SPEED", "SPEED" -> setSpeed(requestId, data);
                    default -> error(requestId, "UNKNOWN_COMMAND", "Unknown command: " + type);
                };
            } catch (IllegalArgumentException exception) {
                return error(null, "INVALID_COMMAND", exception.getMessage());
            } catch (Exception exception) {
                return error(null, "INVALID_MESSAGE", "Invalid message format");
            }
        }

        synchronized Mono<Void> play(String requestId, JsonNode data) {
            Instant requested = optionalInstant(data, "startTime");
            if (requested != null) setCurrent(requested);
            else if (status.equals("STOPPED") || status.equals("COMPLETED")) setCurrent(start);
            else if (status.equals("PLAYING")) current = currentNow();
            status = "PLAYING";
            anchorReplay = current;
            anchorNanos = System.nanoTime();
            generation++;
            startTicker();
            emitState(requestId);
            return Mono.empty();
        }

        synchronized Mono<Void> pause(String requestId) {
            if (!status.equals("PLAYING")) return error(requestId, "INVALID_STATE", "Playback is not playing");
            current = currentNow();
            status = "PAUSED";
            generation++;
            stopTicker();
            emitState(requestId);
            return Mono.empty();
        }

        synchronized Mono<Void> stop(String requestId) {
            status = "STOPPED";
            generation++;
            stopTicker();
            setCurrent(start);
            emitState(requestId);
            emitSnapshot();
            return Mono.empty();
        }

        synchronized Mono<Void> seek(String requestId, JsonNode data) {
            Instant target = requiredInstant(data, "targetTime");
            validateTime(target);
            generation++;
            setCurrent(target);
            if (status.equals("PLAYING")) {
                anchorReplay = current;
                anchorNanos = System.nanoTime();
            }
            emitState(requestId);
            emitSnapshot();
            return Mono.empty();
        }

        synchronized Mono<Void> setSpeed(String requestId, JsonNode data) {
            JsonNode value = data.path("speed");
            if (!value.isNumber()) return error(requestId, "INVALID_SPEED", "speed is required");
            double requested = value.asDouble();
            if (!properties.replay().allowedSpeeds().contains(requested)) {
                return error(requestId, "INVALID_SPEED", "Unsupported playback speed: " + requested);
            }
            if (status.equals("PLAYING")) {
                current = currentNow();
                anchorReplay = current;
                anchorNanos = System.nanoTime();
            }
            speed = requested;
            emitState(requestId);
            return Mono.empty();
        }

        private synchronized Mono<Void> tick() {
            if (!status.equals("PLAYING")) return Mono.empty();
            Instant target = currentNow();
            if (!target.isAfter(cursor)) return Mono.empty();
            Instant windowStart = cursor;
            Instant windowEnd = target.isAfter(end) ? end : target;
            long expectedGeneration = generation;
            return replay.batch(sessionId, windowStart, windowEnd).doOnNext(batch -> {
                synchronized (this) {
                    if (generation != expectedGeneration || !status.equals("PLAYING")) return;
                    cursor = windowEnd;
                    current = windowEnd;
                    emit("TELEMETRY_BATCH", null, batch);
                    if (!windowEnd.isBefore(end)) {
                        status = "COMPLETED";
                        emit("PLAYBACK_COMPLETE", null, null);
                        emitState(null);
                    }
                }
            }).then();
        }

        private synchronized void startTicker() {
            stopTicker();
            Duration interval = properties.replay().emissionInterval();
            ticker = Flux.interval(interval, interval)
                .concatMap(ignored -> tick().onErrorResume(failure -> error(null, "REPLAY_QUERY_FAILED", "Unable to read telemetry")))
                .subscribe();
        }

        private synchronized void stopTicker() {
            if (ticker != null) {
                ticker.dispose();
                ticker = null;
            }
        }

        private void emitSnapshot() {
            final long expected;
            final Instant at;
            synchronized (this) {
                expected = generation;
                at = current;
            }
            replay.snapshot(sessionId, at).subscribe(snapshot -> {
                synchronized (this) {
                    if (expected == generation) emit("TELEMETRY_SNAPSHOT", null, snapshot);
                }
            }, failure -> error(null, "SNAPSHOT_QUERY_FAILED", "Unable to read telemetry snapshot").subscribe());
        }

        private synchronized Instant currentNow() {
            if (!status.equals("PLAYING")) return current;
            long elapsedNanos = Math.max(0, System.nanoTime() - anchorNanos);
            long replayNanos = (long) (elapsedNanos * speed);
            Instant value = anchorReplay.plusNanos(replayNanos);
            return value.isAfter(end) ? end : value;
        }

        private synchronized void setCurrent(Instant value) {
            validateTime(value);
            current = value;
            cursor = value;
            anchorReplay = value;
            anchorNanos = System.nanoTime();
        }

        private void validateTime(Instant value) {
            if (value.isBefore(start) || value.isAfter(end)) {
                throw new IllegalArgumentException("target time must be within replay bounds");
            }
        }

        private synchronized void emitState(String requestId) {
            Instant now = currentNow();
            Map<String, Object> state = new LinkedHashMap<>();
            state.put("sessionId", sessionId);
            state.put("status", status);
            state.put("currentTime", now);
            state.put("startTime", start);
            state.put("endTime", end);
            state.put("speed", speed);
            state.put("elapsedMs", Duration.between(start, now).toMillis());
            state.put("durationMs", Duration.between(start, end).toMillis());
            emit("REPLAY_STATE", requestId, state);
        }

        private Mono<Void> error(String requestId, String code, String message) {
            emit("ERROR", requestId, Map.of("code", code, "message", message));
            return Mono.empty();
        }

        private void emit(String type, String requestId, Object data) {
            Map<String, Object> envelope = new LinkedHashMap<>();
            envelope.put("type", type);
            if (requestId != null) envelope.put("requestId", requestId);
            envelope.put("data", data);
            try {
                Sinks.EmitResult result = outbound.tryEmitNext(json.writeValueAsString(envelope));
                if (result == Sinks.EmitResult.FAIL_OVERFLOW) {
                    socket.close(CloseStatus.POLICY_VIOLATION).subscribe();
                }
            } catch (Exception exception) {
                outbound.tryEmitError(exception);
            }
        }

        private synchronized void close() {
            log.info("Replay connection closed: connectionId={}, sessionId={}", socket.getId(), sessionId);
            generation++;
            stopTicker();
            outbound.tryEmitComplete();
        }
    }

    private static final class MissingSessionException extends RuntimeException {}

    private static Integer sessionId(WebSocketSession session) {
        String[] parts = session.getHandshakeInfo().getUri().getPath().split("/");
        if (parts.length != 5) return null;
        try {
            int value = Integer.parseInt(parts[4]);
            return value > 0 ? value : null;
        } catch (NumberFormatException exception) {
            return null;
        }
    }

    private static String requiredText(JsonNode root, String field) {
        JsonNode value = root.path(field);
        if (!value.isTextual() || value.asText().isBlank()) throw new IllegalArgumentException(field + " is required");
        return value.asText();
    }

    private static Instant requiredInstant(JsonNode data, String field) {
        Instant value = optionalInstant(data, field);
        if (value == null) throw new IllegalArgumentException(field + " is required");
        return value;
    }

    private static Instant optionalInstant(JsonNode data, String field) {
        JsonNode value = data.path(field);
        if (value.isMissingNode() || value.isNull()) return null;
        if (!value.isTextual()) throw new IllegalArgumentException(field + " must be an ISO 8601 timestamp");
        try {
            return OffsetDateTime.parse(value.asText()).toInstant();
        } catch (Exception exception) {
            throw new IllegalArgumentException(field + " must contain a UTC offset");
        }
    }

    private static Instant instant(Object value) {
        if (value instanceof OffsetDateTime timestamp) return timestamp.toInstant();
        if (value instanceof Instant timestamp) return timestamp;
        throw new IllegalArgumentException("Missing replay bounds");
    }
}
