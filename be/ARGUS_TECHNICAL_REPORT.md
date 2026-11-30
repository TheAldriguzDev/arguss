# Argus technical implementation report

This report describes the Argus working tree on branch `v2` at commit `e9fae74`, including local edits to `README.md` and the empty `fe/` directory. Paths are relative to the repository root. The analysis used source inspection. Test results and the live PostgreSQL schema were not verified.

Argus has a Go backend with signup, password login, cookie-based JWT sessions, logout, and health probes. The sole protected application endpoint is a redemption placeholder. The README describes a same-device promotion-abuse system that would return a risk score and explanations. Signal collection, fingerprinting, account correlation, risk assessment, and the demonstration website remain unimplemented.

## 1. Repository Structure

```text
argus/
├── README.md
├── cookies.txt
├── fe/                               # Empty local directory
└── be/                               # Go module argus_be
    ├── .gitignore
    ├── go.mod
    ├── go.sum
    ├── main.go
    └── src/
        ├── config/
        │   └── config.go
        ├── database/
        │   ├── db.go
        │   ├── DAO/
        │   │   └── account/
        │   │       └── account.go
        │   └── models/
        │       └── account.go
        ├── logger/
        │   └── logger.go
        └── server/
            ├── handler/
            │   ├── auth/
            │   │   ├── login.go
            │   │   ├── logout.go
            │   │   ├── session.go
            │   │   └── signup.go
            │   ├── service/
            │   │   └── redeem.go
            │   ├── handler.md
            │   └── utils.go
            ├── middleware/
            │   ├── middleware.go
            │   └── middleware_test.go
            └── route/
                ├── route.go
                └── route_test.go
```

The tree describes the implementation reviewed and omits Git metadata, dependencies, build outputs, the ignored local `be/.env`, and this report. It includes `cookies.txt` because Git tracks it. The file contains a JWT-shaped `argus-id` entry. The value is omitted.

| Path | Purpose |
|---|---|
| `README.md` | Product objective, same-device threat model, intended risk score and explanations, and possible human review. |
| `fe/` | Local frontend directory with no tracked files. |
| `be/.gitignore` | Ignores dotenv files, the `argus_be` binary, and `coverage.out`. Allows an `.env.example`, which is absent. |
| `be/go.mod`, `be/go.sum` | Go module declaration, dependency versions, and checksums. |
| `be/main.go` | Process entry point, dependency initialization, Fiber setup, and listener. |
| `be/src/config/config.go` | Loads and validates environment-based configuration. |
| `be/src/database/db.go` | Opens, pings, and closes the shared PostgreSQL pool. |
| `be/src/database/models/account.go` | Defines the sole persistence model, `models.Account`. |
| `be/src/database/DAO/account/account.go` | Defines account insertion and email lookup in package `accountDAO`. |
| `be/src/logger/logger.go` | Custom stdout logger with a global instance, optional timestamps, and ANSI colors. |
| `be/src/server/handler/auth/` | `signup.go` registers accounts, `login.go` verifies credentials, `logout.go` expires cookies, and `session.go` issues JWTs and builds auth responses. |
| `be/src/server/handler/service/redeem.go` | Package declaration and a TODO for redemption. |
| `be/src/server/handler/handler.md`, `utils.go` | Short handler-directory description and a package-only Go file. |
| `be/src/server/middleware/` | Error handling, panic recovery, CORS, security headers, probes, rate limiting, JWT middleware, and tests. |
| `be/src/server/route/` | Registers routes, including the inline redemption placeholder, and contains route-level tests. |

The module declares **Go 1.26.0** and uses **Fiber v2.52.16** over fasthttp, **GORM v1.31.2** with its **PostgreSQL driver v1.6.3** and **pgx v5.12.0**, **validator v10.30.6**, **golang-jwt/jwt v5.3.1**, **google/uuid v1.6.0**, **godotenv v1.5.1**, and bcrypt from **golang.org/x/crypto v0.59.0**. Source comments identify Supabase as the intended PostgreSQL host. The code uses a PostgreSQL DSN.

## 2. Backend Architecture

