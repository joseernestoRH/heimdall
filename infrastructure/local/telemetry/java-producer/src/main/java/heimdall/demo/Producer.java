package heimdall.demo;

import io.opentelemetry.api.GlobalOpenTelemetry;
import io.opentelemetry.api.OpenTelemetry;
import io.opentelemetry.api.common.AttributeKey;
import io.opentelemetry.api.common.Attributes;
import io.opentelemetry.api.metrics.LongCounter;
import io.opentelemetry.api.metrics.Meter;
import io.opentelemetry.api.trace.Span;
import io.opentelemetry.api.trace.Tracer;
import io.opentelemetry.context.Scope;

public final class Producer {
  private Producer() {}

  public static void main(String[] args) {
    OpenTelemetry otel = GlobalOpenTelemetry.get();
    Tracer tracer = otel.getTracer("heimdall.demo.producer");
    Meter meter = otel.getMeter("heimdall.demo.producer");
    LongCounter requests = meter.counterBuilder("http.server.duration").build();

    Span span = tracer.spanBuilder("GET /checkout").startSpan();
    try (Scope scope = span.makeCurrent()) {
      requests.add(1, Attributes.of(AttributeKey.stringKey("http.route"), "/checkout"));
      otel.getLogsBridge()
          .loggerBuilder("heimdall.demo.producer")
          .build()
          .logRecordBuilder()
          .setBody("checkout ok")
          .emit();
      System.out.println("TRACE_ID=" + span.getSpanContext().getTraceId());
    } finally {
      span.end();
    }
  }
}
