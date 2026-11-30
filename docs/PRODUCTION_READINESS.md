# Production Readiness Checks and Recovery Runbooks

This document outlines the mandatory production readiness checks, verification procedures, observability benchmarks, and incident recovery runbooks for Halisi before promoting changes to `main` and deploying to production.

---

## 1. Readiness Checklist Matrix

| Domain | Readiness Gate | Verification Mechanism | Status Requirement |
| --- | --- | --- | --- |
| **Migrations** | Forward migrations apply cleanly | `make migrate-up` / CI pipeline | Must apply without error; `schema_migrations` dirty flag must be `false`. |
| **Migrations** | Rollbacks drop schema in reverse order | `make migrate-down` / integration tests | Must reverse cleanly without orphan tables or foreign key errors. |
| **Database** | Pool connectivity and timeouts | `make migrate-ping` / `TestConnectTimeout` | Must connect within 5s; ping timeout enforced at 2s. |
| **Database** | Managed PostgreSQL Network Isolation | Blueprint / `render.yaml` | `ipAllowList: []` disables public internet access, restricting to private network. |
| **Database** | In-flight TLS Encryption | `database.Connect` / `render.yaml` | `PGSSLMODE=require` enforced; unencrypted fallback rejected in production. |
| **Health Probes** | HTTP Liveness (`/health`) | `curl -f http://host/health` | Must return HTTP 200 with `{"status":"ok"}`. |
| **Health Probes** | Database Readiness (`/health/db`) | `curl -f http://host/health/db` | Must return HTTP 200 when healthy; HTTP 503 when down. |
| **Security** | Production Environment (`APP_ENV`) | `make check-config` | Must be strictly set to `production`. |
| **Security** | Public HTTPS Base URL | `make check-config` | Must be an HTTPS origin (`https://...`). HTTP loopback rejected. |
| **Security** | Security Headers (HSTS, CSP, Frames) | `make readiness-check` | HSTS on HTTPS, CSP default-src 'self', X-Frame-Options DENY, nosniff. |
| **Security** | Secure Session Cookies | Auth handler tests | Cookies must enforce `Secure: true`, `HttpOnly: true`, `SameSite: Lax`. |
| **Security** | Persistent Document Storage | `make check-config` | `VENDOR_DOCUMENT_DIR` must be an absolute path on `/var/data`. |
| **Observability** | Bounded Server Timeouts | Code review / server config | Header timeout 5s, Read/Write 30s, Idle 60s. |
| **Observability** | Credential Masking in Logs | Migration CLI / health tests | Driver connection errors must never expose passwords or tokens. |

---

## 2. Verification Tiers and Automation

Readiness verification is split into three distinct tiers:
1. **Automated Unit & Mocked Readiness Checks** (`make readiness-check` without `TEST_DATABASE_URL`): Validates HTTP handlers (`mockPinger`), security headers, `render.yaml` Blueprint structure, and production config rules (`make check-config`).
2. **Live Database Integration Checks** (`TEST_DATABASE_URL` / `TEST_MIGRATION_DATABASE_URL` set): Executes `TestReadiness_LiveDatabase`, migration up/down idempotency, and PostgreSQL integration suites.
3. **Mandatory Live Deployed-App Verification** (before release promotion/launch): Runs `make migrate-ping`, `GET /health`, `GET /health/db`, HTTPS/TLS checks, and end-to-end smoke checks against the deployed Render environment, recording actual verification evidence in the launch checklist.

Run the following checks from the repository root prior to cutting a release:

```sh
# 1. Verify build artifacts compile matching Render's buildCommand
make build

# 2. Run automated production readiness integration suite
make readiness-check

# 3. Perform pre-flight configuration validation
make check-config

# 4. Check database connectivity
make migrate-ping

# 5. Check database schema version and dirty state
make migrate-version

# 6. Execute full test suite
go test -v ./...

# 7. Static analysis
go vet ./...
```

---

## 3. Observability and Runtime Boundaries

### HTTP Server Limits
Halisi configures explicit timeout boundaries in `cmd/server/main.go` to prevent slowloris attacks and connection resource starvation:

```go
&http.Server{
    Addr:              ":" + cfg.Port,
    ReadHeaderTimeout: 5 * time.Second,
    ReadTimeout:       30 * time.Second,
    WriteTimeout:      30 * time.Second,
    IdleTimeout:       60 * time.Second,
}
```

### PostgreSQL Connection Pool Boundaries
Database connections are bounded via `pgxpool` configuration in `internal/database/postgres.go`:

```go
cfg.ConnConfig.ConnectTimeout = 5 * time.Second
cfg.MaxConns = 10
cfg.MinConns = 0
cfg.MinIdleConns = 0
cfg.MaxConnLifetime = time.Hour
cfg.MaxConnIdleTime = 5 * time.Minute
```

### Health Check Endpoints
- **`/health`**: Liveness probe polled every 10–30s by Render. If the web process hangs or panics, Render terminates the container and boots a replacement.
- **`/health/db`**: Deep database readiness probe. Performs `Ping` with an enforced 2-second timeout (`context.WithTimeout(ctx, 2*time.Second)`). Fails safe without leaking driver connection credentials.

---

## 4. Disaster Recovery Runbooks