1. `main()` in `be/main.go` initializes the `SERVER` logger and calls `config.LoadConfig()`.
2. It calls `database.Connect()`. A configuration or database error is logged, and startup returns before opening the listener. Successful database initialization registers a deferred `database.Close()`.
3. It creates the Fiber app `Argus Backend Server` with `middleware.ErrorHandler`, 10-second read and write timeouts, and a 30-second idle timeout.
4. `middleware.SetupDefaultMiddlewares(app, database.Ping)` installs panic recovery, credentialed CORS, Helmet security headers, health probes, and the global rate limiter, in that order.
5. `route.SetUpRoutes(app)` registers public handlers under `/auth` and adds `EnableJWT()` to the `/api` group. A final middleware returns a JSON `404` for requests that reach it. The listener binds to `:3000`.

The application runs in one Go process. Auth handlers parse and validate requests, perform password operations, and call DAO functions with a request-scoped GORM handle from `database.DB`. The model package describes persisted data, and `createSession()` maps the database model to the public auth response and creates the cookie. Protected handlers receive identity through Fiber request locals. The health middleware takes a ping function so tests can substitute a stub.

`config.LoadConfig()` loads a working-directory `.env` when present and reads the resulting process environment. Configuration values, the GORM handle, and the custom logger are package-level globals. There is no domain service implementation under `handler/service` beyond the redemption TODO.

## 3. API Endpoints

Application errors handled by `middleware.ErrorHandler` are JSON objects containing one `error` string. A Fiber error below `500` exposes its message. For `5xx` errors, the handler preserves the status, logs the original error, and returns `{"error":"Internal Server Error"}`. The global limiter can return `429` with `{"error":"Too many requests"}`. Health probes return plain status text.

### `POST /auth/signup`

Public. Implemented by `auth.Signup` in `be/src/server/handler/auth/signup.go`.

| JSON field | Validation |
|---|---|
| `firstName`, `lastName` | Required, each at most 100 characters. |
| `middleNames` | Optional, at most 100 characters. |
| `email` | Required, valid email syntax, at most 254 characters. |
| `phoneNumber` | Optional, E.164 format when nonempty. |
| `password` | Required, at least 8 characters and at most 72 bytes. |

`SignupData.sanitize()` trims names and phone, and trims and lowercases email. The password is preserved exactly. The handler calls Fiber `BodyParser` directly, without a JSON media-type guard. It hashes the password with bcrypt at `bcrypt.DefaultCost`, uses `nil` for an absent phone, sets `role=customer` and `status=active`, and calls `accountDAO.CreateAccount()` with a five-second database context. It then calls `createSession()`.

Success returns `201 Created`, sets `argus-id`, and sends the shared auth response. Parsing errors return `400` with `"Invalid JSON data"`. Validator field errors return `400` with `"Invalid payload"`. The explicit 72-byte check currently reaches `500`, as do database and session creation errors.

### `POST /auth/login`

Public. Implemented by `auth.Login` in `be/src/server/handler/auth/login.go`.

The JSON body contains a valid `email` and a nonempty `password`. The handler checks the media type, trims and lowercases email, and preserves password whitespace. It calls `accountDAO.GetAccountByEmail()` under a five-second database context, uses bcrypt to compare the supplied password with `PasswordHash`, and requires `Status == "active"`.

Success returns `200 OK`, sets `argus-id`, and sends the shared auth response. Unsupported media returns `415` with `"Content-Type must be application/json"`. Parse and validation failures return `400` with `"Invalid JSON data"` or `"Invalid payload"`. A lookup or bcrypt comparison error returns `401` with `"Invalid email or password"`. A correct password on an account with a status other than `active` returns `403` with `"Your account has been blocked"`.

### Shared signup and login success response

`AuthResponse` in `be/src/server/handler/auth/session.go` contains the role as `type`, a navigation hint as `path`, and an `auth.Account` as `user`. The hint is `/admin` for the exact role `admin` and `/redeem` for other roles. The backend serves neither path as a page. The JWT is carried in `Set-Cookie`. The JSON body contains presentation fields and omits the password hash.

```json
{
  "type": "customer",
  "path": "/redeem",
  "user": {
    "id": "6f9619ff-8b86-4c05-b4a1-bbacac832b1e",
    "firstName": "Avery",
    "middleNames": "",
    "lastName": "Lee",
    "email": "avery@example.com",
    "phoneNumber": null,
    "role": "customer"
  }
}
```

### Remaining endpoints and middleware responses

