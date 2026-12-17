import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";
import { API, server, testFetch } from "@/test/server";
import { createApiClient } from "./client";
import { ApiRequestError } from "./errors";
import { monitorFixture } from "@/test/fixtures";

const api = createApiClient("owner-a", testFetch);

async function failure(p: Promise<unknown>) {
  try {
    await p;
  } catch (err) {
    expect(err).toBeInstanceOf(ApiRequestError);
    return (err as ApiRequestError).error;
  }
  throw new Error("expected rejection");
}

describe("api client", () => {
  it("sends the dev owner header and validates the response", async () => {
    let owner: string | null = null;
    server.use(
      http.get(`${API}/monitors/m1`, ({ request }) => {
        owner = request.headers.get("X-Heimdall-Owner-Id");
        return HttpResponse.json(monitorFixture({ id: "m1" }));
      }),
    );
    const monitor = await api.getMonitor("m1");
    expect(owner).toBe("owner-a");
    expect(monitor.id).toBe("m1");
  });

  it("sends If-Match with the monitor version on updates", async () => {
    let ifMatch: string | null = null;
    server.use(
      http.patch(`${API}/monitors/m1`, ({ request }) => {
        ifMatch = request.headers.get("If-Match");
        return HttpResponse.json(monitorFixture({ id: "m1", version: 4, enabled: false }));
      }),
    );
    await api.patchMonitor("m1", 3, { enabled: false });
    expect(ifMatch).toBe("3");
  });

  it("maps a 409 to a conflict error", async () => {
    server.use(
      http.patch(`${API}/monitors/m1`, () =>
        HttpResponse.json({ error: { code: "conflict", message: "monitor version mismatch" } }, { status: 409 }),
      ),
    );
    const err = await failure(api.patchMonitor("m1", 1, { name: "x" }));
    expect(err.kind).toBe("conflict");
  });

  it("keeps field details on validation errors", async () => {
    server.use(
      http.post(`${API}/monitors`, () =>
        HttpResponse.json(
          {
            error: {
              code: "validation_failed",
              message: "invalid monitor",
              details: [{ field: "url", message: "destination is not allowed" }],
            },
          },
          { status: 400 },
        ),
      ),
    );
    const err = await failure(api.createMonitor({ name: "a", url: "http://x", intervalSeconds: 60, timeoutSeconds: 5 }));
    expect(err).toMatchObject({ kind: "validation", fields: [{ field: "url", message: "destination is not allowed" }] });
  });

  it("never surfaces raw 5xx bodies", async () => {
    server.use(
      http.get(`${API}/monitors/m1`, () =>
        HttpResponse.json({ error: { code: "internal", message: "dynamodb: secret-arn exploded" } }, { status: 500 }),
      ),
    );
    const err = await failure(api.getMonitor("m1"));
    expect(err.kind).toBe("server");
    expect(err.message).not.toContain("secret");
  });

  it("reports contract drift as a contract error", async () => {
    server.use(http.get(`${API}/monitors/m1`, () => HttpResponse.json({ id: "m1" })));
    const err = await failure(api.getMonitor("m1"));
    expect(err.kind).toBe("contract");
  });

  it("reports network failures", async () => {
    server.use(http.get(`${API}/monitors/m1`, () => HttpResponse.error()));
    const err = await failure(api.getMonitor("m1"));
    expect(err.kind).toBe("network");
  });

  it("propagates caller cancellation", async () => {
    server.use(http.get(`${API}/monitors/m1`, () => new Promise<never>(() => undefined)));
    const controller = new AbortController();
    const pending = api.getMonitor("m1", controller.signal);
    controller.abort();
    await expect(pending).rejects.toSatisfy((err: unknown) => !(err instanceof ApiRequestError));
  });

  it("encodes incident IDs that contain colons", async () => {
    let path = "";
    server.use(
      http.get(`${API}/incidents/:id`, ({ request }) => {
        path = new URL(request.url).pathname;
        return HttpResponse.json({ error: { code: "not_found", message: "incident not found" } }, { status: 404 });
      }),
    );
    const err = await failure(api.getIncident("m1:2026-12-15T10:00:00.000000000Z"));
    expect(err.kind).toBe("not_found");
    expect(path).toBe("/api/v1/incidents/m1%3A2026-12-15T10%3A00%3A00.000000000Z");
  });

  it("lists and enrolls agents without caching enrollment material", async () => {
    let enrollBody: unknown = null;
    server.use(
      http.get(`${API}/agents`, () =>
        HttpResponse.json({
          items: [
            {
              id: "agent-1",
              ownerId: "owner-a",
              name: "Edge",
              status: "pending_enrollment",
              capacity: 4,
              pending: 0,
              assignedMonitors: 0,
            },
          ],
          nextCursor: "",
        }),
      ),
      http.post(`${API}/agents/agent-1/enrollments`, async ({ request }) => {
        enrollBody = await request.json();
        return HttpResponse.json(
          { token: "one-time-token", expiresAt: "2026-12-16T12:10:00Z" },
          { status: 201 },
        );
      }),
    );
    const page = await api.listAgents();
    expect(page.items).toHaveLength(1);
    const enrollment = await api.createEnrollment("agent-1");
    expect(enrollBody).toEqual({});
    expect(enrollment.token).toBe("one-time-token");
  });

  it("rejects agent payloads for a different owner", async () => {
    server.use(
      http.get(`${API}/agents/agent-1`, () =>
        HttpResponse.json({
          id: "agent-1",
          ownerId: "owner-b",
          name: "Edge",
          status: "online",
          capacity: 4,
          pending: 0,
          assignedMonitors: 0,
        }),
      ),
    );
    const err = await failure(api.getAgent("agent-1"));
    expect(err.kind).toBe("contract");
  });
});
