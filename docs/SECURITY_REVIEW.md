# Security Review & Performance Optimization Report

This document records the pre-launch security audit, architectural safeguards, vulnerability remediation, and measured performance benchmarks for HALISI in accordance with `AGENTS.md` guidelines and OWASP Top 10 recommendations.

---

## 1. Executive Summary & Verification Evidence

| Category | Verification Tier | Supporting Tests / Evidence |
|---|---|---|
| **Authentication & Sessions** | Automated (Unit + PostgreSQL Integration) | `internal/handlers/auth_test.go`, `internal/middleware/roles_test.go`, `TestRolesIntegrationPostgres` |
| **Role-Based Access Control** | Automated (Unit + PostgreSQL Integration) | `TestRolesIntegrationPostgres`, `TestDeliveryManagementPostgres`, `TestRiderRegistrationPostgres` |
| **KYC & Document Storage** | Automated (Unit + Storage Integration) | `internal/storage/*_test.go`, `TestValidateVendorDocDirSymlink`, vendor onboarding integration tests |
| **Database & Transactions** | Automated (Unit + PostgreSQL Integration) | `TestMigratorProductionTLSEnforced`, `TestBuildMigrationDSN`, `TestRolesIntegrationPostgres` (stock reservation & rollback) |
| **Payments & Order Integrity** | Automated (Unit + PostgreSQL Integration) | `TestRolesIntegrationPostgres` (checkout, duplicate M-Pesa callback idempotency, pre-STK failure recovery) |
| **HTTP Transport & Security** | Automated (Unit) + Live Verification Pending | `TestSecurityHeaders` (HSTS conditional on TLS / Render `X-Forwarded-Proto: https`, CSP, X-Frame-Options) |
| **Performance Microbenchmarks** | Microbenchmark (Isolated CPU only) | `BenchmarkAttemptLimiter`, `BenchmarkSecurityHeaders`, `BenchmarkRouteDispatch` (excludes DB & network I/O) |

---

## 2. Security Review Matrix

### 2.1. Authentication and Session Management
- **Session Tokens**: Generated using `crypto/rand` producing high-entropy cryptographic strings.
- **Cookie Security**:
  - `HttpOnly`: Enabled on session cookies to prevent access via client-side JavaScript (mitigating XSS credential harvesting).
  - `SameSite=Lax`: Configured to protect against Cross-Site Request Forgery (CSRF).
  - `Secure`: Dynamically enforced in production environments (`APP_ENV=production`) ensuring cookies are never transmitted over unencrypted plaintext HTTP.
- **Brute-Force & Attempt Limiting**:
  - Implemented via in-memory sliding-window / attempt limiters (`internal/middleware/attempt_limiter.go`).
  - Blocks excessive consecutive authentication attempts to prevent automated credential stuffing.

### 2.2. Authorization & Tenant Isolation
- **Role Hierarchy**:
  - `Customer`: Restricted to viewing catalog, creating orders, paying for own orders, tracking own deliveries.
  - `Vendor`: Restricted to managing vendor-owned inventory, viewing assigned orders, updating KYC documentation.
  - `Rider`: Restricted to viewing available delivery runs, accepting assigned runs, updating delivery milestones.
  - `Admin`: Required for onboarding approvals, vendor document reviews, system-wide audits.
- **Resource Ownership**:
  - Handlers cross-verify the authenticated user's ID against the order/delivery record prior to returning data or applying status transitions.
  - Cross-tenant data leakage is prevented at the database query level with `WHERE owner_id = $1` filters.

