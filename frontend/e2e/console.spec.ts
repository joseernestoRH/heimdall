import { expect, test, type Page } from "@playwright/test";
import { apiAs, expectNoHorizontalOverflow, PRIMARY_OWNER, SECONDARY_OWNER, settle } from "./support";

// Runs against the local fixture stack from playwright.config.ts. Tests that
// mutate data create and clean up their own monitors; fixture monitors are
// only read. Mocked responses are marked "MOCKED" in the test name.

function desktopTable(page: Page) {
  return page.getByRole("table").first();
}

test.describe("overview", () => {
  test("identifies unhealthy services and opens filtered views", async ({ page }) => {
    await page.goto("/?window=24h");
    await settle(page);

    await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
    await expect(page.getByText(/Other tenant API/)).toHaveCount(0);

    await page.getByRole("link", { name: /^Unhealthy: 1\./ }).click();
    await expect(page).toHaveURL(/\/monitors\?.*status=unhealthy/);
    await expect(page).toHaveURL(/window=24h/);
    const table = desktopTable(page);
    await expect(table.getByRole("link", { name: "Fixture: Reporting API", exact: true })).toBeVisible();
    await expect(table.getByRole("link", { name: "Fixture: Payments API" })).toHaveCount(0);

    await page.goto("/?window=24h");
    await page.getByRole("link", { name: /^Open incidents: 1\./ }).click();
    await expect(page).toHaveURL(/\/incidents\?.*status=open/);
    await expect(desktopTable(page).getByText("Still open")).toBeVisible();
  });

  test("correlates an open incident from overview to detail and back to its monitor", async ({ page }) => {
    await page.goto("/?window=24h");
    await settle(page);
    await page.getByRole("link", { name: /Open incident on Fixture: Reporting API/ }).first().click();
    await expect(page).toHaveURL(/\/incidents\/fx-reporting/);
    await expect(page.getByRole("heading", { name: /Incident on Fixture: Reporting API/ })).toBeVisible();
    await expect(page.getByText("Notification deliveries")).toBeVisible();
    await expect(page.locator("main")).not.toContainText(/https?:\/\//);

    await page.locator("main").getByRole("link", { name: "Fixture: Reporting API", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Fixture: Reporting API", level: 1 })).toBeVisible();
    await settle(page);
    await page.getByRole("button", { name: /· open/ }).click();
    await expect(page).toHaveURL(/\/incidents\/fx-reporting/);
  });

  test("window change refetches every panel with the new range", async ({ page }) => {
    await page.goto("/?window=24h");
    await settle(page);
    const overview = page.waitForResponse((r) => r.url().includes("/api/v1/overview") && r.url().includes("window=7d"));
    const series = page.waitForResponse((r) => {
      const u = new URL(r.url());
      const from = u.searchParams.get("from");
      const to = u.searchParams.get("to");
      return u.pathname.endsWith("/checks") && from !== null && to !== null && Date.parse(to) - Date.parse(from) === 7 * 86_400_000;
    });
    await page.getByRole("radio", { name: "Last 7 days" }).click();
    expect((await overview).ok()).toBe(true);
    expect((await series).ok()).toBe(true);
    await expect(page.getByText(/Last 7 days/).first()).toBeVisible();
  });
});

test.describe("monitor lifecycle", () => {
  test("creates, edits, pauses, resumes and deletes a monitor", async ({ page }) => {
    await page.goto("/monitors");
    await settle(page);
    await page.getByRole("button", { name: "New monitor" }).click();
    const dialog = page.getByRole("dialog", { name: "New monitor" });
    await dialog.getByLabel("Name").fill("E2E Synthetic API");
    await dialog.getByRole("textbox", { name: "URL" }).fill("https://e2e.fixture.invalid/health");
    await dialog.getByRole("button", { name: "Create monitor" }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByText(/Created E2E Synthetic API/)).toBeVisible();

    await desktopTable(page).getByRole("link", { name: "E2E Synthetic API" }).click();
    await expect(page.getByRole("heading", { name: "E2E Synthetic API", level: 1 })).toBeVisible();
    await expect(page.getByText(/Pending: no eligible check exists/)).toBeVisible();

    await page.getByRole("button", { name: "Edit" }).click();
    const edit = page.getByRole("dialog", { name: "Edit E2E Synthetic API" });
    await edit.getByLabel("Name").fill("E2E Synthetic API v2");
    await edit.getByRole("button", { name: "Save changes" }).click();
    await expect(edit).toBeHidden();
    await expect(page.getByRole("heading", { name: "E2E Synthetic API v2", level: 1 })).toBeVisible();
    await expect(page.getByText(/version 2/)).toBeVisible();

    await page.getByRole("button", { name: "Pause" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Pause monitor" }).click();
    await expect(page.getByText(/Paused: no checks are scheduled/)).toBeVisible();

    await page.getByRole("button", { name: "Resume" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Resume monitor" }).click();
    await expect(page.getByText(/Pending: no eligible check exists/)).toBeVisible();

    await page.getByRole("button", { name: "Delete" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete monitor" }).click();
    await expect(page).toHaveURL(/\/monitors(\?|$)/);
    await settle(page);
    await expect(page.getByText("E2E Synthetic API v2")).toHaveCount(0);
  });

  test("shows actionable validation errors before and after the server", async ({ page }) => {
    await page.goto("/monitors?create=1");
    const dialog = page.getByRole("dialog", { name: "New monitor" });
    await dialog.getByLabel("Name").fill("Bad input");
    await dialog.getByRole("textbox", { name: "URL" }).fill("ftp://bad.fixture.invalid");
    await dialog.getByLabel("Interval (seconds)").fill("10");
    await dialog.getByRole("button", { name: "Create monitor" }).click();
    await expect(dialog.getByText(/http/i).first()).toBeVisible();
    await expect(dialog.getByText(/30/).first()).toBeVisible();
  });

  test("MOCKED server validation maps to the field without internals", async ({ page }) => {
    await page.route("**/api/v1/monitors", (route) =>
      route.request().method() === "POST"
        ? route.fulfill({
            status: 400,
            json: { error: { code: "validation_failed", message: "invalid monitor", details: [{ field: "url", message: "must not target a private address" }] } },
          })
        : route.fallback(),
    );
    await page.goto("/monitors?create=1");
    const dialog = page.getByRole("dialog", { name: "New monitor" });
    await dialog.getByLabel("Name").fill("Private target");
    await dialog.getByRole("textbox", { name: "URL" }).fill("https://internal.fixture.invalid/health");
    await dialog.getByRole("button", { name: "Create monitor" }).click();
    await expect(dialog.getByText("must not target a private address")).toBeVisible();
  });

  test("a concurrent edit (409) leads to an explicit review", async ({ page, request }) => {
    const api = apiAs(request, PRIMARY_OWNER);
    const created = await api.create({ name: "E2E Conflict API", url: "https://conflict.fixture.invalid/health", intervalSeconds: 60, timeoutSeconds: 10 });
    try {
      await page.goto(`/monitors/${created.id}`);
      await page.getByRole("button", { name: "Edit" }).click();
      const dialog = page.getByRole("dialog", { name: "Edit E2E Conflict API" });
      await dialog.getByLabel("Name").fill("E2E Conflict API (mine)");

      const theirs = await api.patch(created.id, created.version, { timeoutSeconds: 20 });
      await dialog.getByRole("button", { name: "Save changes" }).click();

      await expect(dialog.getByText(/changed/i).first()).toBeVisible();
      await dialog.getByRole("button", { name: `Apply my edits to v${theirs.version}` }).click();
      await expect(dialog).toBeHidden();
      await expect(page.getByRole("heading", { name: "E2E Conflict API (mine)", level: 1 })).toBeVisible();
      await expect(page.getByText(/timeout 20s/)).toBeVisible();
    } finally {
      const latest = await request.get(`http://127.0.0.1:18080/api/v1/monitors/${created.id}`, { headers: { "X-Heimdall-Owner-Id": PRIMARY_OWNER } });
      if (latest.ok()) await api.remove(created.id, ((await latest.json()) as { version: number }).version);
    }
  });
});

test.describe("history", () => {
  test("pages checks inside a fixed UTC range and restarts on window change", async ({ page }) => {
    await page.goto("/monitors/fx-reporting?window=24h");
    await settle(page);
    const range = page.getByTestId("checks-range");
    await expect(range).toContainText("page 1");
    const first = (await range.textContent()) ?? "";
    const fixed = first.replace(/ · page \d+$/, "");

    await page.getByRole("button", { name: "Older" }).click();
    await expect(range).toContainText("page 2");
    expect((await range.textContent())?.replace(/ · page \d+$/, "")).toBe(fixed);

    await page.getByRole("radio", { name: "Last 7 days" }).click();
    await expect(range).toContainText("page 1");
    expect((await range.textContent())?.replace(/ · page \d+$/, "")).not.toBe(fixed);
  });
});

test.describe("errors", () => {
  test("MOCKED API failure shows an actionable state without raw server detail", async ({ page }) => {
    await page.route("**/api/v1/overview**", (route) =>
      route.fulfill({ status: 500, json: { error: { code: "internal", message: "dynamodb: arn:aws:dynamodb:secret-table failure" } } }),
    );
    await page.goto("/");
    await expect(page.getByRole("button", { name: /Retry/ }).first()).toBeVisible();
    await expect(page.locator("body")).not.toContainText("arn:aws");
  });

  test("unknown monitor and incident ids show not-found", async ({ page }) => {
    await page.goto("/monitors/does-not-exist");
    await expect(page.getByText("Monitor not found")).toBeVisible();
    await page.goto("/incidents/does-not-exist");
    await expect(page.getByText("Incident not found")).toBeVisible();
  });
});

test.describe("identity", () => {
  test("switching dev identity shows only that owner's data", async ({ page }) => {
    await page.goto("/settings");
    const ownerInput = page.getByLabel("Owner ID");
    await ownerInput.click();
    await ownerInput.fill("");
    await ownerInput.pressSequentially(SECONDARY_OWNER, { delay: 15 });
    await expect(ownerInput).toHaveValue(SECONDARY_OWNER);
    // Switch blocks nav (pointer-events-none) until the httpOnly cookie and
    // React owner commit; assert chrome first so CI load cannot click Monitors
    // on a stale owner (Expected-Owner lag → 409 + primary-owner monitors).
    await page.getByRole("button", { name: "Switch identity" }).click();
    await expect(page.locator("#owner-id-help .font-mono")).toHaveText(SECONDARY_OWNER, { timeout: 30_000 });
    await expect(page.getByRole("link", { name: /Development identity dev-owner-b/ })).toBeVisible();
    await page.getByRole("navigation", { name: "Primary" }).getByRole("link", { name: "Monitors" }).click();
    await expect(page.getByRole("link", { name: /Development identity dev-owner-b/ })).toBeVisible();
    await settle(page);
    const table = desktopTable(page);
    await expect(table.getByRole("link", { name: "Fixture: Other tenant API", exact: true })).toBeVisible();
    await expect(table.getByRole("link", { name: /Payments API|Reporting API/ })).toHaveCount(0);

    await page.goto("/monitors/fx-reporting");
    await expect(page.getByText("Monitor not found")).toBeVisible();
  });
});

test.describe("keyboard", () => {
  test("skip link, KPI navigation and the check timeline work without a mouse", async ({ page }) => {
    await page.goto("/?window=24h");
    await settle(page);
    const skip = page.getByRole("link", { name: "Skip to content" });
    // Reach the skip link by Tab from a known starting point (Next may autofocus).
    await page.evaluate(() => document.body.focus());
    for (let i = 0; i < 8; i++) {
      await page.keyboard.press("Tab");
      if (await skip.evaluate((el) => el === document.activeElement)) break;
    }
    await expect(skip).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.locator("main")).toBeFocused();

    await page.getByRole("link", { name: /^Unhealthy: 1\./ }).focus();
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/status=unhealthy/);

    await page.goto("/monitors/fx-reporting?window=24h");
    await settle(page);
    const timeline = page.getByRole("group", { name: /check outcomes in the window/ });
    await timeline.focus();
    await page.keyboard.press("ArrowLeft");
    await expect(timeline.locator("xpath=following-sibling::p[@aria-live]")).toContainText(/UTC/);
  });
});

test.describe("mobile 390px", () => {
  test.use({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true });

  test("navigates via the drawer and never scrolls horizontally", async ({ page }) => {
    for (const path of ["/?window=24h", "/monitors", "/monitors/fx-reporting?window=24h", "/incidents?window=7d"]) {
      await page.goto(path);
      await settle(page);
      await expectNoHorizontalOverflow(page);
    }
    await page.goto("/");
    await page.getByRole("button", { name: "Open navigation" }).click();
    await page.getByRole("dialog").getByRole("link", { name: "Incidents" }).click();
    await expect(page).toHaveURL(/\/incidents/);
    await expect(page.getByRole("list", { name: "Incidents" })).toBeVisible();
  });
});

test("browser requests do not send the owner header; the Next.js proxy injects it", async ({ page }) => {
  const seen: (string | null)[] = [];
  page.on("request", (r) => {
    if (!r.url().includes("/api/v1/")) return;
    // Only observe browser → Next same-origin calls (not the upstream Go hop).
    if (r.url().includes(":18080")) return;
    seen.push(r.headers()["x-heimdall-owner-id"] ?? null);
  });
  await page.goto("/");
  await settle(page);
  expect(seen.length).toBeGreaterThan(0);
  expect(seen.every((h) => h === null)).toBe(true);
});
