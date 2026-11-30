# Production Deployment on Render

This guide outlines how Halisi is configured, built, and deployed to Render for production.

---

## 1. Architecture Overview

Halisi deploys to Render as a native Go web service paired with PostgreSQL and an attached persistent disk:

```
                      +---------------------------------------+
                      |          Client / Browser             |
                      +-------------------+-------------------+
                                          | HTTPS
                                          v
                      +---------------------------------------+
                      |     Render Edge / Reverse Proxy       |
                      |  - SSL/TLS Termination (HTTPS)        |
                      |  - Port forwarding to internal $PORT  |
                      +-------------------+-------------------+
                                          |
                                          v
+---------------------------------------------------------------------------------+
| Halisi Web Service (Render Starter Plan)                                       |
|                                                                                 |
|   +-----------------------+     Pre-deploy:      +--------------------------+  |
|   |      bin/migrate      | -------------------> |    PostgreSQL 17 DB      |  |
|   |  (Database Migrator)  |                      |  - Parameterized queries |  |
|   +-----------------------+                      |  - Connection pooling    |  |
|                                                  +--------------------------+  |
|   +-----------------------+                                  ^                  |
|   |      bin/server       | ---------------------------------+                  |
|   |   (HTTP Web Server)   |                                                     |
|   +-----------+-----------+                                                     |
|               |                                                                 |
|               | File I/O (os.Root)                                              |
|               v                                                                 |
|   +-----------------------+                                                     |
|   | Attached Persistent   |                                                     |
|   | Disk (/var/data)      |                                                     |
|   |  - KYC Verification   |                                                     |
|   |  - Mode 0700 / 0600   |                                                     |
|   +-----------------------+                                                     |
+---------------------------------------------------------------------------------+
```

Key architectural properties:
- **Zero credential leaks**: All secrets and database URLs are passed as environment variables and never logged or exposed in error messages.
- **Pre-deploy migrations**: Migrations run during pre-deployment before the new container receives traffic. If migrations fail, the deployment is aborted.
- **Embedded web assets**: HTML templates and static CSS/JS assets are compiled directly into `bin/server` via `//go:embed`.
- **Private persistent storage**: Vendor identity documents are written to an isolated persistent disk at `/var/data/vendor-documents` and accessed exclusively via `os.Root`.

---

## 2. Render Blueprint Specification (`render.yaml`)

The repository root includes `render.yaml`, defining the production web service and environment configuration:

```yaml
# Render Blueprint specification for Halisi production service.
# Provisioning requires an explicit Render blueprint deployment or service connection.
services:
  - type: web
    name: halisi
    runtime: go
    plan: starter
    region: oregon
    branch: main
    autoDeploy: false
    buildCommand: mkdir -p bin && go build -o bin/server ./cmd/server && go build -o bin/migrate ./cmd/migrate
    preDeployCommand: ./bin/migrate up
    startCommand: ./bin/server
    healthCheckPath: /health
    disk:
      name: vendor-documents
      mountPath: /var/data
      sizeGB: 1
    envVars:
      - key: APP_ENV
        value: production
      - key: VENDOR_DOCUMENT_DIR
        value: /var/data/vendor-documents
      - key: DATABASE_URL
        sync: false
      - key: PUBLIC_BASE_URL
        sync: false
      - key: SMTP_HOST
        sync: false
      - key: SMTP_PORT
        value: "587"
      - key: SMTP_TLS_MODE
        value: starttls
      - key: SMTP_FROM
        sync: false
      - key: SMTP_USERNAME
        sync: false
      - key: SMTP_PASSWORD
        sync: false
      - key: GOOGLE_CLIENT_ID
        sync: false
      - key: GOOGLE_CLIENT_SECRET
        sync: false
      - key: MPESA_ENV
        sync: false
      - key: MPESA_CONSUMER_KEY
        sync: false
      - key: MPESA_CONSUMER_SECRET
        sync: false
      - key: MPESA_SHORT_CODE
        sync: false
      - key: MPESA_PASSKEY
        sync: false
      - key: MPESA_TRANSACTION_TYPE
        sync: false
```

### Blueprint Field Explanations

| Field | Value | Description |
| --- | --- | --- |
| `type` | `web` | Web service accessible over HTTP/HTTPS. |
| `name` | `halisi` | Identifier for the web service in Render. |
| `runtime` | `go` | Native Go runtime environment (reads `go.mod`). |
| `plan` | `starter` | Starter plan or higher is required to support persistent disk mounts. |
| `region` | `oregon` | Geographic hosting region for web service and co-located database. |
| `branch` | `main` | Production releases deploy from the `main` branch. |
| `autoDeploy` | `false` | Automatic deployment disabled; releases deployed after readiness checks. |
| `buildCommand` | `go build ...` | Compiles both `bin/server` and `bin/migrate`. |
| `preDeployCommand` | `./bin/migrate up` | Runs database migrations before traffic switch. |
| `startCommand` | `./bin/server` | Launches the production HTTP server. |
| `healthCheckPath` | `/health` | HTTP probe path for deployment health verification. |
| `disk` | `vendor-documents` | 1 GB persistent disk mounted at `/var/data`. |

