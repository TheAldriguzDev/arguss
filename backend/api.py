"""HTTP boundary shared by the customer pages and owner dashboard."""

import re
import time
from collections import defaultdict, deque
from urllib.parse import urlparse
from uuid import UUID, uuid4

from flask import Blueprint, current_app, g, jsonify, request
from postgrest.exceptions import APIError
from werkzeug.exceptions import HTTPException
from werkzeug.security import check_password_hash, generate_password_hash

from backend.auth import COOKIE, ApiProblem, digest, require_auth, session_credentials
from backend.repository import correlation_json, redemption_json, user_json

api = Blueprint("api", __name__, url_prefix="/api")
DUMMY_PASSWORD = generate_password_hash("unused-login-timing-placeholder")


def repo():
    return current_app.extensions["repository"]


def body(allowed, required=()):
    value = request.get_json(silent=True)
    if not isinstance(value, dict) or set(value) - set(allowed):
        raise ApiProblem(422, "VALIDATION_ERROR", "Invalid request fields.")
    if any(key not in value for key in required):
        raise ApiProblem(422, "VALIDATION_ERROR", "Required fields are missing.")
    return value


def text(value, field, minimum, maximum, fields):
    if not isinstance(value, str) or not minimum <= len(value.strip()) <= maximum:
        fields[field] = f"Enter {minimum}–{maximum} characters."
        return ""
    return value.strip()


def credentials(value, signup=False):
    fields = {}
    email = text(value.get("email"), "email", 3, 254, fields).lower()
    if not re.fullmatch(r"[^\s@]+@[^\s@]+\.[^\s@]+", email):
        fields["email"] = "Enter a valid email."
    password = value.get("password")
    if not isinstance(password, str) or not 8 <= len(password) <= 128:
        fields["password"] = "Use a password of 8–128 characters."
    result = {"email": email, "password": password}
    if signup:
        result["first_name"] = text(value.get("firstName"), "firstName", 1, 80, fields)
        result["last_name"] = text(value.get("lastName"), "lastName", 1, 80, fields)
        result["middle_names"] = text(value.get("middleNames", ""), "middleNames", 0, 160, fields)
    if fields:
        raise ApiProblem(422, "VALIDATION_ERROR", "Check the highlighted fields.", fields)
    return result


def valid_id(value):
    try:
        return str(UUID(value))
    except (ValueError, TypeError, AttributeError):
        raise ApiProblem(404, "NOT_FOUND", "Record not found.") from None


def require_record(row, message="Record not found."):
    if row is None:
        raise ApiProblem(404, "NOT_FOUND", message)
    return row


def query(allowed, extra=None):
    supported = {"page", "pageSize", "search", "riskLevel"} | set(allowed)
    if set(request.args) - supported or any(len(request.args.getlist(k)) != 1 for k in request.args):
        raise ApiProblem(422, "VALIDATION_ERROR", "Invalid query parameters.")
    q = {"page": 1, "pageSize": 10}
    for key, maximum in (("page", 1_000_000), ("pageSize", 100)):
        raw = request.args.get(key, str(q[key]))
        if not raw.isdecimal() or not 1 <= int(raw) <= maximum:
            raise ApiProblem(422, "VALIDATION_ERROR", "Invalid pagination.")
        q[key] = int(raw)
    q["search"] = request.args.get("search", "")
    if len(q["search"]) > 120:
        raise ApiProblem(422, "VALIDATION_ERROR", "Search is too long.")
    enums = {"riskLevel": {"unassessed", "low", "medium", "high"}, **(extra or {})}
    for key, values in enums.items():
        if key in request.args:
            if request.args[key] not in values:
                raise ApiProblem(422, "VALIDATION_ERROR", f"Invalid {key}.")
            q[key] = request.args[key]
    return q


def page_json(page, serialize):
    return {**page, "data": [serialize(row) for row in page["data"]]}


