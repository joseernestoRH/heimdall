import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { queryKeys } from "@/api/queryKeys";
import { testQueryClient } from "@/test/render";
import { IdentityProvider, useIdentity } from "./identity";

const switchDevOwner = vi.fn(async (raw: string) => {
  if (!/^[A-Za-z0-9._-]{1,64}$/.test(raw.trim())) {
    return { ok: false as const, message: "invalid" };
  }
  return { ok: true as const, ownerId: raw.trim() };
});

vi.mock("./actions", () => ({
  switchDevOwner: (raw: string) => switchDevOwner(raw),
  readDevOwner: async () => "dev-owner",
}));

function Probe({ next }: { next: string }) {
  const { ownerId, api, switchOwner } = useIdentity();
  const [error, setError] = useState("");
  return (
    <div>
      <span data-testid="owner">{ownerId}</span>
      <span data-testid="api-owner">{api.ownerId}</span>
      <span data-testid="error">{error}</span>
      <button
        onClick={() => {
          void switchOwner(next).catch(() => setError("rejected"));
        }}
      >
        switch
      </button>
    </div>
  );
}

function renderProbe(next: string, client = testQueryClient()) {
  render(
    <QueryClientProvider client={client}>
      <IdentityProvider initialOwnerId="dev-owner">
        <Probe next={next} />
      </IdentityProvider>
    </QueryClientProvider>,
  );
  return client;
}

describe("dev identity", () => {
  beforeEach(() => {
    switchDevOwner.mockClear();
  });

  it("defaults to the server-provided owner and clears every cached query on switch", async () => {
    const client = testQueryClient();
    client.setQueryData(queryKeys.monitor("dev-owner", "m1"), { id: "m1" });
    let clearedBeforeCookie = false;
    switchDevOwner.mockImplementationOnce(async (raw: string) => {
      clearedBeforeCookie = client.getQueryCache().getAll().length === 0;
      return { ok: true as const, ownerId: raw.trim() };
    });
    renderProbe("dev-owner-b", client);
    expect(screen.getByTestId("owner")).toHaveTextContent("dev-owner");

    await userEvent.click(screen.getByRole("button", { name: "switch" }));

    await waitFor(() => expect(screen.getByTestId("owner")).toHaveTextContent("dev-owner-b"));
    expect(screen.getByTestId("api-owner")).toHaveTextContent("dev-owner-b");
    expect(client.getQueryCache().getAll()).toHaveLength(0);
    expect(clearedBeforeCookie).toBe(true);
    expect(switchDevOwner).toHaveBeenCalledWith("dev-owner-b");
  });

  it("rejects malformed owner IDs before calling the server", async () => {
    renderProbe("bad owner\nX-Injected: 1");
    await userEvent.click(screen.getByRole("button", { name: "switch" }));
    await waitFor(() => expect(screen.getByTestId("error")).toHaveTextContent("rejected"));
    expect(screen.getByTestId("owner")).toHaveTextContent("dev-owner");
    expect(switchDevOwner).not.toHaveBeenCalled();
  });
});
