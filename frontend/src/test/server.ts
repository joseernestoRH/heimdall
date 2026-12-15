import { setupServer } from "msw/node";

export const server = setupServer();

export const API = "http://localhost/api/v1";

// jsdom has no origin for relative fetches; tests resolve them against
// http://localhost so MSW handlers can match.
export const testFetch: typeof fetch = (input, init) =>
  fetch(typeof input === "string" ? new URL(input, "http://localhost").toString() : input, init);
