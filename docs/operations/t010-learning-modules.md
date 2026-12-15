# T010 learning modules (mandatory deliverable)

## A — OIDC / JWT / RBAC
**Pattern:** Auth Code + PKCE at Next.js; Go Resource Server validates JWT via JWKS; membership store maps `sub → (owner, role)`.  
**Alternatives:** Opaque introspection (revocation vs latency); Cognito-only (vendor lock).  
**Spring analogy:** `oauth2ResourceServer` + `@PreAuthorize`.  
**Code:** `backend/internal/adapters/outbound/authn`, `inbound/http/auth.go`.  
**Exercise:** `TestOIDC_WrongAudienceAndCrossTenant` — wrong `aud` → 401; non-member owner → 403; viewer POST → 403.

## B — Quotas / rate limits / audit / SSRF
**Pattern:** Per-owner monitor quota on create; in-process token bucket (per-replica); slog audit without secrets.  
**Alternatives:** Redis limiter (deferred).  
**Spring analogy:** filters + Bucket4j.  
**Code:** `usecases/create_monitor.go`, `http/ratelimit.go`, `outbound/audit`.  
**Exercise:** quota returns `ErrQuotaExceeded`; SSRF suite retained from T005.

## C — Migration / PITR / timeline completeness
**Pattern:** CLI dry-run + resume cursor + deadline; skip resolved-before-from without claiming exhaustion.  
**Alternatives:** startup Scan only (rejected for production).  
**Spring/Java analogy:** Liquibase schema + separate data job.  
**Code:** `cmd/heimdall-migrate-incident-owners`, `monitor_incident_page.go`.  
**Exercise:** assemble tests for LEK short pages; dry-run non-mutating flag.

## D — OCI / Compose / graceful shutdown
**Pattern:** Multi-stage non-root Dockerfiles; Compose with Dex + DynamoDB Local (dev-only).  
**Code:** `backend/Dockerfile`, `frontend/Dockerfile`, `infrastructure/local/`.

## E — Terraform / ECS
**Pattern:** Sibling Fargate services, ALB, PITR DynamoDB, least-privilege task role, scheduler `desired_count=1`.  
**Code:** `infrastructure/aws/terraform/`. **Not applied.**

## F — OpenTelemetry
**Pattern:** Bounded export queue; OTLP endpoint optional.  
**Exercise:** `TestExportQueue_DropsWhenSaturated`.

## G — CI / load / release gates
**Pattern:** Terraform validate workflow; k6 local smoke; staging AC-16 blocked until apply auth.  
**Code:** `.github/workflows/t010-release.yml`, `loadtests/smoke.js`, `docs/operations/release-gate-checklist.md`.