| Method and path | Authentication and request | Response and implementation |
|---|---|---|
| `POST /auth/logout` | Public. No body required. | **Implemented.** `auth.Logout()` expires the `argus-id` cookie and returns `200` with `{"success":true}`, even if no cookie was supplied. |
| `POST /api/redeem` | Requires a valid `argus-id` JWT. No body is parsed. | **Placeholder.** `createServiceRoutes()` installs a closure that returns `501` with internal message `"Redemption is not implemented yet"`. The client receives `{"error":"Internal Server Error"}`. Missing or invalid authentication returns `401` before the closure. |
| `GET /isLive` | Public. No body required. | **Implemented.** Fiber’s default liveness probe returns `200` and `OK` without a database call. |
| `GET /isReady` | Public. No body required. | **Implemented.** Pings the database under a two-second context. Returns `200` and `OK`, or `503` and `Service Unavailable`. |
| CORS preflight `OPTIONS` | Global CORS middleware runs before route authentication. | Fiber responds to preflight with `204` and applies the allowed-origin and credential settings. |

The catchall returns `404` with `{"error":"Not found"}`. JWT middleware on the `/api` prefix can return `401` on an unmatched protected path before the catchall runs.

## 4. Authentication and Authorization

- **Signup and login.** Signup creates an active customer with a bcrypt password hash and immediately establishes a session. Login looks up the normalized email, checks the bcrypt hash, and requires active status before calling the same session creator.
- **JWT issuance.** `createSession()` signs HS256 with `config.JWTSecret`. It includes `userID` as a UUID string, `accountType` as the stored role, and `iat` and `exp` as Unix timestamps. Initial expiry is three hours.
- **Cookie.** `SetSessionCookie()` writes the host-only `argus-id` cookie with `HttpOnly`, `Path=/`, `SameSite=Lax`, and expiry aligned with the JWT. `Secure` is enabled in production.
- **Validation and renewal.** `EnableJWT()` reads the cookie, verifies the HS256 signature, requires a valid expiration, and parses `userID` as a UUID. It rejects invalid requests with `401`. When a valid token has under 30 minutes left, it updates `iat` and `exp` and issues a token for another three hours. There is no separate refresh token, refresh route, or absolute session age limit.
- **Request identity.** `c.Locals("uuid")` holds a `uuid.UUID`, `c.Locals("claims")` holds `jwt.MapClaims`, and `c.Locals("user")` holds a `*jwt.Token`. The redemption placeholder does not consume these values. The middleware does not expect a Bearer header or require issuer, audience, or role claims.
- **Logout and authorization.** `ClearSessionCookie()` sets an empty cookie with a Unix epoch expiry. There is no server-side revocation or account lookup during token validation. The active-status check applies at password login. No route enforces role or email verification.

## 5. Database and Supabase Integration

`database.Connect()` in `be/src/database/db.go` calls `gorm.Open(postgres.Open(config.DatabaseURL), &gorm.Config{TranslateError: true})`, obtains the underlying `*sql.DB`, pings it, sets the maximum open connections to five, and publishes the GORM handle as `database.DB`. It closes the pool if the explicit startup ping fails. `database.Ping(ctx)` calls `PingContext`, and `database.Close()` closes the pool.

The application uses a direct PostgreSQL connection. There is no Supabase SDK, Auth API, or REST integration. Argus JWTs are used by Fiber. The deployed role, TLS settings, pooler mode, and RLS behavior cannot be determined from the source.

### Expected account schema

GORM’s default naming maps `models.Account` to `accounts`. The table and columns below describe the code’s expectations. Actual database types and constraints are unverified.

| Expected column | Go field and type | Code behavior |
|---|---|---|
| `id` | `ID uuid.UUID` | GORM tag declares a UUID primary key and `gen_random_uuid()` as the database default. |
| `first_name` | `FirstName string` | Required by signup validation. |
| `middle_names` | `MiddleNames string` | Optional on signup. An omitted value is an empty Go string. |
| `last_name` | `LastName string` | Required by signup validation. |
| `email` | `Email string` | Normalized by handlers. No uniqueness or index tag is declared. |
| `phone_number` | `PhoneNumber *string` | Signup uses `nil` if omitted or empty. |
| `password_hash` | `PasswordHash string` | Signup stores a bcrypt hash. The model excludes this field from JSON. |
| `role` | `Role string` | GORM default `customer`, also set explicitly by signup. |
| `status` | `Status string` | GORM default `active`, also set explicitly by signup. |
| `email_verified_at` | `EmailVerifiedAt *time.Time` | Optional timestamp. No existing workflow sets or checks it. |
| `created_at` | `CreatedAt time.Time` | GORM’s conventional creation timestamp field. |

