import { describe, expect, it } from "vitest";
import { mergeEdits, toCreateInput, toPatchInput, type MonitorFormValues } from "./monitorForm";

const base: MonitorFormValues = {
  name: "API",
  execution: "public_http",
  probeType: "http",
  url: "https://a.test.invalid",
  agentId: "",
  alias: "",
  intervalSeconds: 60,
  timeoutSeconds: 10,
  extraAgentId: "",
  extraAgentAlias: "",
  includePublic: false,
  tcpHost: "",
  tcpPort: 443,
  dnsName: "",
  dnsQType: "A",
  tlsHost: "",
  tlsPort: 443,
  tlsWarnDays: 30,
  assertExpectStatus: 200,
  assertJsonPath: "",
  assertJsonEquals: "",
  stepsJson: "[]",
};

describe("mergeEdits", () => {
  it("keeps concurrent server changes to fields this user did not edit", () => {
    const mine = { ...base, name: "API (mine)" };
    const server = { ...base, timeoutSeconds: 20 };
    expect(mergeEdits(base, mine, server)).toEqual({ ...base, name: "API (mine)", timeoutSeconds: 20 });
  });

  it("prefers this user's value when both sides edited the same field", () => {
    const mine = { ...base, intervalSeconds: 120 };
    const server = { ...base, intervalSeconds: 300 };
    expect(mergeEdits(base, mine, server).intervalSeconds).toBe(120);
  });
});

describe("toCreateInput", () => {
  it("omits URL for private agent monitors", () => {
    expect(
      toCreateInput({
        ...base,
        execution: "private_agent",
        url: "https://should-not-send.test.invalid",
        agentId: "agent-1",
        alias: "payment_local",
      }),
    ).toEqual({
      name: "API",
      intervalSeconds: 60,
      timeoutSeconds: 10,
      execution: "private_agent",
      agentId: "agent-1",
      alias: "payment_local",
    });
  });

  it("includes probeType for public creates", () => {
    expect(toCreateInput({ ...base, probeType: "tcp" })).toMatchObject({
      url: "https://a.test.invalid",
      probeType: "tcp",
      probe: { type: "tcp" },
    });
  });

  it("omits default http probeType so legacy create bodies stay stable", () => {
    expect(toCreateInput(base)).toEqual({
      name: "API",
      intervalSeconds: 60,
      timeoutSeconds: 10,
      url: "https://a.test.invalid",
    });
  });
});

describe("toPatchInput", () => {
  it("sends the typed probe so a public monitor can change type", () => {
    expect(
      toPatchInput({ ...base, probeType: "http_assert", assertJsonPath: "status", assertJsonEquals: "up" }, {
        includeBinding: true,
        includeName: true,
      }),
    ).toMatchObject({
      probeType: "http_assert",
      probe: { type: "http_assert" },
      locations: [{ type: "public" }],
    });
  });
});
