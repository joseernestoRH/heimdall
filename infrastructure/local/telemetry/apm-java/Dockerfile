# Local APM demo service (synthetic telemetry only). Tests run during the build.
FROM maven:3.9.11-eclipse-temurin-21 AS build
WORKDIR /src
COPY pom.xml .
COPY src ./src
RUN mvn -q -B package

FROM eclipse-temurin:21-jre
WORKDIR /app
ADD --checksum=sha256:da44154cea128257779c8a782b9651fd7c0c6aa177cd3810f9a867ac8509555d \
    https://github.com/open-telemetry/opentelemetry-java-instrumentation/releases/download/v2.34.0/opentelemetry-javaagent.jar \
    /app/opentelemetry-javaagent.jar
COPY --from=build /src/target/app.jar /app/app.jar
RUN chmod 644 /app/opentelemetry-javaagent.jar /app/app.jar
USER 65532:65532
ENTRYPOINT ["java", "-javaagent:/app/opentelemetry-javaagent.jar", "-jar", "/app/app.jar"]
