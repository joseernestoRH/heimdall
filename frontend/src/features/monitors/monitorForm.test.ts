import { describe, expect, it } from "vitest";
import { mergeEdits, toCreateInput, type MonitorFormValues } from "./monitorForm";

const base: MonitorFormValues = {
  name: "API",
  execution: "public_http",
  probeType: "http",
  url: "https://a.test.invalid",
  agentId: "",
  alias: "",
  intervalSeconds: 60,
  timeoutSeconds: 10,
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
    });
  });
});
