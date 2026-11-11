# Argus REST integration agreement

Version 1.2. Base URL `/api`. JSON over HTTPS in production. All timestamps are UTC ISO 8601, IDs are opaque strings, money is USD decimal units, confidence and rates are percentages (0–100). Enum values are lowercase and case-sensitive. Frontend mock definitions are in `fe/src/types/` (grouped by domain); the types below are the normative wire shapes. No backend is implemented.

## Authentication and security

Send `Authorization: Bearer <token>` on authenticated endpoints. Login/signup return a one-hour opaque session token; logout revokes it. Customer sessions can redeem coupons and retrieve their profile. Admin sessions additionally access all `/admin` endpoints. Production must verify role server-side; hiding UI is insufficient. Customers must never receive risk scores, evidence, linked identities, abuse rules, or internal rejection reasons. Passwords must never appear in responses or logs. Production clients should keep tokens in memory (the demo uses browser session storage). CORS, TLS, rate limiting, password hashing, and session revocation are backend responsibilities. No fingerprint collection is required.

## Shared interfaces

```ts
export type Decision = 'approved' | 'rejected' | 'review';
export type RiskLevel = 'low' | 'medium' | 'high';
export type Role = 'admin' | 'customer';
export interface User { id: string; name: string; firstName: string; lastName: string; middleNames?: string; email: string; role: Role; status: 'active' | 'suspended'; createdAt: string; redemptions: number; riskLevel: RiskLevel }
export type PublicUser = Omit<User, 'riskLevel'>;
export interface Credentials { email: string; password: string }
export interface SignupRequest extends Credentials { firstName: string; lastName: string; middleNames?: string }
export interface Session { token: string; user: User; expiresAt: string }
export interface ShippingAddress { line1: string; city: string; region: string; postalCode: string; country: string }
export interface RedeemRequest { shippingAddress: ShippingAddress }
export interface CustomerRedemption { id: string; couponCode?: string; decision: Decision; message: string; createdAt: string }
export interface Redemption extends CustomerRedemption { userId: string; userName: string; email: string; riskLevel: RiskLevel; discount: number }
export interface Correlation { id: string; accounts: {id:string; name:string; email:string}[]; riskLevel: RiskLevel; confidence:number; evidence:{type:'shipping_address'|'ip_address'|'redemption_pattern'; description:string}[]; status:'open'|'dismissed'; createdAt:string }
export interface ListQuery { page?:number; pageSize?:number; search?:string; riskLevel?:RiskLevel; status?:'active'|'suspended'; decision?:Decision }
export interface Page<T> { data:T[]; pagination:{page:number; pageSize:number; total:number; totalPages:number} }
export interface Analytics { totalUsers:number; activeUsers:number; couponRedemptions:number; suspectedAbuse:number; rejectionRate:number; series:{date:string; approved:number; rejected:number; review:number}[]; decisions:{name:Decision; value:number}[] }
export interface RiskAssessment { userId:string; riskLevel:RiskLevel; assessedAt:string; summary:string }
export interface ApiErrorBody { error:{code:'UNAUTHENTICATED'|'FORBIDDEN'|'VALIDATION_ERROR'|'INVALID_CREDENTIALS'|'EMAIL_EXISTS'|'NOT_FOUND'|'RATE_LIMITED'|'INTERNAL_ERROR'; message:string; fields?:Record<string,string>; requestId:string} }
```

**Privacy refinement:** Customer authentication and `/auth/me` use `PublicUser` and a `PublicSession = Omit<Session,'user'> & {user:PublicUser}`. Admin responses use `User`. Client types must discriminate on role and must not assume customer risk data exists.

## Errors and HTTP semantics

Every non-2xx response has the shared error envelope, never HTML. Example invalid request (422):
```json
{"error":{"code":"VALIDATION_ERROR","message":"Check the highlighted fields.","fields":{"email":"Enter a valid email."},"requestId":"req_9b13"}}
```
Common failures on every authenticated endpoint: 401 `UNAUTHENTICATED` (missing, expired, revoked token), 403 `FORBIDDEN` (wrong role or suspended account), 429 `RATE_LIMITED` (Retry-After seconds header), 500 `INTERNAL_ERROR` (generic message). Example:
```json
{"error":{"code":"UNAUTHENTICATED","message":"Your session has expired. Please sign in.","requestId":"req_9b14"}}
```
403 example: `{"error":{"code":"FORBIDDEN","message":"Administrator access required.","requestId":"req_9b15"}}`. 500 example: `{"error":{"code":"INTERNAL_ERROR","message":"Something went wrong. Please try again.","requestId":"req_9b16"}}`. 429 example: `{"error":{"code":"RATE_LIMITED","message":"Too many requests. Try again shortly.","requestId":"req_9b17"}}`.

