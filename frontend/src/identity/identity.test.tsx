import { QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it } from "vitest";
import { queryKeys } from "@/api/queryKeys";
import { testQueryClient } from "@/test/render";
import { IdentityProvider, useIdentity } from "./identity";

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
          try {
            switchOwner(next);
          } catch {
            setError("rejected");
          }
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
      <IdentityProvider>
        <Probe next={next} />
      </IdentityProvider>
    </QueryClientProvider>,
  );
  return client;
}

describe("dev identity", () => {
  it("defaults to dev-owner and clears every cached query on switch", async () => {
    const client = testQueryClient();
    client.setQueryData(queryKeys.monitor("dev-owner", "m1"), { id: "m1" });
    renderProbe("dev-owner-b", client);
    expect(screen.getByTestId("owner")).toHaveTextContent("dev-owner");

    await userEvent.click(screen.getByRole("button", { name: "switch" }));

    expect(screen.getByTestId("owner")).toHaveTextContent("dev-owner-b");
    expect(screen.getByTestId("api-owner")).toHaveTextContent("dev-owner-b");
    expect(client.getQueryCache().getAll()).toHaveLength(0);
    expect(sessionStorage.getItem("heimdall.dev.owner")).toBe("dev-owner-b");
  });

  it("rejects malformed owner IDs", async () => {
    renderProbe("bad owner\nX-Injected: 1");
    await userEvent.click(screen.getByRole("button", { name: "switch" }));
    expect(screen.getByTestId("error")).toHaveTextContent("rejected");
    expect(screen.getByTestId("owner")).toHaveTextContent("dev-owner");
  });

  it("ignores a tampered stored identity", () => {
    sessionStorage.setItem("heimdall.dev.owner", "evil\r\nheader");
    renderProbe("x");
    expect(screen.getByTestId("owner")).toHaveTextContent("dev-owner");
  });
});
