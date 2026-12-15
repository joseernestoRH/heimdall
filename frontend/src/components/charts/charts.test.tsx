import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { describe, expect, it, vi } from "vitest";
import type { Check } from "@/api/schemas";
import { checkFixture, coverageFixture, incidentFixture, latencyFixture } from "@/test/fixtures";
import { buildLatencySeries } from "./adapters";
import { CheckTimeline } from "./CheckTimeline";
import { HealthDistribution } from "./HealthDistribution";
import { IncidentTimeline } from "./IncidentTimeline";
import { LatencyChart } from "./LatencyChart";
import { PercentileStrip } from "./PercentileStrip";
import { UptimeCoverage } from "./UptimeCoverage";

function inRouter(ui: React.ReactElement) {
  const router = createMemoryRouter([{ path: "*", element: ui }]);
  return render(<RouterProvider router={router} />);
}

const checks = (n: number, fn?: (i: number) => Partial<Check>) =>
  Array.from({ length: n }, (_, i) => {
    const at = new Date(Date.parse("2026-12-15T10:00:00Z") + i * 60_000).toISOString();
    return checkFixture({ id: `c${i}`, scheduledAt: at, checkedAt: at, ...fn?.(i) });
  });

describe("UptimeCoverage", () => {
  it("shows 'Not measured' for zero eligible samples, never 100%", () => {
    render(
      <UptimeCoverage
        uptimeRatio={null}
        samples={{ eligible: 0, healthy: 0, unhealthy: 0, excluded: 3 }}
        coverage={coverageFixture()}
        windowFrom={coverageFixture().from}
      />,
    );
    expect(screen.getByText("Not measured")).toBeInTheDocument();
    expect(screen.queryByText("100%")).not.toBeInTheDocument();
    expect(screen.getByText(/3 canceled excluded/)).toBeInTheDocument();
  });

  it("flags a low sample count next to a perfect ratio", () => {
    render(
      <UptimeCoverage
        uptimeRatio={1}
        samples={{ eligible: 1, healthy: 1, unhealthy: 0, excluded: 0 }}
        coverage={coverageFixture()}
        windowFrom={coverageFixture().from}
      />,
    );
    expect(screen.getByText("100%")).toBeInTheDocument();
    expect(screen.getByText("n=1")).toBeInTheDocument();
    expect(screen.getByText(/Low sample count: based on only 1 check\./)).toBeInTheDocument();
  });

  it("discloses truncated coverage", () => {
    const coverage = coverageFixture({ complete: false, truncatedReason: "sample_limit", from: "2026-12-15T00:00:00Z" });
    render(
      <UptimeCoverage
        uptimeRatio={0.98}
        samples={{ eligible: 2000, healthy: 1960, unhealthy: 40, excluded: 0 }}
        coverage={coverage}
        windowFrom="2026-12-14T12:00:00Z"
      />,
    );
    expect(screen.getByText("Partial: sample limit reached")).toBeInTheDocument();
    expect(screen.getByText(/less than the selected window/)).toBeInTheDocument();
  });
});

describe("PercentileStrip", () => {
  it("renders backend percentiles with units", () => {
    render(<PercentileStrip latency={latencyFixture} healthySamples={99} />);
    expect(screen.getByText("P95").nextSibling).toHaveTextContent("240 ms");
    expect(screen.getByText(/from 99 healthy checks/)).toBeInTheDocument();
  });

  it("states unavailability instead of zeros", () => {
    render(<PercentileStrip latency={null} healthySamples={0} />);
    expect(screen.getByText(/Percentiles unavailable/)).toBeInTheDocument();
    expect(screen.queryByText("0 ms")).not.toBeInTheDocument();
  });
});

