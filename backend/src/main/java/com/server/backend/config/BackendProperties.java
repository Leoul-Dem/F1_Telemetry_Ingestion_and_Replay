package com.server.backend.config;

import java.time.Duration;
import java.util.List;
import org.springframework.boot.context.properties.ConfigurationProperties;

@ConfigurationProperties(prefix = "backend")
public record BackendProperties(Cors cors, Replay replay) {
    public BackendProperties {
        cors = cors == null ? new Cors(List.of("http://localhost:3000", "http://localhost:5500")) : cors;
        replay = replay == null ? new Replay(Duration.ofMillis(250), List.of(0.25, 0.5, 1.0, 2.0, 4.0, 8.0), 100, 8192) : replay;
    }

    public record Cors(List<String> allowedOrigins) {
        public Cors {
            allowedOrigins = allowedOrigins == null ? List.of() : List.copyOf(allowedOrigins);
        }
    }

    public record Replay(Duration emissionInterval, List<Double> allowedSpeeds, int maxConnections, int commandMaxBytes) {
        public Replay {
            emissionInterval = emissionInterval == null ? Duration.ofMillis(250) : emissionInterval;
            allowedSpeeds = allowedSpeeds == null ? List.of(0.25, 0.5, 1.0, 2.0, 4.0, 8.0) : List.copyOf(allowedSpeeds);
            maxConnections = maxConnections <= 0 ? 100 : maxConnections;
            commandMaxBytes = commandMaxBytes <= 0 ? 8192 : commandMaxBytes;
        }
    }
}