Clients show field errors inline, preserve input on failure, clear sessions on 401, show access denied on 403, and permit retry for network/5xx failures. Coupon rejection and abuse decisions are successful domain results (201), never authentication or transport errors. Internal abuse reasons remain admin-only. Do not automatically retry redemption POST requests.

## Authentication endpoints

### POST /auth/signup
Public. Body `SignupRequest`: `{"firstName":"Jordan","lastName":"Lee","middleNames":"Morgan Taylor","email":"jordan@example.com","password":"SafePass123!"}`. Trim firstName and lastName (required, 1–80 characters each); middleNames is an optional string containing all additional given names (maximum 160 characters), omitted or empty when absent. Preserve Unicode letters, spaces, apostrophes and hyphens; do not infer name components from spaces. Return `name` as a display name composed of firstName, nonempty middleNames, and lastName in that order, separated by spaces. Return the individual name fields on user responses, omitting middleNames when absent. The legacy signup `name` field is no longer accepted. Normalize email to lowercase, valid email up to 254 characters; password 8–128 characters. Server always assigns customer role; no role property accepted.

201 response `PublicSession` (registration does not issue a coupon):
```json
{"token":"session_42","expiresAt":"2026-11-11T18:00:00.000Z","user":{"id":"usr_42","name":"Jordan Morgan Taylor Lee","email":"jordan@example.com","role":"customer","status":"active","createdAt":"2026-11-11T17:00:00.000Z","redemptions":0,"firstName":"Jordan","lastName":"Lee","middleNames":"Morgan Taylor"}}
```
422 uses validation envelope. 409: `{"error":{"code":"EMAIL_EXISTS","message":"An account with this email already exists.","requestId":"req_12"}}`. No partial account creation on failure.

### POST /auth/login
Public. Body `Credentials`: `{"email":"admin@argus.dev","password":"ArgusDemo123!"}`. 200 returns Session for admin or PublicSession for customer, same shape as signup with matching user role. Admin user example: `{"id":"usr_admin","name":"Alex Morgan","email":"admin@argus.dev","role":"admin","status":"active","createdAt":"2026-10-01T00:00:00.000Z","redemptions":0,"riskLevel":"low","firstName":"Alex","lastName":"Morgan"}`. 401: `{"error":{"code":"INVALID_CREDENTIALS","message":"Email or password is incorrect.","requestId":"req_13"}}`. 422 malformed input; 403 suspended user. Demo credentials above are seeded; registered accounts exist for the current demo session only.

### GET /auth/me
Authenticated; no body. 200 `PublicUser | User` (role-based shape as above). 401 if session invalid. Called on application restoration to verify token and current account state.

### POST /auth/logout
Authenticated; no body. 204, empty response. Revokes current token. Client clears its session even if request fails.

## Coupon redemption

### POST /redemptions
Authenticated active customer or admin. Body `RedeemRequest`:
```json
{"shippingAddress":{"line1":"123 Oak Street","city":"Chicago","region":"IL","postalCode":"60607","country":"US"}}
```
The customer submits only shipping information. No coupon code is accepted in the request. Submitting this form triggers the eligibility check; signup alone never issues a coupon. For an approved decision the backend selects the promotion and returns an issued code. For review/rejected decisions it returns no `couponCode` property. No internal risk signals are returned. Required address strings: line1 3–120, city 2–80, region 2–80, postalCode 3–20; country ISO 3166-1 alpha-2. Backend validates applicable country formats. 201 `CustomerRedemption`:
```json
{"id":"rdm_1049","couponCode":"ARGUS-8C3E21A9F240","decision":"approved","message":"Your request was approved. Your coupon code is ready.","createdAt":"2026-11-11T17:03:00.000Z"}
```
Rejected (including internally detected abuse):
```json
{"id":"rdm_1050","decision":"rejected","message":"This request is not eligible for a coupon. Contact support if you believe this is incorrect.","createdAt":"2026-11-11T17:04:00.000Z"}
```
Review:
```json
{"id":"rdm_1051","decision":"review","message":"Your redemption is pending review. No discount has been applied yet.","createdAt":"2026-11-11T17:05:00.000Z"}
```
422 invalid fields; 401/403/429/500 as shared. A rejected coupon does not sign out the user. The local adapter uses internal low/medium/high-risk account fixtures for approved/review/rejected results. These fixtures are not production fraud logic. Registration validation errors remain 422; coupon rejection is a successful decision response with status 201. Codes are returned only after an approved form submission.

## Admin pagination and filters

All endpoints below require admin role. GET requests have no body. List endpoints accept `page` (integer ≥1, default 1), `pageSize` (1–100, default 10), `search` (case-insensitive substring, max 120), and `riskLevel` enum. Users also accept `status`; redemptions accept `decision`. Correlations accept search/risk only. Unsupported or malformed parameters: 422 shared envelope. Stable newest-first ordering, ID as tie-breaker. Page beyond end returns empty data. `total` is count after filters, `totalPages` is ceiling(total/pageSize), including 0 for empty data. Response type `Page<T>`.

