"""Supabase persistence; HTTP handlers never return raw database rows."""

from math import ceil


class Repository:
    def __init__(self, client):
        self.client = client

    def rpc(self, name, params=None):
        data = self.client.rpc(name, params or {}).execute().data
        return data

    def one(self, table, column, value):
        rows = self.client.table(table).select("*").eq(column, value).limit(1).execute().data
        return rows[0] if rows else None

    def account(self, account_id):
        return self.one("accounts", "id", account_id)

    def account_by_email(self, email):
        return self.one("accounts", "email", email)

    def session(self, token_hash):
        return self.one("api_sessions", "token_hash", token_hash)

    def add_session(self, token_hash, account_id, expires_at):
        self.client.table("api_sessions").insert({
            "token_hash": token_hash, "account_id": account_id, "expires_at": expires_at,
        }).execute()

    def revoke_session(self, token_hash):
        self.client.table("api_sessions").delete().eq("token_hash", token_hash).execute()

    def register(self, params):
        result = self.rpc("arguss_register_account", params)
        return result[0] if isinstance(result, list) else result

    def create_admin(self, values):
        return self.client.table("accounts").insert({**values, "role": "admin"}).execute().data[0]

    def user(self, account_id):
        return self.one("account_summary", "id", account_id)

    def update_user(self, account_id, status):
        self.client.table("accounts").update({"status": status}).eq("id", account_id).execute()
        return self.user(account_id)

    def refresh_claims(self):
        self.rpc("arguss_refresh_claims")

    def redemption(self, claim_id):
        return self.one("redemption_summary", "id", claim_id)

    def request_redemption(self, params):
        result = self.rpc("arguss_request_redemption", params)
        row = result[0] if isinstance(result, list) else result
        return self.redemption(row["id"])

    def review_redemption(self, claim_id, admin_id, decision):
        self.rpc("arguss_review_claim", {
            "p_claim_id": claim_id, "p_admin_id": admin_id, "p_decision": decision,
        })
        return self.redemption(claim_id)

    def correlation(self, link_id):
        return self.one("account_link_summary", "id", link_id)

    def update_correlation(self, link_id, status):
        self.client.table("account_links").update({"status": status}).eq("id", link_id).execute()
        return self.correlation(link_id)

    def page(self, table, query, account_id=None):
        statement = self.client.table(table).select("*", count="exact")
        if account_id:
            statement = statement.eq("account_id", account_id)
        for key, column in (("riskLevel", "risk_level"), ("status", "status"), ("decision", "decision")):
            if query.get(key):
                statement = statement.eq(column, query[key])
        if query.get("search"):
            text = query["search"].replace("\\", "\\\\").replace("%", "\\%").replace("_", "\\_")
            statement = statement.ilike("search_text", f"%{text}%")
        start = (query["page"] - 1) * query["pageSize"]
        response = statement.order("created_at", desc=True).order("id", desc=True).range(
            start, start + query["pageSize"] - 1,
        ).execute()
        total = response.count or 0
        return {"data": response.data, "pagination": {
            "page": query["page"], "pageSize": query["pageSize"],
            "total": total, "totalPages": ceil(total / query["pageSize"]),
        }}

    def analytics(self):
        return self.rpc("arguss_analytics")


def user_json(row, include_risk=False):
    first, middle, last = (row.get(key, "") for key in ("first_name", "middle_names", "last_name"))
    result = {
        "id": row["id"], "name": row.get("name") or " ".join(filter(None, (first, middle, last))) or row["email"],
        "firstName": first, "lastName": last, "email": row["email"],
        "role": row["role"], "status": row["status"], "createdAt": row["created_at"],
        "redemptions": int(row.get("redemptions", 0)),
    }
    if middle:
        result["middleNames"] = middle
    if include_risk:
        result["riskLevel"] = row.get("risk_level", "unassessed")
    return result


def redemption_json(row, admin=False):
    decision = row["decision"]
    messages = {
        "approved": "Your coupon request is approved.",
        "rejected": "This request is not eligible for a coupon. Contact support if you need help.",
        "review": "Your request is saved and pending review. No discount has been applied yet.",
    }
    result = {"id": row["id"], "couponCode": row["requested_code"],
              "decision": decision, "message": messages[decision], "createdAt": row["created_at"]}
    if decision == "approved":
        result.update(grantedCode=row["coupon_code"], expiresAt=row["coupon_expires_at"])
    if admin:
        result.update(userId=row["account_id"], userName=row["user_name"], email=row["email"],
                      riskLevel=row["risk_level"], discount=float(row["discount"]))
    return result


def correlation_json(row):
    return {"id": row["id"], "accounts": row["accounts"], "riskLevel": row["risk_level"],
            "confidence": float(row["confidence"]), "evidence": row["evidence"],
            "status": row["status"], "createdAt": row["created_at"]}
