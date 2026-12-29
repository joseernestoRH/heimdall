import type { ApiErrorBody } from "./schemas";

export interface FieldError {
  field: string;
  message: string;
}

// Discriminated union of every failure the console can meet. Messages are
// written for operators and never echo request bodies, headers or URLs.
export type ApiError =
  | { kind: "validation"; status: 400; message: string; fields: FieldError[] }
  | { kind: "unauthorized"; status: 401; message: string }
  | { kind: "forbidden"; status: 403; message: string }
  | { kind: "not_found"; status: 404; message: string }
  | { kind: "conflict"; status: 409; message: string }
  | { kind: "too_broad"; status: 422; message: string }
  | { kind: "busy"; status: 429; message: string }
  | { kind: "server"; status: number; message: string }
  | { kind: "network"; message: string }
  | { kind: "contract"; message: string }
  | { kind: "aborted"; message: string };

export class ApiRequestError extends Error {
  readonly error: ApiError;

  constructor(error: ApiError) {
    super(error.message);
    this.name = "ApiRequestError";
    this.error = error;
  }
}

export function fromResponse(status: number, body: ApiErrorBody | null): ApiError {
  const message = body?.error.message;
  switch (status) {
    case 400:
      return {
        kind: "validation",
        status,
        message: message ?? "The request was rejected as invalid.",
        fields: body?.error.details ?? [],
      };
    case 401:
      return { kind: "unauthorized", status, message: message ?? "Missing or invalid identity." };
    case 403:
      return { kind: "forbidden", status, message: message ?? "You do not have permission for this action." };
    case 404:
      return { kind: "not_found", status, message: message ?? "Not found." };
    case 409:
      return {
        kind: "conflict",
        status,
        message: message ?? "The resource changed since it was loaded.",
      };
    default:
      if (status === 422 && body?.error.code === "query_too_broad") {
        return { kind: "too_broad", status, message: "The query covers too much data." };
      }
      if (status === 429 && body?.error.code === "rate_limited") {
        return { kind: "busy", status, message: "Too many requests." };
      }
      return {
        kind: "server",
        status,
        message: status >= 500 ? "The Heimdall API failed to process the request." : `Unexpected response (HTTP ${status}).`,
      };
  }
}

export function asApiError(err: unknown): ApiError {
  if (err instanceof ApiRequestError) return err.error;
  if (err instanceof DOMException && err.name === "AbortError") {
    return { kind: "aborted", message: "The request was cancelled." };
  }
  return { kind: "network", message: "Could not reach the Heimdall API." };
}

export interface ErrorAdvice {
  title: string;
  detail: string;
  retryable: boolean;
}

// Actionable, non-secret guidance for each error class.
export function adviceFor(error: ApiError): ErrorAdvice {
  switch (error.kind) {
    case "validation":
      return { title: "Request rejected", detail: error.message, retryable: false };
    case "unauthorized":
      return {
        title: "Not signed in",
        detail: "The API did not accept the current identity. Check the development identity in Settings.",
        retryable: false,
      };
    case "forbidden":
      return {
        title: "Not allowed",
        detail: error.message,
        retryable: false,
      };
    case "not_found":
      return {
        title: "Not found",
        detail: "It does not exist or belongs to another owner.",
        retryable: false,
      };
    case "conflict":
      return {
        title: "Changed elsewhere",
        detail: "Someone else updated this monitor. Review the latest version before saving again.",
        retryable: true,
      };
    case "too_broad":
      return {
        title: "Query too broad",
        detail: "This selection holds too much data to compute. Choose a shorter window or a single endpoint.",
        retryable: false,
      };
    case "busy":
      return {
        title: "Too many requests",
        detail: "The API is limiting queries for this owner. Wait a moment, then retry.",
        retryable: true,
      };
    case "server":
      return {
        title: "Heimdall API error",
        detail: `${error.message} Try again; if it persists, check the backend logs.`,
        retryable: true,
      };
    case "network":
      return {
        title: "API unreachable",
        detail: "Could not reach the Heimdall API. Check that the backend is running, then retry.",
        retryable: true,
      };
    case "contract":
      return {
        title: "Unexpected response",
        detail: "The API returned data in an unexpected format. The console and backend versions may differ.",
        retryable: true,
      };
    case "aborted":
      return { title: "Cancelled", detail: error.message, retryable: true };
  }
}