### GET /admin/users?page=1&pageSize=10&search=maya&riskLevel=low&status=active
Purpose: searchable account directory. 200 `Page<User>`:
```json
{"data":[{"id":"usr_001","name":"Maya Chen","email":"maya.chen@gmail.com","role":"customer","status":"active","createdAt":"2026-11-10T09:00:00.000Z","redemptions":3,"riskLevel":"low","firstName":"Maya","lastName":"Chen"}],"pagination":{"page":1,"pageSize":10,"total":1,"totalPages":1}}
```

### GET /admin/users/:id
Purpose: account details. 200 `User`, same item shape above. 404: `{"error":{"code":"NOT_FOUND","message":"Account not found.","requestId":"req_14"}}`.

### PATCH /admin/users/:id
Purpose: suspend/reactivate. Request interface `UpdateUserRequest {status:'active'|'suspended'}`. Body `{"status":"suspended"}`. 200 User with updated status; 404 same as GET; 422 invalid status; 403 cannot suspend own admin account. Changes immediately affect authentication eligibility. No body fields other than status are accepted.

### GET /admin/users/:id/risk
Purpose: admin risk summary. 200 `RiskAssessment`:
```json
{"userId":"usr_001","riskLevel":"low","assessedAt":"2026-11-11T17:00:00.000Z","summary":"No unusual account activity detected."}
```
High risk summary example: `Multiple account associations require investigation.` 404 account missing. This assessment is informational and separate from a coupon decision. Customer endpoints never return it.

### GET /admin/redemptions?page=1&pageSize=10&decision=rejected&riskLevel=high
Purpose: redemption history. 200 `Page<Redemption>`:
```json
{"data":[{"id":"rdm_1042","couponCode":"WELCOME20","decision":"rejected","message":"This request is not eligible for a coupon. Contact support if you believe this is incorrect.","createdAt":"2026-11-11T16:42:00.000Z","userId":"usr_002","userName":"James Wilson","email":"james.w@gmail.com","riskLevel":"high","discount":20}],"pagination":{"page":1,"pageSize":10,"total":1,"totalPages":1}}
```
The couponCode property is omitted when no code was issued; the admin table displays “Not issued”. Historical attempts involving existing codes can retain their code. Search matches coupon, redemption ID, name or email. Risk is admin context; approval can still coexist with a non-low risk level.

### GET /admin/correlations?page=1&pageSize=10&riskLevel=high
Purpose: investigate account links; 200 `Page<Correlation>`:
```json
{"data":[{"id":"cor_01","accounts":[{"id":"usr_002","name":"James Wilson","email":"james.w@gmail.com"},{"id":"usr_003","name":"Jamie Wilson","email":"jamie.w@outlook.com"}],"riskLevel":"high","confidence":96,"evidence":[{"type":"shipping_address","description":"Same normalized shipping address"},{"type":"ip_address","description":"Shared network across 4 sessions"}],"status":"open","createdAt":"2026-11-11T15:00:00.000Z"}],"pagination":{"page":1,"pageSize":10,"total":1,"totalPages":1}}
```
Evidence describes observed associations, not proof of abuse. Never expose raw IP addresses or secret detection thresholds. Search matches account name or email.

### PATCH /admin/correlations/:id
Purpose: dismiss or reopen a link. Request interface `UpdateCorrelationRequest {status:'open'|'dismissed'}`. Body `{"status":"dismissed"}`. 200 Correlation with updated status. 404 `NOT_FOUND` with message `Correlation not found.`; 422 invalid status. This changes investigation status only; it does not alter account status or historical decisions.

### GET /admin/analytics
Purpose: lifetime overview KPIs and daily series for the most recent 14 UTC calendar days. No query/body. 200 `Analytics`:
```json
{"totalUsers":12846,"activeUsers":10284,"couponRedemptions":38291,"suspectedAbuse":148,"rejectionRate":4.8,"series":[{"date":"2026-11-11","approved":1240,"rejected":60,"review":25}],"decisions":[{"name":"approved","value":35228},{"name":"rejected","value":1838},{"name":"review","value":1225}]}
```
Series example abbreviated to one day; actual response includes every day, zero-filled. Total users includes suspended users; active users have active status. Suspected abuse counts high-risk accounts; rejection rate = rejected / total redemptions ×100, 0 for no redemptions. Decisions are lifetime counts and sum to couponRedemptions. Analytics reflects successful state changes on subsequent fetch. 401/403/429/500 shared errors.

## Integration notes

All API operations are centralized in `fe/src/services/api.ts`. Replace the adapter there with fetch calls, preserve methods and wire types. Mock delays simulate latency; errors use `ApiError` with status and shared body. Demo data is synthetic. Do not deploy demo credentials or fixture decision rules as production behavior. No payment processing, email delivery, fingerprinting, password reset, or backend implementation is included.
