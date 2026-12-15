import { expect, type APIRequestContext, type Page } from "@playwright/test";

// Synthetic fixture identities served by HEIMDALL_DEV_FIXTURES=mixed.
export const API = "http://127.0.0.1:18080/api/v1";
export const PRIMARY_OWNER = "dev-owner";
export const SECONDARY_OWNER = "dev-owner-b";
const OWNER_HEADER = "X-Heimdall-Owner-Id";

export interface ApiMonitor {
  id: string;
  name: string;
  version: number;
}

/** Direct API access as a dev owner, for arranging state outside the UI. */
export function apiAs(request: APIRequestContext, owner: string) {
  const headers = { [OWNER_HEADER]: owner };
  return {
    async create(data: Record<string, unknown>): Promise<ApiMonitor> {
      const res = await request.post(`${API}/monitors`, { headers, data });
      expect(res.status()).toBe(201);
      return (await res.json()) as ApiMonitor;
    },
    async patch(id: string, version: number, data: Record<string, unknown>): Promise<ApiMonitor> {
      const res = await request.patch(`${API}/monitors/${id}`, { headers: { ...headers, "If-Match": String(version) }, data });
      expect(res.status()).toBe(200);
      return (await res.json()) as ApiMonitor;
    },
    async remove(id: string, version: number) {
      await request.delete(`${API}/monitors/${id}`, { headers: { ...headers, "If-Match": String(version) } });
    },
  };
}

export async function setTheme(page: Page, theme: "light" | "dark") {
  await page.addInitScript((t) => localStorage.setItem("heimdall.theme", t), theme);
}

/** Waits until loaded content replaces skeletons and fonts are ready. */
export async function settle(page: Page) {
  await page.waitForLoadState("networkidle");
  await expect(page.locator('[aria-busy="true"]')).toHaveCount(0);
  await page.evaluate(() => document.fonts.ready);
}

export async function expectNoHorizontalOverflow(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(0);
}
