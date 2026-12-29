package demo.apm;

import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

/**
 * Java service of the local APM demo. All data is synthetic. The OpenTelemetry
 * Java agent adds HTTP, JDBC, exception and JVM telemetry.
 */
@SpringBootApplication
@RestController
public class Application {
  // The literal is synthetic; Heimdall stores it as "?".
  static final String STATEMENT =
      "SELECT id FROM orders WHERE customer = 'synthetic-customer' AND SLOW(250) = 0";

  private final JdbcTemplate jdbc;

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
  String pay() {
    jdbc.queryForList(STATEMENT, Integer.class);
    return "paid";
  }

  @GetMapping("/fail")
  String fail() {
    throw new IllegalStateException("synthetic card 4111111111111111 declined for 'synthetic-customer'");
  }
}
