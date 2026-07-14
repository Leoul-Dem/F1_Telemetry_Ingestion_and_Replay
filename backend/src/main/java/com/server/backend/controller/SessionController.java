package com.server.backend.controller;

import com.server.backend.error.ApiException;
import com.server.backend.repository.MetadataRepository;
import java.util.Map;
import java.util.Set;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;
import reactor.core.publisher.Flux;
import reactor.core.publisher.Mono;

@RestController
@RequestMapping("/api/v1")
public class SessionController {
    private static final Set<String> SESSION_TYPES = Set.of(
        "Practice", "Qualifying", "Race", "Sprint Qualifying", "Sprint");
    private final MetadataRepository repository;

    public SessionController(MetadataRepository repository) {
        this.repository = repository;
    }

    @GetMapping("/seasons")
    Flux<Integer> seasons() {
        return repository.seasons();
    }

    @GetMapping("/circuits")
    Flux<Map<String, Object>> circuits(@RequestParam(required = false) Integer year) {
        validateYear(year);
        return repository.circuits(year);
    }

    @GetMapping("/sessions")
    Flux<Map<String, Object>> sessions(
        @RequestParam(required = false) Integer year,
        @RequestParam(required = false) Integer circuitId,
        @RequestParam(required = false) String type,
        @RequestParam(defaultValue = "true") boolean replayable
    ) {
        validateYear(year);
        if (circuitId != null && circuitId <= 0) throw new IllegalArgumentException("circuitId must be positive");
        if (type != null && !SESSION_TYPES.contains(type)) throw new IllegalArgumentException("unsupported session type: " + type);
        return repository.sessions(year, circuitId, type, replayable);
    }

    @GetMapping("/sessions/{sessionId}")
    Mono<Map<String, Object>> session(@PathVariable int sessionId) {
        validateId(sessionId);
        return repository.session(sessionId)
            .switchIfEmpty(Mono.error(ApiException.notFound("No session exists with ID " + sessionId)));
    }

    @GetMapping("/sessions/{sessionId}/results")
    Flux<Map<String, Object>> results(@PathVariable int sessionId) {
        validateId(sessionId);
        return ensureSession(sessionId).thenMany(repository.results(sessionId));
    }

    @GetMapping("/sessions/{sessionId}/starting-grid")
    Flux<Map<String, Object>> startingGrid(@PathVariable int sessionId) {
        validateId(sessionId);
        return ensureSession(sessionId).thenMany(repository.startingGrid(sessionId));
    }

    @GetMapping("/sessions/{sessionId}/replay")
    Mono<Map<String, Object>> replay(@PathVariable int sessionId) {
        validateId(sessionId);
        return repository.replayInfo(sessionId)
            .switchIfEmpty(Mono.error(ApiException.notFound("No session exists with ID " + sessionId)));
    }

    private Mono<Void> ensureSession(int sessionId) {
        return repository.sessionExists(sessionId).flatMap(found -> found
            ? Mono.empty()
            : Mono.error(ApiException.notFound("No session exists with ID " + sessionId)));
    }

    private static void validateId(int id) {
        if (id <= 0) throw new IllegalArgumentException("sessionId must be positive");
    }

    private static void validateYear(Integer year) {
        if (year != null && (year < 1950 || year > 2200)) {
            throw new IllegalArgumentException("year must be between 1950 and 2200");
        }
    }
}
