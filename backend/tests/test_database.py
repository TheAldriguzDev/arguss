import os
import unittest
from types import SimpleNamespace
from unittest.mock import MagicMock, patch
from uuid import UUID

from postgrest.exceptions import APIError

from backend.app import create_app
from backend.db import CHECK_TABLE, DatabaseCheckError, check_database

PROBE_ID = "11111111-1111-4111-8111-111111111111"
RECORD = {"id": PROBE_ID, "payload": "arguss-connectivity-check"}


class DatabaseCheckTests(unittest.TestCase):
    def setUp(self):
        self.client = MagicMock()
        self.table = self.client.table.return_value
        self.read = self.table.select.return_value.eq.return_value.execute
        self.read.side_effect = [SimpleNamespace(data=[RECORD]), SimpleNamespace(data=[])]
        self.uuid_patch = patch("backend.db.uuid4", return_value=UUID(PROBE_ID))
        self.uuid_patch.start()
        self.addCleanup(self.uuid_patch.stop)

    def assert_scoped_cleanup(self):
        self.client.table.assert_called_with(CHECK_TABLE)
        self.table.delete.return_value.eq.assert_called_once_with("id", PROBE_ID)
        self.table.delete.return_value.eq.return_value.execute.assert_called_once()

    def test_round_trip_and_cleanup(self):
        check_database(self.client)
        self.table.insert.assert_called_once_with(RECORD)
        self.assert_scoped_cleanup()

    def test_bad_read_still_cleans_up(self):
        self.read.side_effect = [SimpleNamespace(data=[])]
        with self.assertRaisesRegex(DatabaseCheckError, "read back correctly"):
            check_database(self.client)
        self.assert_scoped_cleanup()

    def test_interrupted_insert_still_attempts_cleanup(self):
        self.table.insert.return_value.execute.side_effect = RuntimeError("lost response")
        with self.assertRaisesRegex(RuntimeError, "lost response"):
            check_database(self.client)
        self.assert_scoped_cleanup()

    def test_silent_delete_failure_is_detected(self):
        self.read.side_effect = [SimpleNamespace(data=[RECORD]), SimpleNamespace(data=[RECORD])]
        with self.assertRaisesRegex(DatabaseCheckError, "Cleanup did not remove"):
            check_database(self.client)


class BackendConfigurationTests(unittest.TestCase):
    def make_app(self, secret_key=None):
        env = {"SUPABASE_URL": "https://example.supabase.co", "SUPABASE_KEY": "sb_publishable_test"}
        if secret_key:
            env["SUPABASE_SECRET_KEY"] = secret_key
        with patch.dict(os.environ, env, clear=True), patch("backend.app.load_dotenv"), patch("backend.app.create_client") as factory:
            app = create_app()
        return app, factory

    def test_publishable_key_cannot_run_database_check(self):
        app, factory = self.make_app()
        result = app.test_cli_runner().invoke(args=["check-db"])
        self.assertNotEqual(result.exit_code, 0)
        self.assertIn("Add SUPABASE_SECRET_KEY", result.output)
        factory.return_value.table.assert_not_called()

    def test_backend_key_wins_and_health_does_not_query_database(self):
        app, factory = self.make_app("sb_secret_test")
        factory.assert_called_once_with("https://example.supabase.co", "sb_secret_test")
        self.assertEqual(app.test_client().get("/health").status_code, 200)
        factory.return_value.table.assert_not_called()

    def test_api_errors_do_not_expose_credentials(self):
        app, _ = self.make_app("sb_secret_test")
        error = APIError({"code": "42501", "message": "private sb_secret_test", "hint": None, "details": None})
        with patch("backend.app.check_database", side_effect=error):
            result = app.test_cli_runner().invoke(args=["check-db"])
        self.assertNotEqual(result.exit_code, 0)
        self.assertIn("42501", result.output)
        self.assertNotIn("sb_secret_test", result.output)


if __name__ == "__main__":
    unittest.main()