### Runbook 1: Pre-Deploy Migration Failure
- **Symptom**: Deployment fails during pre-deploy step `./bin/migrate up`.
- **System Behavior**: Render aborts the deployment before traffic shifts. The previous release container continues serving live users without disruption.
- **Action Steps**:
  1. Inspect the pre-deploy log in Render Dashboard.
  2. If the error indicates a syntax or schema constraint issue:
     - Reproduce locally with a disposable database (`TEST_MIGRATION_DATABASE_URL`).
     - Fix the migration file or write a new forward migration.
     - Never edit already-applied migrations on production.
  3. If the schema was marked dirty (`dirty=true`):
     - Follow Runbook 2.

### Runbook 2: Reconciling Dirty Migration State
- **Symptom**: `make migrate-version` reports `version=X dirty=true`. Further migrations fail with `migration failed: dirty database`.
- **Cause**: A migration failed mid-execution or connection was severed during DDL.
- **Action Steps** *(Emergency recovery only — never a routine operation)*:
  1. **Take a Verified Backup First**: Before altering `schema_migrations` or DDL, trigger an on-demand backup in Render or run `pg_dump "$DATABASE_URL" -Fc -f pre_dirty_repair_$(date +%Y%m%d_%H%M%S).dump` and verify the dump is non-empty.
  2. **Inspect Partially Applied Migration**: Review the exact SQL in `internal/database/migrations/` for version `X` and inspect actual PostgreSQL schema objects (`\dt`, `\d <table>`, constraints) via management shell.
  3. **Confirm Schema Matches Recorded Version**: Manually repair or complete any partial DDL so the physical schema matches the expected state of version `X` (or `X-1` if rolled back).
  4. **Record Recovery Decision**: Document the findings, SQL executed, and operator sign-off in the incident log before clearing the dirty flag.
  5. Clear the dirty flag only after schema consistency is confirmed:
     ```sql
     UPDATE schema_migrations SET dirty = false WHERE version = X;
     ```
  6. Run `make migrate-version` to confirm `dirty=false`, then re-run `make migrate-up`.

### Runbook 3: Emergency Database Restoration
- **Symptom**: Critical data corruption or catastrophic schema failure requiring full state restoration.
- **Action Steps (Automated Snapshot Restore)**:
  1. Open Render Dashboard and navigate to the managed PostgreSQL database (`halisi-postgres`).
  2. Click **Backups**.
  3. Select the target point-in-time recovery checkpoint (a 3-day continuous PITR window for Hobby workspaces, and a 7-day continuous PITR window for Pro or higher workspaces; downloadable manual logical exports are retained for 7 days).
  4. Click **Restore Backup to New Database**.
  5. Update the web service's `DATABASE_URL` or database reference to point to the restored instance after validating data integrity.
- **Action Steps (Logical Restore from pg_dump)**:
  1. Restore the custom-format dump into an isolated recovery/staging database:
     > **Warning**: `--clean` drops database objects before recreating them. Never execute this against the active production database while serving traffic. Restore into an isolated database first (e.g. `$TARGET_DATABASE_URL`) to validate integrity before cutting over.
     ```sh
     pg_restore --clean --if-exists -d "$TARGET_DATABASE_URL" halisi_backup_YYYYMMDD.dump
     ```
  2. Verify connectivity (`make migrate-ping`) and schema state (`make migrate-version`).
  3. **Verify Application Data Integrity**: Before cutting over production traffic, verify row counts and referential consistency across `orders`, `order_items`, `payments`, `vendors`, `rider_profiles`, and `deliveries`.

### Runbook 4: Emergency Application Rollback
- **Symptom**: Newly deployed application version introduces a critical runtime bug.
- **Action Steps**:
  1. **Mandatory Compatibility Check**: Before rolling back application code, verify whether any newly applied migrations are backward-compatible with the previous container version. Prioritize backward-compatible (additive) migrations for all releases.
  2. In Render Dashboard, open the web service `halisi`.
  3. Navigate to **Deploys**, locate the previous stable deployment, and click **Rollback**.
  4. If the new release applied an **irreversible or destructive** schema migration (or one that drops/alters transactional data), **do not** run `./bin/migrate down`; instead, deploy a forward fix or restore from the pre-migration backup into a new instance per Runbook 3.
  5. Only if a down migration is verified non-destructive to live transactional data, take an immediate full backup (`pg_dump "$DATABASE_URL" -Fc -f pre_downgrade_$(date +%Y%m%d_%H%M%S).dump`) before running `./bin/migrate down`.

### Runbook 5: Secret Leak or Compromised Credentials
- **Symptom**: An API key, database password, or secret was accidentally shared or compromised.
- **Action Steps**:
  1. In Render Dashboard, go to **Environment**.
  2. Update the affected secret variable with a newly generated key (e.g. `SMTP_PASSWORD`, `GOOGLE_CLIENT_SECRET`, `MPESA_PASSKEY`).
  3. For database credentials: rotate the password in PostgreSQL and update `DATABASE_URL`.
  4. Click **Save Changes**; because the service uses an attached persistent disk (`/var/data`), Render stops the active instance before starting the new one, resulting in a brief maintenance restart rather than zero-downtime rolling deploy.
  5. Invalidate the compromised token with the upstream provider.
