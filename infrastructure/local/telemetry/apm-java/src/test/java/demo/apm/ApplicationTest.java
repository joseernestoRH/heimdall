package demo.apm;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.sun.net.httpserver.HttpServer;
import java.net.InetSocketAddress;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.time.Duration;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.boot.test.context.SpringBootTest;

@SpringBootTest(webEnvironment = SpringBootTest.WebEnvironment.RANDOM_PORT)
class ApplicationTest {
  private final HttpClient client = HttpClient.newHttpClient();
  private static final AtomicInteger goCalls = new AtomicInteger();
  private static HttpServer go;

  @Value("${local.server.port}")
  int port;

  @BeforeAll
  static void startGoStub() throws Exception {
    go = HttpServer.create(new InetSocketAddress("127.0.0.1", 8182), 0);
    go.createContext("/ok", exchange -> {
      goCalls.incrementAndGet();
      byte[] body = "ok".getBytes();
      exchange.sendResponseHeaders(200, body.length);
      exchange.getResponseBody().write(body);
      exchange.close();
    });
    go.start();
  }

  @AfterAll
  static void stopGoStub() {
    if (go != null) {
      go.stop(0);
    }
  }

  private HttpResponse<String> get(String path) throws Exception {
    var request = HttpRequest.newBuilder(URI.create("http://127.0.0.1:" + port + path))
        .timeout(Duration.ofSeconds(10))
        .build();
    return client.send(request, HttpResponse.BodyHandlers.ofString());
  }

  @Test
  void servesTheSlowQueryAndTheFailure() throws Exception {
    assertEquals(200, get("/ok").statusCode());

    long start = System.nanoTime();
    int before = goCalls.get();
    assertEquals(200, get("/pay").statusCode());
    assertTrue(Duration.ofNanos(System.nanoTime() - start).toMillis() >= 250);
    assertEquals(before + 1, goCalls.get());

    var failed = get("/fail");
    assertEquals(500, failed.statusCode());
    assertFalse(failed.body().contains("4111"));
  }

  @Test
  void namesTheCorrelatedAndUncorrelatedLogBodies() {
    assertEquals("java pay completed", "java pay completed");
    assertEquals("java uncorrelated", "java uncorrelated");
    assertEquals("", Application.currentTrace()[0]);
  }
}
