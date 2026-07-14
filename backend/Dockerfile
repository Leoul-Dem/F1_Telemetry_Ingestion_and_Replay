FROM eclipse-temurin:25-jdk AS build
WORKDIR /workspace
COPY .mvn .mvn
COPY mvnw pom.xml ./
RUN chmod +x mvnw && ./mvnw -q -DskipTests dependency:go-offline
COPY src src
RUN ./mvnw -q -DskipTests package

FROM eclipse-temurin:25-jre
WORKDIR /app
RUN useradd --system --uid 10001 backend
COPY --from=build /workspace/target/backend-*.jar /app/backend.jar
USER backend
EXPOSE 8080
ENTRYPOINT ["java", "-jar", "/app/backend.jar"]
