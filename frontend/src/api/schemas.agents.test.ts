import { describe, expect, it } from "vitest";
import {
  agentSchema,
  checkSchema,
  enrollmentSchema,
  failureReasonSchema,
  isPrivateMonitor,
  monitorDestination,
  monitorSchema,
} from "./schemas";

describe("private agent contracts", () => {
  it("parses agents and one-shot enrollments", () => {
    expect(
      agentSchema.parse({
        id: "a1",
        ownerId: "owner-a",
        name: "edge",
        status: "pending_enrollment",
        capacity: 4,
        pending: 0,
        assignedMonitors: 0,
      }).status,
    ).toBe("pending_enrollment");
    expect(
      enrollmentSchema.parse({
        token: "enroll-secret",
        expiresAt: "2026-12-16T12:10:00Z",
      }).token,
    ).toBe("enroll-secret");
  });

  it("accepts private monitors without a URL and rejects public monitors without one", () => {
    const privateMonitor = monitorSchema.parse({
      id: "m1",
      ownerId: "owner-a",
      name: "Private",
      intervalSeconds: 60,
      timeoutSeconds: 5,
      enabled: true,
      version: 1,
      createdAt: "2026-12-16T12:00:00Z",
      updatedAt: "2026-12-16T12:00:00Z",
      execution: "private_agent",
      agentId: "agent-1",
      alias: "payment_local",
    });
    expect(isPrivateMonitor(privateMonitor)).toBe(true);
    expect(monitorDestination(privateMonitor)).toContain("payment_local");

    expect(
      monitorSchema.safeParse({
        id: "m2",
        ownerId: "owner-a",
        name: "Public",
        intervalSeconds: 60,
        timeoutSeconds: 5,
        enabled: true,
        version: 1,
        createdAt: "2026-12-16T12:00:00Z",
        updatedAt: "2026-12-16T12:00:00Z",
      }).success,
    ).toBe(false);
  });

  it("accepts unknown check outcomes with agent reasons", () => {
    for (const reason of [
      "agent_offline",
      "lease_expired",
      "agent_unavailable",
      "destination_denied",
      "agent_revoked",
    ] as const) {
      expect(failureReasonSchema.parse(reason)).toBe(reason);
      expect(
        checkSchema.parse({
          id: "c1",
          monitorId: "m1",
          scheduledAt: "2026-12-16T12:00:00Z",
          checkedAt: "2026-12-16T12:00:01Z",
          outcome: "unknown",
          statusCode: null,
          durationMs: 0,
          failureReason: reason,
        }).outcome,
      ).toBe("unknown");
    }
  });
});
