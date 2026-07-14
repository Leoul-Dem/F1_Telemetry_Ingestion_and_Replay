package com.server.backend.controller;

import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.mockito.Mockito.when;

import com.server.backend.error.ApiException;
import com.server.backend.repository.MetadataRepository;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.mockito.Mock;
import org.mockito.MockitoAnnotations;
import reactor.core.publisher.Mono;
import reactor.test.StepVerifier;

class SessionControllerTest {
    @Mock
    private MetadataRepository repository;
    private SessionController controller;

    @BeforeEach
    void setUp() {
        MockitoAnnotations.openMocks(this);
        controller = new SessionController(repository);
    }

    @Test
    void rejectsInvalidYear() {
        assertThrows(IllegalArgumentException.class,
            () -> controller.sessions(1949, null, null, true));
    }

    @Test
    void rejectsUnknownSessionType() {
        assertThrows(IllegalArgumentException.class,
            () -> controller.sessions(null, null, "Warmup", true));
    }

    @Test
    void reportsMissingSession() {
        when(repository.session(9140)).thenReturn(Mono.empty());

        StepVerifier.create(controller.session(9140))
            .expectErrorMatches(error -> error instanceof ApiException
                && ((ApiException) error).status().value() == 404)
            .verify();
    }
}
