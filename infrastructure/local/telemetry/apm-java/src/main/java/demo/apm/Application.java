package demo.apm;

import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.time.Duration;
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
    return "paid";
  }

  @GetMapping("/fail")
  String fail() {
    throw new IllegalStateException("synthetic card 4111111111111111 declined for 'synthetic-customer'");
  }
}
