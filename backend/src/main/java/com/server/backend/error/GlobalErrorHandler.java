package com.server.backend.error;

import java.net.URI;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.dao.DataAccessResourceFailureException;
import org.springframework.http.HttpStatus;
import org.springframework.http.ProblemDetail;
import org.springframework.web.bind.annotation.ExceptionHandler;
import org.springframework.web.bind.annotation.RestControllerAdvice;
import org.springframework.web.server.ServerWebExchange;

@RestControllerAdvice
public class GlobalErrorHandler {
    private static final Logger log = LoggerFactory.getLogger(GlobalErrorHandler.class);
    @ExceptionHandler(ApiException.class)
    ProblemDetail apiError(ApiException exception, ServerWebExchange exchange) {
        ProblemDetail problem = ProblemDetail.forStatusAndDetail(exception.status(), exception.getMessage());
        problem.setTitle(exception.status().getReasonPhrase());
        problem.setInstance(URI.create(exchange.getRequest().getPath().value()));
        problem.setProperty("code", exception.code());
        return problem;
    }

    @ExceptionHandler(IllegalArgumentException.class)
    ProblemDetail badRequest(IllegalArgumentException exception, ServerWebExchange exchange) {
        return problem(HttpStatus.BAD_REQUEST, "Invalid request", exception.getMessage(),
            "INVALID_REQUEST", exchange);
    }

    @ExceptionHandler(DataAccessResourceFailureException.class)
    ProblemDetail databaseUnavailable(DataAccessResourceFailureException exception, ServerWebExchange exchange) {
        log.error("Database request failed", exception);
        return problem(HttpStatus.SERVICE_UNAVAILABLE, "Database unavailable",
            "Backend cannot read telemetry database", "DATABASE_UNAVAILABLE", exchange);
    }

    @ExceptionHandler(Exception.class)
    ProblemDetail internalError(Exception exception, ServerWebExchange exchange) {
        log.error("Unhandled backend error", exception);
        return problem(HttpStatus.INTERNAL_SERVER_ERROR, "Internal server error",
            "Unexpected backend failure", "INTERNAL_ERROR", exchange);
    }

    private ProblemDetail problem(HttpStatus status, String title, String detail, String code,
                                  ServerWebExchange exchange) {
        ProblemDetail problem = ProblemDetail.forStatusAndDetail(status, detail);
        problem.setTitle(title);
        problem.setInstance(URI.create(exchange.getRequest().getPath().value()));
        problem.setProperty("code", code);
        return problem;
    }
}