def session_response(token, expires_at, account_id, status=200):
    row = require_record(repo().user(account_id))
    response = jsonify(token=token, expiresAt=expires_at, user=user_json(row, row["role"] == "admin"))
    response.status_code = status
    response.set_cookie(COOKIE, token, max_age=3600, httponly=True, samesite="Lax",
                        secure=current_app.config["SESSION_COOKIE_SECURE"], path="/api")
    return response


@api.post("/auth/signup")
def signup():
    value = credentials(body({"email", "password", "firstName", "lastName", "middleNames"},
                             {"email", "password", "firstName", "lastName"}), signup=True)
    token, token_hash, expires_at = session_credentials()
    try:
        row = repo().register({
            "p_email": value["email"], "p_password_hash": generate_password_hash(value["password"]),
            "p_first_name": value["first_name"], "p_last_name": value["last_name"],
            "p_middle_names": value["middle_names"], "p_role": "customer",
            "p_token_hash": token_hash, "p_expires_at": expires_at,
            "p_browser_id": g.browser_id, "p_ip": request.remote_addr,
            "p_user_agent": request.headers.get("User-Agent", "")[:1024],
        })
    except APIError as error:
        if error.code == "23505":
            raise ApiProblem(409, "EMAIL_EXISTS", "An account with this email already exists.") from None
        raise
    return session_response(token, expires_at, row["id"], 201)


@api.post("/auth/login")
def login():
    value = credentials(body({"email", "password"}, {"email", "password"}))
    account = repo().account_by_email(value["email"])
    password_hash = (account or {}).get("password_hash") or DUMMY_PASSWORD
    matches = check_password_hash(password_hash, value["password"])
    if not account or not account.get("password_hash") or not matches:
        raise ApiProblem(401, "INVALID_CREDENTIALS", "Email or password is incorrect.")
    if account["status"] != "active":
        raise ApiProblem(403, "FORBIDDEN", "This account is suspended.")
    token, token_hash, expires_at = session_credentials()
    repo().add_session(token_hash, account["id"], expires_at)
    return session_response(token, expires_at, account["id"])


@api.get("/auth/me")
@require_auth()
def me():
    return user_json(require_record(repo().user(g.account["id"])), g.account["role"] == "admin")


@api.post("/auth/logout")
@require_auth()
def logout():
    repo().revoke_session(digest(g.token))
    response = current_app.response_class(status=204)
    response.delete_cookie(COOKIE, path="/api", samesite="Lax", secure=current_app.config["SESSION_COOKIE_SECURE"])
    return response


def redeem_input():
    # The customer form sends only an address. Older API clients may still
    # supply a promotion code; otherwise the server chooses the configured offer.
    value = body({"couponCode", "shippingAddress"}, {"shippingAddress"})
    fields = {}
    promotion_code = value.get("couponCode")
    if "couponCode" not in value:
        promotion_code = current_app.config.get("ARGUS_PROMOTION_CODE", "")
        if not re.fullmatch(r"[A-Z0-9-]{3,32}", promotion_code):
            raise ApiProblem(503, "INTERNAL_ERROR", "Coupon requests are not configured yet.")
    code = text(promotion_code, "couponCode", 3, 32, fields).upper()
    if not re.fullmatch(r"[A-Z0-9-]{3,32}", code):
        fields["couponCode"] = "Use 3–32 letters, numbers or hyphens."
    address = value.get("shippingAddress")
    required = {"line1", "city", "region", "postalCode", "country"}
    if not isinstance(address, dict) or set(address) != required:
        raise ApiProblem(422, "VALIDATION_ERROR", "Enter a complete shipping address.")
    result = {}
    for key, minimum, maximum in (("line1",3,120),("city",2,80),("region",2,80),("postalCode",3,20),("country",2,2)):
        result[key] = text(address.get(key), f"shippingAddress.{key}", minimum, maximum, fields)
    result["country"] = result["country"].upper()
    patterns = {"US": r"\d{5}(?:-\d{4})?", "CA": r"[A-Z]\d[A-Z] ?\d[A-Z]\d",
                "GB": r"(?:[A-Z]{1,2}\d[A-Z\d]? ?\d[A-Z]{2}|GIR ?0AA)"}
    if result["country"] not in patterns:
        fields["shippingAddress.country"] = "Choose US, CA or GB."
    elif not re.fullmatch(patterns[result["country"]], result["postalCode"].upper()):
        fields["shippingAddress.postalCode"] = "Enter a valid postal code for this country."
    if fields:
        raise ApiProblem(422, "VALIDATION_ERROR", "Check the highlighted fields.", fields)
    return code, result