---

## 3. Build & Deployment Lifecycle

Render follows a three-stage lifecycle for every deployment:

### Stage 1: Build Phase
```sh
mkdir -p bin && go build -o bin/server ./cmd/server && go build -o bin/migrate ./cmd/migrate
```
- Compiles the Go server binary (`bin/server`) and migration utility (`bin/migrate`) on a clean checkout.
- Static assets, templates (`web/`), and SQL migrations (`internal/database/migrations/`) are embedded directly into the binaries via `//go:embed`.
- Executables are placed into `./bin/` (excluded from Git via `.gitignore`).

### Stage 2: Pre-Deploy Phase
```sh
./bin/migrate up
```
- Connects to the database specified by `DATABASE_URL`.
- Applies any pending schema migrations up to the latest version. Migrations are version-tracked (`schema_migrations`) and idempotent when re-run.
- If migration fails:
  - Error logs are printed (with credentials masked).
  - The deployment stops immediately with a non-zero exit code.
  - The existing live instance continues serving traffic uninterrupted.
- **Backward Compatibility**: Prefer additive, backward-compatible schema changes so the existing running instance continues operating smoothly while pre-deploy runs.

### Promotion Workflow (`develop` → `main`)
1. Feature branches merge into `develop` after PR review and CI checks pass. Merging into `develop` does **not** trigger a production deployment (`branch: main`, `autoDeploy: false`).
2. When a release is ready, open and merge a release PR from `develop` into `main`.
3. In the Render Dashboard, trigger **Manual Deploy** on the intended `main` commit.

### Stage 3: Start & Health Check Phase
```sh
./bin/server
```
- Starts the HTTP web server listening on `PORT` (assigned by Render, defaults to 10000 on Render).
- **Persistent Disk Lifecycle Notice**: Because the service uses an attached persistent disk (`/var/data`), Render cannot run two instances concurrently with the disk attached. During redeployments, Render stops the active instance before detaching the disk and mounting it to the new instance, causing a brief maintenance downtime during deployment rather than a zero-downtime traffic shift.
- Render polls `GET /health` until it returns HTTP `200 OK` before marking the new deployment healthy.

---

## 4. Health Checks and Monitoring

Halisi exposes two dedicated health check endpoints:

### Liveness Probe (`GET /health`)
- **Purpose**: Fast HTTP liveness check used by Render to verify the process is accepting requests.
- **Status Code**: `200 OK`
- **Response**: `{"status":"ok"}`
- **Render Configuration**: Set as `healthCheckPath: /health` in `render.yaml`.

### Readiness Probe (`GET /health/db`)
- **Purpose**: Deep database connectivity verification.
- **Behavior**: Pings PostgreSQL with an enforced 2-second timeout.
- **Status Codes**:
  - `200 OK` with `{"status":"ok"}` when the connection pool is healthy.
  - `503 Service Unavailable` with `{"status":"unavailable"}` when PostgreSQL is unreachable or ping times out.
- **Security**: Never exposes database error messages or credentials in the response body.

---

## 5. Persistent Storage for Vendor KYC Documents

Halisi securely stores vendor registration documents (certificates of incorporation, licenses, tax PINs):

- **Disk Mount**: Mounted at `/var/data` as configured in `render.yaml`.
- **Directory Path**: Set via `VENDOR_DOCUMENT_DIR=/var/data/vendor-documents`.
- **Validation**: In `APP_ENV=production`, the application enforces that `VENDOR_DOCUMENT_DIR` is an absolute path (`filepath.IsAbs`). Operators must ensure this path resides on the configured persistent disk mount (`/var/data`) so uploaded documents persist across service deployments.
- **Security Model**:
  - Files are given cryptographically random 256-bit filenames.
  - Directory permissions are restricted to `0700` and file permissions to `0600`.
  - Storage is isolated outside public HTTP routes using Go's `os.Root` jailed filesystem primitives.
  - Documents are accessible only to verified administrators via authenticated session-guarded handlers.
- **Single Instance Constraint & Backup Notice**: Render persistent disks attach to a single service instance and persist across deployments, but they are **not** a substitute for backups. Schedule periodic exports of `/var/data/vendor-documents` alongside PostgreSQL backups. If scaling horizontally beyond one instance in the future, migrate to shared private object storage (e.g. S3 / GCS).

