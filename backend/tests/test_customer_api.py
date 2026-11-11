"""Customer contract checks use a fake repository; no Supabase data is touched."""

import unittest
from datetime import timedelta
from unittest.mock import MagicMock

from flask import Flask

from backend.api import register_api
from backend.auth import COOKIE, digest, iso, now


class CustomerApiTests(unittest.TestCase):
    def setUp(self):
        self.app = Flask(__name__)
        self.app.config.update(
            TESTING=True,
            BACKEND_READY=True,
            AUTH_RATE_LIMIT=0,
            SESSION_COOKIE_SECURE=False,
            ARGUS_PROMOTION_CODE="WELCOME20",
        )
        self.repository = MagicMock()
        self.app.extensions["repository"] = self.repository
        register_api(self.app)
        self.client = self.app.test_client()
        self.client.set_cookie(COOKIE, "test-session", path="/api")
        self.repository.session.return_value = {
            "account_id": "test-account",
            "expires_at": iso(now() + timedelta(hours=1)),
        }
        self.repository.account.return_value = {
            "id": "test-account", "status": "active", "role": "customer",
        }
        self.row = {
            "id": "test-claim", "requested_code": "WELCOME20",
            "decision": "review", "created_at": "2026-11-11T17:00:00.000Z",
            "coupon_code": "SERVER-GRANTED", "coupon_expires_at": "2026-11-18T17:00:00.000Z",
        }
        self.repository.request_redemption.return_value = self.row
        self.address = {"line1": "123 Oak Street", "city": "Chicago", "region": "IL",
                        "postalCode": "60607", "country": "US"}

    def test_signup_sets_http_only_cookie_and_profile_restores_without_bearer(self):
        self.repository.register.return_value = {"id": "test-account"}
        self.repository.user.return_value = {
            "id": "test-account", "first_name": "Jordan", "last_name": "Lee",
            "email": "jordan@example.com", "role": "customer", "status": "active",
            "created_at": "2026-11-11T17:00:00.000Z", "redemptions": 0,
        }
        response = self.client.post("/api/auth/signup", json={
            "firstName": "Jordan", "lastName": "Lee",
            "email": "jordan@example.com", "password": "ExamplePass123!",
        })
        self.assertEqual(response.status_code, 201)
        cookie = self.client.get_cookie(COOKIE, path="/api")
        self.assertTrue(cookie.http_only)
        self.assertEqual(cookie.value, response.json["token"])
        self.assertIn("expiresAt", response.json)
        profile = self.client.get("/api/auth/me")
        self.assertEqual(profile.status_code, 200)
        self.assertEqual(profile.json, response.json["user"])
        self.assertNotIn("riskLevel", profile.json)
        self.repository.session.assert_called_with(digest(cookie.value))

    def test_address_only_request_uses_server_promotion_and_cookie(self):
        response = self.client.post("/api/redemptions", json={"shippingAddress": self.address})
        self.assertEqual(response.status_code, 201)
        self.assertEqual(response.json["decision"], "review")
        self.repository.session.assert_called_once_with(digest("test-session"))
        values = self.repository.request_redemption.call_args.args[0]
        self.assertEqual(values["p_code"], "WELCOME20")
        self.assertEqual(values["p_account_id"], "test-account")
        self.assertEqual(values["p_address"], self.address)

    def test_legacy_client_can_still_supply_promotion(self):
        self.app.config["ARGUS_PROMOTION_CODE"] = ""
        response = self.client.post("/api/redemptions", json={
            "shippingAddress": self.address, "couponCode": "another20",
        })
        self.assertEqual(response.status_code, 201)
        self.assertEqual(self.repository.request_redemption.call_args.args[0]["p_code"], "ANOTHER20")

    def test_missing_server_promotion_does_not_write_a_claim(self):
        self.app.config["ARGUS_PROMOTION_CODE"] = ""
        response = self.client.post("/api/redemptions", json={"shippingAddress": self.address})
        self.assertEqual(response.status_code, 503)
        self.repository.request_redemption.assert_not_called()

    def test_invalid_postal_code_returns_field_details(self):
        self.address["postalCode"] = "invalid"
        response = self.client.post("/api/redemptions", json={"shippingAddress": self.address})
        self.assertEqual(response.status_code, 422)
        self.assertIn("shippingAddress.postalCode", response.json["error"]["fields"])
        self.repository.request_redemption.assert_not_called()

    def test_only_approval_returns_an_issued_code(self):
        for decision in ("approved", "rejected", "review"):
            with self.subTest(decision=decision):
                self.row["decision"] = decision
                response = self.client.post("/api/redemptions", json={"shippingAddress": self.address})
                self.assertEqual(response.status_code, 201)
                self.assertEqual(response.json["couponCode"], "WELCOME20")
                self.assertEqual("grantedCode" in response.json, decision == "approved")
                self.assertEqual("expiresAt" in response.json, decision == "approved")

    def test_expired_cookie_is_rejected_and_removed(self):
        self.repository.session.return_value["expires_at"] = iso(now() - timedelta(seconds=1))
        response = self.client.post("/api/redemptions", json={"shippingAddress": self.address})
        self.assertEqual(response.status_code, 401)
        self.assertEqual(response.json["error"]["code"], "UNAUTHENTICATED")
        self.assertIsNone(self.client.get_cookie(COOKIE, path="/api"))
        self.repository.request_redemption.assert_not_called()

    def test_cookie_logout_revokes_session_and_returns_empty_response(self):
        response = self.client.post("/api/auth/logout")
        self.assertEqual(response.status_code, 204)
        self.assertEqual(response.data, b"")
        self.repository.revoke_session.assert_called_once_with(digest("test-session"))
        self.assertIsNone(self.client.get_cookie(COOKIE, path="/api"))


if __name__ == "__main__":
    unittest.main()