@api.post("/redemptions")
@require_auth()
def redeem():
    code, address = redeem_input()
    repo().refresh_claims()
    row = repo().request_redemption({
        "p_account_id": g.account["id"], "p_code": code, "p_address": address,
        "p_browser_id": g.browser_id, "p_ip": request.remote_addr,
        "p_user_agent": request.headers.get("User-Agent", "")[:1024],
    })
    return redemption_json(row), 201


@api.get("/redemptions")
@require_auth()
def my_redemptions():
    repo().refresh_claims()
    return page_json(repo().page("redemption_summary", query(set()), g.account["id"]), redemption_json)


@api.get("/redemptions/<claim_id>")
@require_auth()
def redemption(claim_id):
    repo().refresh_claims()
    row = repo().redemption(valid_id(claim_id))
    if not row or row["account_id"] != g.account["id"]:
        raise ApiProblem(404, "NOT_FOUND", "Redemption not found.")
    return redemption_json(row)


@api.get("/admin/users")
@require_auth(admin=True)
def users():
    return page_json(repo().page("account_summary", query({"status"}, {"status": {"active", "suspended"}})),
                     lambda row: user_json(row, True))


@api.get("/admin/users/<account_id>")
@require_auth(admin=True)
def user(account_id):
    return user_json(require_record(repo().user(valid_id(account_id)), "Account not found."), True)


@api.patch("/admin/users/<account_id>")
@require_auth(admin=True)
def update_user(account_id):
    account_id = valid_id(account_id)
    status = body({"status"}, {"status"})["status"]
    if status not in ("active", "suspended"):
        raise ApiProblem(422, "VALIDATION_ERROR", "Invalid account status.")
    require_record(repo().user(account_id), "Account not found.")
    if account_id == g.account["id"] and status == "suspended":
        raise ApiProblem(403, "FORBIDDEN", "You cannot suspend your own account.")
    return user_json(repo().update_user(account_id, status), True)


@api.get("/admin/users/<account_id>/risk")
@require_auth(admin=True)
def risk(account_id):
    row = require_record(repo().user(valid_id(account_id)), "Account not found.")
    return {"userId": row["id"], "riskLevel": row["risk_level"], "assessedAt": row["created_at"],
            "summary": "This account has not been assessed yet." if row["risk_level"] == "unassessed"
            else "Risk is based on stored check results. Shared attributes alone do not prove abuse."}


@api.get("/admin/redemptions")
@require_auth(admin=True)
def redemptions():
    repo().refresh_claims()
    q = query({"decision"}, {"decision": {"approved", "rejected", "review"}})
    return page_json(repo().page("redemption_summary", q), lambda row: redemption_json(row, True))


@api.patch("/admin/redemptions/<claim_id>")
@require_auth(admin=True)
def review_redemption(claim_id):
    decision = body({"decision"}, {"decision"})["decision"]
    if decision not in ("approved", "rejected"):
        raise ApiProblem(422, "VALIDATION_ERROR", "Choose approve or reject.")
    return redemption_json(repo().review_redemption(valid_id(claim_id), g.account["id"], decision), True)


@api.get("/admin/correlations")
@require_auth(admin=True)
def correlations():
    return page_json(repo().page("account_link_summary", query(set())), correlation_json)


