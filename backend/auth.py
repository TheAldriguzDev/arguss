"""Opaque, revocable sessions. Only token digests are saved in Supabase."""

from datetime import datetime, timedelta, timezone
from functools import wraps
from hashlib import sha256
from secrets import token_urlsafe

from flask import current_app, g, request

COOKIE = "arguss_session"


class ApiProblem(Exception):
    def __init__(self, status, code, message, fields=None):
        self.status, self.code, self.message, self.fields = status, code, message, fields
        super().__init__(message)


def now():
    return datetime.now(timezone.utc)


def iso(value):
    return value.isoformat(timespec="milliseconds").replace("+00:00", "Z")


def digest(token):
    return sha256(token.encode()).hexdigest()


def session_credentials():
    token = token_urlsafe(32)
    return token, digest(token), iso(now() + timedelta(hours=1))


def require_auth(admin=False):
    def decorate(handler):
        @wraps(handler)
        def authenticated(*args, **kwargs):
            header = request.headers.get("Authorization")
            if header:
                token = header[7:] if header.startswith("Bearer ") else ""
            else:
                token = request.cookies.get(COOKIE, "")
            if not token or len(token) > 256:
                raise ApiProblem(401, "UNAUTHENTICATED", "Please sign in.")
            repository = current_app.extensions["repository"]
            session = repository.session(digest(token))
            if not session or datetime.fromisoformat(session["expires_at"].replace("Z", "+00:00")) <= now():
                raise ApiProblem(401, "UNAUTHENTICATED", "Your session has expired. Please sign in.")
            account = repository.account(session["account_id"])
            if not account:
                raise ApiProblem(401, "UNAUTHENTICATED", "Please sign in.")
            if account["status"] != "active":
                raise ApiProblem(403, "FORBIDDEN", "This account is suspended.")
            if admin and account["role"] != "admin":
                raise ApiProblem(403, "FORBIDDEN", "Administrator access required.")
            g.account, g.token = account, token
            return handler(*args, **kwargs)
        return authenticated
    return decorate