---

## 6. Environment Variables and Secrets Reference

All secrets in `render.yaml` are marked with `sync: false`. This instructs Render not to manage or overwrite them from Git, requiring them to be set via the Render Dashboard:

### Core Configuration
| Variable | Required | Production Value | Description |
| --- | --- | --- | --- |
| `APP_ENV` | Yes | `production` | Enables production security rules (HTTPS-only cookies, strict TLS, absolute storage path). |
| `PORT` | Auto | (Render assigns e.g. `10000`) | Listening port for the HTTP server. |
| `DATABASE_URL` | Yes | `postgres://user:pass@host:5432/dbname?sslmode=require` | PostgreSQL connection URL with TLS enabled. |
| `PUBLIC_BASE_URL` | Yes | `https://halisi.onrender.com` | Canonical public HTTPS origin for OAuth redirects and payment webhooks. |
| `VENDOR_DOCUMENT_DIR` | Yes | `/var/data/vendor-documents` | Absolute directory path on the attached persistent disk. |

### Email & Verification (SMTP)
| Variable | Required | Example | Description |
| --- | --- | --- | --- |
| `SMTP_HOST` | Yes | `smtp.sendgrid.net` | Outbound SMTP hostname. Required in production. |
| `SMTP_PORT` | Yes | `587` | Outbound SMTP port (`587` for STARTTLS, `465` for TLS). |
| `SMTP_TLS_MODE` | Yes | `starttls` | Encryption mode: `starttls` or `tls`. `none` is rejected in production. |
| `SMTP_FROM` | Yes | `no-reply@halisi.co.ke` | Verified sender address. |
| `SMTP_USERNAME` | Yes | `apikey` | SMTP authentication username. |
| `SMTP_PASSWORD` | Yes | `[secret]` | SMTP authentication password or API key. |

### Optional Integrations
| Variable | Required | Description |
| --- | --- | --- |
| `GOOGLE_CLIENT_ID` | Optional | Google OAuth 2.0 Web Client ID. Leave empty if disabled. |
| `GOOGLE_CLIENT_SECRET` | Optional | Google OAuth 2.0 Web Client Secret. |
| `MPESA_ENV` | Optional | `production` or `sandbox`. Leave empty if payments disabled. |
| `MPESA_CONSUMER_KEY` | Optional | Safaricom Daraja Consumer Key. |
| `MPESA_CONSUMER_SECRET` | Optional | Safaricom Daraja Consumer Secret. |
| `MPESA_SHORT_CODE` | Optional | Business shortcode (PayBill or Till). |
| `MPESA_PASSKEY` | Optional | Daraja STK Push passkey. |
| `MPESA_TRANSACTION_TYPE` | Optional | `CustomerPayBillOnline` or `CustomerBuyGoodsOnline`. |

---

## 7. Local Build & Verification

Before pushing configuration changes or initiating a deployment, verify that the binaries build and tests pass:

```sh
# Build binaries matching Render build command
make build

# Run all test suites
go test ./...

# Verify code analysis
go vet ./...
```

---

## 8. Rollback and Disaster Recovery

### Pre-Deploy Migration Abort
If `./bin/migrate up` encounters a failing migration during pre-deploy, Render halts deployment. The running application remains on the previous release.

### Manual Schema Rollback
To revert the last applied migration:
```sh
# On a management shell with DATABASE_URL configured:
./bin/migrate down
```

To verify the current database migration version:
```sh
./bin/migrate version
```

### Application Rollback
If a deployed application release experiences unforeseen issues after routing traffic:
1. Open the service dashboard in Render.
2. Navigate to **Deploys**.
3. Select the previous successful deployment and click **Rollback**.
4. Render immediately redeploys the previous release without rebuilding.

> **Important**: Rolling back application code in Render does **not** automatically roll back database schema migrations. If a pre-deploy migration succeeded before the new release failed, either deploy a forward fix or assess data impact, take a database backup, and revert the schema manually via `./bin/migrate down`.

### Post-Deployment Verification Checklist
After every production deployment:
1. **Liveness**: Confirm `GET /health` returns HTTP `200` with `{"status":"ok"}`.
2. **Database Readiness**: Confirm `GET /health/db` returns HTTP `200` with `{"status":"ok"}`.
3. **Storefront & Headers**: Load `GET /` over HTTPS and confirm HTTP `200` and security headers.
4. **Authentication**: Verify `/login` and `/api/auth/me` session handling.
5. **Core APIs**: Smoke-test catalog listing (`GET /api/products`) and verify protected routes return `401` when unauthenticated.
6. **Logs & Disk**: Inspect Render runtime logs for startup errors and confirm `VENDOR_DOCUMENT_DIR` is writable.
