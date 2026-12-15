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
**Pattern:** CLI dry-run + durable checkpoint (`HEIMDALL_MIGRATE_CHECKPOINT_URI`) + deadline; `/health/ready` stays closed while `HEIMDALL_MIGRATION_REQUIRED=true` until the marker exists.  
**Alternatives:** startup Scan only (rejected for production); log-only cursor (lost on restart).  
**Spring/Java analogy:** Liquibase schema + separate data job.  
**Code:** `cmd/heimdall-migrate-incident-owners`, `internal/migration/ownerattr`, `backend/Dockerfile`.  
**Exercise:** assemble tests for LEK short pages; dry-run non-mutating flag.

## D — OCI / Compose / graceful shutdown
**Pattern:** Multi-stage non-root Dockerfiles; Compose with Keycloak (reference) + DynamoDB Local (dev-only); K8s manifests share the same images.  
**Code:** `backend/Dockerfile`, `frontend/Dockerfile`, `infrastructure/local/`, `infrastructure/k8s/`.

## E — Terraform / ECS
**Pattern:** Sibling Fargate services, ALB, PITR DynamoDB, least-privilege task role, scheduler `desired_count=1`.  
**Code:** `infrastructure/aws/terraform/`. **Not applied.**

## F — OpenTelemetry
**Pattern:** OTLP HTTP when `HEIMDALL_OTEL_ENDPOINT` is set; empty or invalid endpoint stays no-op. Bounded batcher; failed exports are dropped and counted. RED labels are route template and status class.  
**Exercise:** `TestExportQueue_DropsWhenSaturated`, `TestSetup_EmptyEndpointNoop`, `TestSetup_InvalidEndpointReturnsShutdown`, `TestDroppingSpanExporter_ExportErrorDrops`.

## G — CI / load / release gates
**Pattern:** Terraform validate workflow; k6 local smoke; staging AC-16 blocked until apply auth.  
**Code:** `.github/workflows/t010-release.yml`, `loadtests/smoke.js`, `docs/operations/release-gate-checklist.md`.

## H — Demo Lab / fault injection
**Pattern:** Real fixture HTTP services + loopback controller; exact IP:port SSRF allowlist in `demolab`-tagged binaries only; Keycloak users; idempotent API seed; live scheduler/incidents/webhooks.  
**Alternatives:** WireMock/Testcontainers (heavier); synthetic `HEIMDALL_DEV_FIXTURES` (no real probes).  
**Spring analogy:** Actuator health + WireMock stubs.  
**Code:** `infrastructure/local/demo/`, ADR-0010, `docs/operations/demo-lab.md`.  
**Exercise:** Inject 503 until incident opens; restore 200 until resolved; correlate checks and webhook deliveries; repeat with slow-200 and explain latency ≠ unhealthy.
