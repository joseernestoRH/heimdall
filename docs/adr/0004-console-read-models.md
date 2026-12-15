# ADR-0004: Owner-scoped read models for the operations console

- **Status:** Accepted (T009)
- **Date:** 2026-12-15

## Context
The T009 console (#10) must show fleet health, per-monitor statistics and incidents quickly, from real data only, with owner isolation and without one request per table row. Before T009, incidents could only be read by monitor (partition `monitorId`), and the only aggregate was the per-monitor summary from T007. The console must not fabricate or silently extrapolate statistics, and production authentication is still out of scope until T010.

## Decision
1. **Owner-indexed incidents.** The incidents table gains two sparse GSIs, both sorted by `incidentSk = {openedAt}#{incidentId}`: `ownerOpenedAt-index` (hash `ownerId`, on every history row) and `ownerOpen-index` (hash `openOwnerId`, set only while the incident is open). Writes stay transactional in the T008 path; reads go through a separate `IncidentReader` port (lightweight CQRS, not a new service). New routes: `GET /api/v1/incidents`, `/incidents/{id}`, `/monitors/{id}/incidents?window=`.
2. **Bounded overview aggregate.** `GET /api/v1/overview?window&limit&cursor` returns one page of the owner's monitors (max 100) with status, window summary, newest 30 window checks and open incident per row. Each row runs under small per-monitor read budgets (status 5 pages/500 records; window 25 pages/2,500 records/2,000 samples) with 8 workers and a 5 s request deadline. Rows that hit a budget are flagged `truncated` with their actual coverage; rows not reached before the deadline are `unknown` with `truncatedReason=deadline` and no samples. Fleet uptime is pooled healthy/eligible over what each row actually read; percentiles are never combined across monitors.
3. **Client-side latency series.** The latency chart pages the existing `/checks` endpoint (100 per page, newest first) inside a fixed `[now − window, now]` range, capped at 15 pages on the overview and 20 on monitor detail. The unread older part is drawn as "Not loaded", and display downsampling (min/max per bucket, at most 480 points) is disclosed beside the chart. Server-computed uptime and percentiles come from the summary endpoints, never from the chart's sample.
4. **Next.js App Router console with a thin proxy.** The UI is a Next.js App Router app: Server Components for the shell/layout, Client Components for charts, forms, theme and TanStack Query. `app/api/v1/[...path]` is a same-origin proxy to the Go API (no business logic). Development identity is an httpOnly cookie set by a server action; the proxy injects `X-Heimdall-Owner-Id` and ignores any client-supplied owner header. Production builds render a blocked screen, the proxy returns 401, and `scripts/check-bundle.mjs` fails CI if the header, dev owner or secret-like strings appear in the client assets under `.next/static`. Every TanStack Query key includes the owner; switching identity cancels and clears the cache. T010 must host Next.js on a Node-compatible runtime (e.g. OCI/ECS), not assume a static export.

## Consequences
- Incident lists are owner-scoped `Query` calls with opaque, owner- and filter-bound cursors; index reads are eventually consistent, so a just-opened incident can appear a moment later. Incidents written before T009 have no owner attributes and are absent from owner lists until rewritten.
- The overview costs O(monitors in page) bounded reads per request and can be partial; the UI must and does show truncation, coverage and scope.
- Latency charts for long windows on short intervals are a sample of the newest checks, labeled as such. A server-side bucketed series endpoint is the documented follow-up if this becomes limiting.
- No production exposure: authentication, authorization and tenant isolation beyond the dev owner header belong to T010.

## Revisit
Add a pre-aggregated series or rollup table, or shard the owner indexes, only with measured latency/cost data and a new ADR.