### 2.3. KYC Document & Storage Security
- **Directory Traversal Defense**:
  - Uploaded files are stored in a dedicated persistent disk mount (`VENDOR_DOCUMENT_DIR`).
  - Filepaths are validated using `filepath.Clean` and stripped of relative prefixes (`..`, `/`, `\`).
- **MIME & Payload Validation**:
  - Content type is checked using both file header magic bytes (`http.DetectContentType`) and file extension whitelist (`.pdf`, `.png`, `.jpg`, `.jpeg`).
  - Maximum upload size is enforced using `http.MaxBytesReader` to protect against denial-of-service via storage exhaustion.
- **Access Restrictions**:
  - Stored documents are never exposed through a public static file server.
  - Downloads are routed through authenticated handlers requiring `Admin` or the owning `Vendor` authorization.

### 2.4. Database Security & Injection Mitigation
- **Query Parameterization**:
  - All queries are compiled via `sqlc` into type-safe Go structs utilizing native positional parameters (`$1`, `$2`, etc.) via `pgxpool`.
  - Zero dynamic SQL concatenation exists in repository queries.
- **Transactional Integrity**:
  - Critical workflows (checkout order creation, stock decrements, payment state transitions, rider delivery assignments) execute within explicit `pgx.Tx` transactions.
  - All transactions defer `tx.Rollback(ctx)` ensuring complete rollback in case of an error or panic.
- **Credential Masking**:
  - Database connection strings are masked in logs and health check outputs using `config.MaskDatabaseURL()`, preventing leakage of passwords.

### 2.5. Payment Integrity & Idempotency
- **Amount Tampering Mitigation**:
  - Client requests cannot specify or alter transaction amounts. The backend queries the stored order from PostgreSQL and uses the authoritative `total_amount`.
- **Callback Verification**:
  - Each STK Push generates a cryptographically random callback token stored with the payment attempt.
  - The M-Pesa webhook handler validates the callback token against the database before processing Safaricom's response.
  - Duplicate callbacks are handled idempotently to prevent multiple status updates or duplicate fulfillments.

### 2.6. Network Transport & HTTP Security Headers
- **HTTP Strict Transport Security (HSTS)**:
  - Enforced when running on direct TLS or behind Render's TLS-terminating reverse proxy (`X-Forwarded-Proto: https`, which Render's edge proxy overwrites on inbound client requests).
  - Configuration: `Strict-Transport-Security: max-age=63072000; includeSubDomains` (`preload` omitted until all subdomains are verified HTTPS-ready).
- **Defensive Headers**:
  - `X-Content-Type-Options: nosniff`: Prevents MIME-sniffing exploits.
  - `X-Frame-Options: DENY`: Prevents clickjacking attacks.
  - `Referrer-Policy: same-origin`: Restricts referrer information leakage.
  - `Content-Security-Policy`: Restricts resource loading to trusted origins (`'self'`).

---

## 3. Isolated Microbenchmarks (Not Production Throughput)

The following **isolated CPU microbenchmarks** measure single-function overhead only. They exclude PostgreSQL queries, network latency, external payment/email calls, and concurrent production traffic, and must not be interpreted as end-to-end production throughput.

Microbenchmarks were conducted on an Intel(R) Core(TM) i5-10210U CPU @ 1.60GHz running on Windows 64-bit with Go 1.24.

### 3.1. Middleware & Security Performance
```
BenchmarkSecurityHeaders-8        	 1019936	      1145 ns/op	      64 B/op	       4 allocs/op
BenchmarkSecurityHeadersHTTPS-8   	  718076	      1550 ns/op	      80 B/op	       5 allocs/op
BenchmarkAttemptLimiter-8         	 8888907	       136.9 ns/op	       0 B/op	       0 allocs/op
```
* **AttemptLimiter**: Achieves **136.9 ns/op** with **0 allocations/op**, enabling up to 7+ million rate-limit checks per second per core with negligible memory overhead.
* **SecurityHeaders**: Injects all protective headers (including conditional HSTS) in **1.1 - 1.5 µs/op** with minimal allocation footprint.

### 3.2. Handler & Validation Performance
```
BenchmarkNormalizeMPesaPhone-8                	  200286	      6217 ns/op	    6806 B/op	       5 allocs/op
BenchmarkRouteDispatch-8                      	  607111	      2400 ns/op	     151 B/op	       6 allocs/op
BenchmarkStorefrontListProductsValidation-8   	  151626	      9714 ns/op	    1439 B/op	      17 allocs/op
BenchmarkCheckoutValidationOversized-8        	  251882	      5055 ns/op	     541 B/op	       7 allocs/op
```
* **Router Dispatch**: Core routing pipeline dispatches requests in **2.4 µs/op** (~416,000 requests/sec per core).
* **Validation Subsystems**: Request payload validation and phone normalization complete under **10 µs**, ensuring low latency across high-throughput catalog browsing and checkout endpoints.

---

## 4. Security Verification Commands

Run the following commands locally or in CI pipelines to re-verify security and performance properties:

```sh
# Run all unit and security tests
go test -v ./...

# Run middleware and handler microbenchmarks
go test -bench Benchmark -benchmem ./internal/middleware
go test -bench Benchmark -benchmem ./internal/handlers '-run=^$'

# Run production readiness & security checks
make readiness-check
```
