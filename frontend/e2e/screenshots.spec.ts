import path from "node:path";
import { test, type Page } from "@playwright/test";
import { setTheme, settle } from "./support";

// Curated visual evidence for the running console (T009 AC-17/AC-20). Data
// comes from the synthetic dev fixtures; the one MOCKED capture is named so.
const OUT = path.resolve(import.meta.dirname, "../../docs/screenshots/t009");

const DESKTOP = { width: 1440, height: 900 };
const MOBILE = { width: 390, height: 844 };

interface Shot {
  name: string;
  path: string;
  theme: "light" | "dark";
  viewport: { width: number; height: number };
  fullPage?: boolean;
  prepare?: (page: Page) => Promise<void>;
}

const SHOTS: Shot[] = [
  { name: "overview-desktop-dark", path: "/?window=24h", theme: "dark", viewport: DESKTOP, fullPage: true },
  { name: "overview-desktop-light", path: "/?window=24h", theme: "light", viewport: DESKTOP, fullPage: true },
  { name: "overview-mobile-dark", path: "/?window=24h", theme: "dark", viewport: MOBILE, fullPage: true },
  { name: "overview-mobile-light", path: "/?window=24h", theme: "light", viewport: MOBILE, fullPage: true },
  { name: "monitors-unhealthy-filter-desktop-light", path: "/monitors?window=24h&status=unhealthy", theme: "light", viewport: DESKTOP },
  { name: "monitor-detail-desktop-dark", path: "/monitors/fx-reporting?window=24h", theme: "dark", viewport: DESKTOP, fullPage: true },
  { name: "monitor-detail-mobile-light", path: "/monitors/fx-reporting?window=24h", theme: "light", viewport: MOBILE, fullPage: true },
  { name: "monitor-unknown-desktop-light", path: "/monitors/fx-notifications?window=24h", theme: "light", viewport: DESKTOP },
  { name: "incidents-desktop-light", path: "/incidents?window=7d", theme: "light", viewport: DESKTOP },
  {
    name: "incident-detail-desktop-dark",
    path: "/incidents?window=24h&status=open",
    theme: "dark",
    viewport: DESKTOP,
    prepare: async (page) => {
      await page.getByRole("table").getByRole("link", { name: /Details for incident/ }).first().click();
      await page.getByRole("heading", { name: /Incident on/ }).waitFor();
    },
  },
  {
    name: "error-state-mocked-desktop-dark",
    path: "/?window=24h",
    theme: "dark",
    viewport: DESKTOP,
    prepare: async (page) => {
      await page.getByRole("button", { name: /Retry/ }).first().waitFor();
    },
  },
];

for (const shot of SHOTS) {
  test(shot.name, async ({ page }) => {
    await page.setViewportSize(shot.viewport);
    await setTheme(page, shot.theme);
    if (shot.name.includes("mocked")) {
      await page.route("**/api/v1/overview**", (route) =>
        route.fulfill({ status: 503, json: { error: { code: "unavailable", message: "service unavailable" } } }),
      );
    }
    await page.goto(shot.path);
    await settle(page);
    await shot.prepare?.(page);
    await settle(page);
    await page.screenshot({ path: path.join(OUT, `${shot.name}.png`), fullPage: shot.fullPage ?? false, animations: "disabled" });
  });
}