@api.patch("/admin/correlations/<link_id>")
@require_auth(admin=True)
def update_correlation(link_id):
    link_id = valid_id(link_id)
    status = body({"status"}, {"status"})["status"]
    if status not in ("open", "dismissed"):
        raise ApiProblem(422, "VALIDATION_ERROR", "Invalid correlation status.")
    require_record(repo().correlation(link_id), "Correlation not found.")
    return correlation_json(repo().update_correlation(link_id, status))


@api.get("/admin/analytics")
@require_auth(admin=True)
def analytics():
    if request.args:
        raise ApiProblem(422, "VALIDATION_ERROR", "No query parameters are accepted.")
    repo().refresh_claims()
    return repo().analytics()


def register_api(app):
    attempts = defaultdict(deque)

    @app.before_request
    def prepare_request():
        g.request_id = str(uuid4())
        try:
            g.browser_id = str(UUID(request.cookies.get("arguss_browser", "")))
        except ValueError:
            g.browser_id = str(uuid4())
        if not request.path.startswith("/api/"):
            return None
        if request.path != "/api/health" and not app.config["BACKEND_READY"]:
            raise ApiProblem(503, "INTERNAL_ERROR", "Backend database access is not configured.")
        if request.method not in ("GET", "HEAD", "OPTIONS"):
            origin = request.headers.get("Origin")
            if origin and urlparse(origin).netloc != request.host:
                raise ApiProblem(403, "FORBIDDEN", "Request origin is not allowed.")
        if request.path in ("/api/auth/signup", "/api/auth/login"):
            limit = app.config["AUTH_RATE_LIMIT"]
            if limit:
                current = time.monotonic()
                key = request.remote_addr
                if len(attempts) > 2048:
                    for old in list(attempts):
                        if not attempts[old] or attempts[old][-1] < current - 60:
                            del attempts[old]
                recent = attempts[key]
                while recent and recent[0] < current - 60:
                    recent.popleft()
                if len(recent) >= limit:
                    raise ApiProblem(429, "RATE_LIMITED", "Too many attempts. Try again shortly.")
                recent.append(current)

    @app.after_request
    def protect_response(response):
        response.headers["Cache-Control"] = "no-store"
        response.headers["X-Request-ID"] = g.get("request_id", "")
        if g.get("browser_id") and request.cookies.get("arguss_browser") != g.browser_id:
            response.set_cookie("arguss_browser", g.browser_id, max_age=180*86400, httponly=True,
                                samesite="Lax", secure=app.config["SESSION_COOKIE_SECURE"], path="/")
        return response

    @app.errorhandler(ApiProblem)
    def problem(error):
        value = {"code": error.code, "message": error.message, "requestId": g.get("request_id", str(uuid4()))}
        if error.fields:
            value["fields"] = error.fields
        response = jsonify(error=value)
        response.status_code = error.status
        if error.status == 429:
            response.headers["Retry-After"] = "60"
        if error.status == 401 and error.code == "UNAUTHENTICATED":
            response.delete_cookie(COOKIE, path="/api")
        return response

    @app.errorhandler(APIError)
    def database_error(error):
        mapped = {"42501": (403, "FORBIDDEN", "Operation not permitted."),
                  "P0002": (404, "NOT_FOUND", "Record not found."),
                  "22023": (409, "CONFLICT", "This request has already been resolved."),
                  "23505": (409, "CONFLICT", "The record already exists.")}
        status, code, message = mapped.get(error.code, (500, "INTERNAL_ERROR", "Unable to save or load data. Please retry."))
        app.logger.error("Request %s: database error %s", g.get("request_id"), error.code)
        return problem(ApiProblem(status, code, message))

    @app.errorhandler(Exception)
    def unexpected(error):
        if isinstance(error, HTTPException):
            return problem(ApiProblem(error.code, "NOT_FOUND" if error.code == 404 else "VALIDATION_ERROR", error.name))
        app.logger.error("Request %s failed: %s", g.get("request_id"), type(error).__name__)
        return problem(ApiProblem(500, "INTERNAL_ERROR", "Something went wrong. Please retry."))

    app.register_blueprint(api)