There are no model associations, foreign keys, role or status checks, or model-level `not null` tags. No DDL, migrations, seeds, `AutoMigrate` call, Supabase project configuration, or RLS policies are present. Live constraints, indexes, grants, relationships, and additional tables are unknown.

### Existing operations

- `accountDAO.CreateAccount(tx, account)` calls `tx.Create(account).Error`.
- `accountDAO.GetAccountByEmail(tx, email)` calls `tx.Where("email = ?", email).First(&account)`. The DAO query is parameterized and receives email normalized by its caller.
- Startup and readiness ping the database without checking schema compatibility.
- No DAO operation performs lookup by UUID, update, delete, or verified-email changes. No domain models or data access exist for promotions, attempts, devices, fingerprints, or risk assessments.

## 6. Development and Testing

From the repository root, run with Go 1.26.0 or a compatible newer toolchain.

```sh
cd be
go run .
```

Set the required configuration in the process environment or in `be/.env`. `godotenv.Load()` resolves `.env` relative to the working directory, and existing process values take precedence. Startup requires reachable PostgreSQL. Signup and login require an existing compatible account schema with the relevant insert and read permissions. The listener is `http://localhost:3000`. Use `/isLive` for HTTP liveness and `/isReady` for database connectivity.

| Variable | Requirement and behavior |
|---|---|
| `DATABASE_URL` | Required, with surrounding whitespace removed. Supplies the PostgreSQL connection string. |
| `JWT_SECRET` | Required, at least 32 bytes. Signs and verifies session JWTs. |
| `APP_ENV` | Defaults to `development`. Accepted values are `development` and `production`. Controls cookie `Secure` and default CORS origins. |
| `CORS_ORIGINS` | Comma-separated allowlist. Required in production. Development defaults to `http://localhost:3000,http://localhost:5173`. |
| `PORT` | Defaults to `8080` in the loader. The listener currently ignores it and binds to `:3000`. |

`CookieSameSite` is set internally to `lax`. Tests set `COOKIE_SECURE` and `COOKIE_SAME_SITE`, which the loader does not read. The checkout has no Dockerfile, Compose file, CI workflow, deployment manifest, or frontend build configuration.

From `be/`, run the existing suite with `go test ./...`.

| Test | Coverage in source |
|---|---|
| `TestRoutes` in `be/src/server/route/route_test.go` | Tests login parsing and validation, logout cookie expiry, redemption authentication and `501`, a test-app `404`, and JSON error shape. Two valid-login cases still expect `501` and provide no database handle. |
| `TestJWTValidationAndRenewal` in `be/src/server/middleware/middleware_test.go` | Tests validity, renewal, missing or invalid expiry, absent cookie, wrong signing algorithm or key, invalid UUID values or types, request locals, and renewed cookie attributes. |
| `TestHealthCORSRecoveryAndRateLimiting` in the same file | Tests liveness without a ping, readiness and its deadline using a stub, panic recovery, allowed and untrusted origins, throttling, and probe availability after rate limiting. |

Both test files use Fiber’s in-process `app.Test()`. There are no database integration tests or successful signup and login tests against a real schema.

## 7. Implementation Status

| Status | Scope |
|---|---|
| **Fully implemented in source** | Server startup, configuration, PostgreSQL pooling, liveness and readiness, CORS, security headers, panic recovery, global rate limiting, account registration, password login, cookie JWT validation and renewal, and browser logout. Account flows depend on a compatible deployed schema. |
| **Partially implemented** | Account authorization includes a login-time status check, stored roles, and role-based navigation hints. Protected routes check the token without enforcing current account state or role. Email verification has a model field only. Tests cover middleware and part of the route contract, with stale login cases. |
| **Placeholders** | `POST /api/redeem` returns `501`. `be/src/server/handler/service/redeem.go` is a TODO, and `be/src/server/handler/utils.go` contains only a package declaration. |
| **Missing** | Signal collection, fingerprint storage, account correlation, promotion and redemption persistence, abuse detection, scoring, explanations, fulfillment holds, human review, frontend or admin pages, and repository-managed database provisioning and RLS. |

## 8. Integration Points

