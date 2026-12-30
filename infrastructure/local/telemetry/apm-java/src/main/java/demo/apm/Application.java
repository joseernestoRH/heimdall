package demo.apm;

import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.time.Instant;
import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.http.HttpStatus;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.server.ResponseStatusException;

/**
 * Java service of the local APM demo. All data is synthetic. The OpenTelemetry
 * Java agent adds HTTP, JDBC, exception and JVM telemetry, and carries the
 * current trace into the loopback call to the Go service.
 */
@SpringBootApplication
@RestController
public class Application {
  // The literal is synthetic; Heimdall stores it as "?".
  static final String STATEMENT =
      "SELECT id FROM orders WHERE customer = 'synthetic-customer' AND SLOW(250) = 0";
  // Loopback only: both producers share the API network namespace.
  static final String GO_OK = "http://127.0.0.1:8182/ok";

  private final JdbcTemplate jdbc;
  private final HttpClient outbound =
      HttpClient.newBuilder().connectTimeout(Duration.ofSeconds(2)).followRedirects(HttpClient.Redirect.NEVER).build();

  Application(JdbcTemplate jdbc) {
    this.jdbc = jdbc;
    jdbc.execute("CREATE ALIAS IF NOT EXISTS SLOW FOR 'demo.apm.Application.slow'");
    jdbc.execute("CREATE TABLE IF NOT EXISTS orders (id INT PRIMARY KEY, customer VARCHAR(64))");
    jdbc.update("MERGE INTO orders VALUES (1, 'synthetic-customer')");
    emitLog("java uncorrelated", "", "");
  }

  public static void main(String[] args) {
    SpringApplication.run(Application.class, args);
  }

  /** H2 function that makes one query slow. */
  public static int slow(int millis) throws InterruptedException {
    Thread.sleep(Math.max(0, Math.min(millis, 1000)));
    return 0;
  }

  @GetMapping("/ok")
  String ok() {
    return "ok";
  }

  @GetMapping("/pay")
  String pay() throws Exception {
    jdbc.queryForList(STATEMENT, Integer.class);
    var request = HttpRequest.newBuilder(URI.create(GO_OK)).timeout(Duration.ofSeconds(2)).GET().build();
    var response = outbound.send(request, HttpResponse.BodyHandlers.discarding());
    if (response.statusCode() != 200) {
      throw new ResponseStatusException(HttpStatus.BAD_GATEWAY, "go service returned " + response.statusCode());
    }
    String[] ids = currentTrace();
    emitLog("java pay completed", ids[0], ids[1]);
    return "paid";
  }

  /** Reads the current span from the Java agent when it is present. */
  static String[] currentTrace() {
    try {
      Class<?> bridge = Class.forName("io.opentelemetry.javaagent.bootstrap.Java8BytecodeBridge");
      Object current = bridge.getMethod("currentSpan").invoke(null);
      // Invoke the public Span interface: the SDK implementation is not accessible
      // to the application module.
      Class<?> spanApi = Class.forName("io.opentelemetry.javaagent.shaded.io.opentelemetry.api.trace.Span");
      Object context = spanApi.getMethod("getSpanContext").invoke(current);
      Class<?> contextApi = Class.forName("io.opentelemetry.javaagent.shaded.io.opentelemetry.api.trace.SpanContext");
      String traceId = String.valueOf(contextApi.getMethod("getTraceId").invoke(context));
      String spanId = String.valueOf(contextApi.getMethod("getSpanId").invoke(context));
      if (traceId.isEmpty() || "null".equals(traceId) || traceId.chars().allMatch(ch -> ch == '0')) {
        return new String[] {"", ""};
      }
      return new String[] {traceId, "null".equals(spanId) ? "" : spanId};
    } catch (ReflectiveOperationException ignored) {
      return new String[] {"", ""};
    }
  }

  static void emitLog(String body, String traceId, String spanId) {
    String endpoint = System.getenv().getOrDefault("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4318");
    String headers = System.getenv().getOrDefault("OTEL_EXPORTER_OTLP_HEADERS", "");
    String token = "";
    for (String part : headers.split(",")) {
      String[] pair = part.split("=", 2);
      if (pair.length == 2 && pair[0].trim().equalsIgnoreCase("Authorization")) {
        token = pair[1].trim().replace("%20", " ");
      }
    }
    if (token.isEmpty()) {
      return;
    }
    String json =
        "{\"resourceLogs\":[{\"resource\":{\"attributes\":[{\"key\":\"service.name\",\"value\":{\"stringValue\":\"apm-java\"}},"
            + "{\"key\":\"service.namespace\",\"value\":{\"stringValue\":\"demo\"}},"
            + "{\"key\":\"deployment.environment.name\",\"value\":{\"stringValue\":\"local\"}}]},"
            + "\"scopeLogs\":[{\"logRecords\":[{\"timeUnixNano\":\""
            + Instant.now().toEpochMilli() * 1_000_000L
            + "\",\"severityText\":\"INFO\",\"severityNumber\":9,\"body\":{\"stringValue\":\""
            + body
            + "\"}"
            + (traceId.isEmpty() ? "" : ",\"traceId\":\"" + traceId + "\",\"spanId\":\"" + spanId + "\"")
            + "}]}]}]}";
    try {
      HttpRequest request =
          HttpRequest.newBuilder(URI.create(endpoint.replaceAll("/$", "") + "/v1/logs"))
              .timeout(Duration.ofSeconds(2))
              .header("Content-Type", "application/json")
              .header("Authorization", token)
              .POST(HttpRequest.BodyPublishers.ofString(json, StandardCharsets.UTF_8))
              .build();
      HttpClient.newBuilder().connectTimeout(Duration.ofSeconds(2)).build().send(request, HttpResponse.BodyHandlers.discarding());
    } catch (Exception ignored) {
      // The request path stays available when ingest is absent, as in unit tests.
    }
  }

  @GetMapping("/fail")
  String fail() {
    throw new IllegalStateException("synthetic card 4111111111111111 declined for 'synthetic-customer'");
  }
}