describe("HealthDistribution", () => {
  it("lists every state with counts and filters on click", async () => {
    const onSelect = vi.fn();
    render(
      <HealthDistribution
        counts={{ total: 3, healthy: 1, unhealthy: 2, unknown: 0, pending: 0, paused: 0 }}
        scopeLabel="3 monitors (all)"
        onSelect={onSelect}
      />,
    );
    const list = screen.getByRole("list", { name: /Health distribution, 3 monitors/ });
    expect(within(list).getAllByRole("button")).toHaveLength(5);
    expect(screen.getByRole("button", { name: /Pending: 0 of 3/ })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Unhealthy: 2 of 3/ }));
    expect(onSelect).toHaveBeenCalledWith("unhealthy");
  });
});

describe("CheckTimeline", () => {
  it("is keyboard navigable with a single tab stop", async () => {
    const data = checks(3, (i) => (i === 2 ? { outcome: "unhealthy", statusCode: 503, failureReason: "http_5xx" } : {}));
    render(<CheckTimeline checks={data} label="Check outcomes" />);
    const group = screen.getByRole("group", { name: /Check outcomes\. 3 checks: 2 healthy, 1 failed/ });
    await userEvent.tab();
    expect(group).toHaveFocus();
    await userEvent.keyboard("{End}");
    expect(screen.getByText(/Failed · HTTP 503 · HTTP 5xx response/)).toBeInTheDocument();
    await userEvent.keyboard("{ArrowLeft}");
    expect(screen.getByText(/2026-12-15 10:01:00 UTC · Healthy/)).toBeInTheDocument();
  });
});

describe("IncidentTimeline", () => {
  it("links each interval to its incident and labels open incidents", () => {
    const from = Date.parse("2026-12-15T00:00:00Z");
    const to = Date.parse("2026-12-16T00:00:00Z");
    inRouter(
      <IncidentTimeline
        incidents={[
          incidentFixture(),
          incidentFixture({ id: "m2:x", monitorId: "m2", monitorName: null, state: "open", resolvedAt: null, durationSeconds: null }),
        ]}
        from={from}
        to={to}
        now={Date.parse("2026-12-15T12:00:00Z")}
        incidentHref={(id) => `/incidents/${encodeURIComponent(id)}`}
      />,
    );
    const open = screen.getByRole("link", { name: /Deleted monitor: incident open since/ });
    expect(open).toHaveAttribute("href", "/incidents/m2%3Ax");
    expect(screen.getByRole("link", { name: /Test monitor: incident opened .* duration 5m/ })).toBeInTheDocument();
  });
});

describe("LatencyChart", () => {
  it("summarizes the series and discloses downsampling", () => {
    const series = buildLatencySeries(checks(1000), { intervalSeconds: 60, maxPoints: 100 });
    render(
      <LatencyChart
        series={series}
        from={Date.parse("2026-12-15T10:00:00Z")}
        to={Date.parse("2026-12-16T03:00:00Z")}
      />,
    );
    expect(screen.getByText(/1,000 checks from/)).toBeInTheDocument();
    expect(screen.getByText(/Downsampled for display: 1,000 checks/)).toBeInTheDocument();
  });

  it("offers keyboard-accessible incident markers and a data table", async () => {
    const onSelect = vi.fn();
    const series = buildLatencySeries(checks(5), { intervalSeconds: 60 });
    const from = Date.parse("2026-12-15T10:00:00Z");
    render(
      <LatencyChart
        series={series}
        from={from}
        to={from + 3600_000}
        incidents={[
          {
            incident: incidentFixture({ openedAt: "2026-12-15T10:01:00Z", resolvedAt: "2026-12-15T10:03:00Z" }),
            start: from + 60_000,
            end: from + 180_000,
            left: 0,
            width: 0,
            clippedStart: false,
            open: false,
          },
        ]}
        onIncidentSelect={onSelect}
      />,
    );
    await userEvent.click(screen.getByRole("button", { name: /Dec 15, 10:01 UTC/ }));
    expect(onSelect).toHaveBeenCalledWith(incidentFixture().id);
    await userEvent.click(screen.getByRole("button", { name: "Show data table" }));
    expect(screen.getByRole("table")).toBeInTheDocument();
    expect(screen.getAllByRole("row")).toHaveLength(6);
  });
});