| Component | Existing integration points |
|---|---|
| **Browser and device signal collection** | The empty `fe/` directory is the frontend location. `route.SetUpRoutes()` provides the protected `/api` group, `EnableJWT()` supplies the account UUID, and `config.CORSOrigins` governs credentialed browser requests. There is no collector, ingestion route, or signal schema. |
| **Fingerprint storage** | `database.DB`, auth handlers’ use of `WithContext()`, and the GORM model and DAO layout are existing persistence patterns. `models.Account.ID` is the existing account identifier. No fingerprint model or table definition exists. |
| **Account correlation** | `models.Account.ID` and `c.Locals("uuid")` provide stored and request-scoped identity. The account DAO supports insertion and lookup by email. It has no cross-account queries. |
| **Promotion abuse detection** | `POST /api/redeem` is the registered workflow entry point. `EnableJWT()` provides authenticated identity, and `handler/service/redeem.go` marks the intended handler location. The current route establishes no redemption payload or result format. |
| **Risk scoring and explainability** | `README.md` describes a risk score, contributing explanations, and possible human review. The redemption route is the associated HTTP surface. No score or explanation structs, rules, or review APIs exist. |
| **Demonstration website** | Public signup, login, and logout, `AuthResponse`, the `/redeem` and `/admin` navigation hints, and credentialed CORS are existing browser contracts. `/api/redeem` is the API placeholder. There are no screens or frontend assets. |

## 9. Technical Issues

| Issue | Evidence and impact |
|---|---|
| **Configured port has no effect** | `LoadConfig()` populates `config.Port`, but `main()` calls `app.Listen(":3000")`. |
| **Valid-login tests are stale** | `TestRoutes` expects `501` for two valid login payloads. `auth.Login()` now calls `database.DB.WithContext(ctx)`. The test initializes no database and omits the production recovery middleware. By inspection, valid-login cases reach a nil handle and can panic. |
| **Oversized signup password returns a server error** | `SignupData.validate()` returns an ordinary error above 72 bytes. `Signup()` only maps `validator.ValidationErrors` to `400`, so this client input reaches `500`. |
| **Authentication errors mask storage failures** | Login turns all DAO failures, including timeouts, into a generic `401`. Signup turns all insert failures into `500`, including duplicate-email violations if the live schema enforces uniqueness. The repository cannot establish that constraint. |
| **Signup and login use different media-type checks** | `Login()` explicitly checks JSON. `Signup()` delegates to Fiber’s multi-format `BodyParser`, returns `"Invalid JSON data"` on parse errors, and has no dedicated `415` response. |
| **Session authorization can outlive account changes or logout** | Token renewal does not load the account. An existing token can authorize a request after suspension or a role change. Logout expires the browser cookie while a copied token remains valid until its expiry. Renewal has no absolute session age limit. |
| **Browser behavior depends on deployment** | Cookies are fixed at `SameSite=Lax`, and there is no separate CSRF token or request-origin check for state-changing routes. A cross-site frontend has different cookie behavior from a same-site frontend. The loader accepts any nonempty `CORS_ORIGINS`, but Fiber rejects a wildcard combined with credentials at middleware construction. |
| **Rate limiting is per process and shared by IP** | The global limiter uses Fiber’s default IP key and in-memory storage with 300 requests per minute. There are no per-account or per-login limits and no proxy IP configuration. Clients sharing an IP or reaching the app through an unconfigured reverse proxy can share one rate-limit bucket. |
| **Readiness checks connectivity only** | `Connect()` and `Ping()` can succeed with an absent or incompatible `accounts` table. No schema provisioning or schema verification is present. |
| **Startup and shutdown handling are limited** | Early initialization errors return from `main()` without explicitly setting a failure exit code. The startup ping has no application-level deadline. There is no signal-driven graceful shutdown, and `log.Fatal` on listener failure skips deferred cleanup. |
| **Tracked session artifact** | `cookies.txt` contains a JWT-shaped `argus-id` entry available to repository readers. Its validity and originating environment are unknown. |
| **Default ORM logging can expose account data** | GORM’s default logger can render bound SQL values on failures or slow queries. This can include signup PII and password hashes. The application provides no parameter redaction configuration. |
| **Dependency and documentation drift** | `go.mod` marks directly imported `godotenv`, `x/crypto`, and GORM modules as indirect, while listing pgx as direct although application code uses it through the GORM driver. `signup.go` still has a TODO above the implemented handler. |
