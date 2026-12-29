import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";

export const server = setupServer();

export const API = "http://localhost/api/v1";

/** Serves an infrastructure inventory and returns the queries it received. */
export function serveInfraList(answer: (query: URLSearchParams, owner: string | null) => object | Promise<object>) {
  const calls: URLSearchParams[] = [];
  server.use(
    http.get(`${API}/infra/resources`, async ({ request }) => {
      const query = new URL(request.url).searchParams;
      calls.push(query);
      return HttpResponse.json(await answer(query, request.headers.get("X-Heimdall-Owner-Id")));
    }),
  );
  return calls;
}

/** Serves infrastructure details and returns the queries it received. */
export function serveInfraDetail(answer: (id: string, query: URLSearchParams, owner: string | null) => object | Promise<object>) {
  const calls: URLSearchParams[] = [];
  server.use(
    http.get(`${API}/infra/resources/:id`, async ({ request, params }) => {
      const query = new URL(request.url).searchParams;
      calls.push(query);
      return HttpResponse.json(await answer(String(params.id), query, request.headers.get("X-Heimdall-Owner-Id")));
    }),
  );
  return calls;
}

// jsdom has no origin for relative fetches; tests resolve them against
// http://localhost so MSW handlers can match.
export const testFetch: typeof fetch = (input, init) =>
  fetch(typeof input === "string" ? new URL(input, "http://localhost").toString() : input, init);
