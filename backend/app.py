import os
from pathlib import Path

import click
from dotenv import load_dotenv
from flask import Flask
from postgrest.exceptions import APIError
from supabase import create_client

from backend.db import DatabaseCheckError, check_database
from backend.repository import Repository
from backend.api import credentials, register_api
from backend.auth import ApiProblem
from werkzeug.security import generate_password_hash


def create_app() -> Flask:
    load_dotenv(Path(__file__).with_name(".env"))
    backend_key = os.environ.get("SUPABASE_SECRET_KEY")
    key = backend_key or os.environ.get("SUPABASE_KEY")
    missing = []
    if not os.environ.get("SUPABASE_URL"):
        missing.append("SUPABASE_URL")
    if not key:
        missing.append("SUPABASE_SECRET_KEY (or SUPABASE_KEY for setup only)")
    if missing:
        raise RuntimeError(f"Missing environment variables: {', '.join(missing)}")
    if backend_key and not backend_key.startswith("sb_secret_"):
        raise RuntimeError("SUPABASE_SECRET_KEY must contain a backend sb_secret_ key.")

    app = Flask(__name__)
    # Select an existing promotion on the server; the customer never chooses it.
    app.config.update(
        ARGUS_PROMOTION_CODE=os.environ.get("ARGUS_PROMOTION_CODE", "").strip().upper(),
        AUTH_RATE_LIMIT=20,
        MAX_CONTENT_LENGTH=65536,
        BACKEND_READY=bool(backend_key),
        SESSION_COOKIE_SECURE=os.environ.get("COOKIE_SECURE", "false").lower() == "true",
    )
    app.extensions["supabase"] = create_client(
        os.environ["SUPABASE_URL"],
        key,
    )
    app.extensions["repository"] = Repository(app.extensions["supabase"])
    register_api(app)

    @app.get("/api/health")
    @app.get("/health")
    def health():
        return {"service": "arguss", "status": "ok"}

    @app.cli.command("create-admin")
    @click.option("--email", prompt=True)
    @click.option("--password", prompt=True, hide_input=True, confirmation_prompt=True)
    @click.option("--first-name", default="Project")
    @click.option("--last-name", default="Owner")
    def create_admin(email, password, first_name, last_name):
        """Create an owner account; prompts for a private password."""
        if not backend_key:
            raise click.ClickException("Add SUPABASE_SECRET_KEY to backend/.env first.")
        try:
            values = credentials({"email": email, "password": password,
                                  "firstName": first_name, "lastName": last_name}, signup=True)
            values["password_hash"] = generate_password_hash(values.pop("password"))
            app.extensions["repository"].create_admin(values)
        except ApiProblem as error:
            raise click.ClickException(error.message) from None
        except APIError as error:
            raise click.ClickException("Email already exists." if error.code == "23505"
                                       else "Could not create owner account.") from None
        click.echo("Owner account created. Sign in through the website.")

    @app.cli.command("check-db")
    def check_db():
        """Insert, read back and delete a temporary database verification row."""
        if not backend_key:
            raise click.ClickException(
                "Add SUPABASE_SECRET_KEY to .env before checking backend database access."
            )
        try:
            check_database(app.extensions["supabase"])
        except DatabaseCheckError as error:
            raise click.ClickException(str(error)) from error
        except APIError as error:
            if error.code == "PGRST205":
                raise click.ClickException(
                    "Verification table is missing. Apply database/migrations/20261111172230_connection_check.sql once."
                ) from error
            raise click.ClickException(
                f"Supabase rejected the check ({error.code}). "
                "Verify the backend key and apply database/migrations/20261111172230_connection_check.sql."
            ) from error
        except Exception as error:
            # Do not print exception details that could contain configuration.
            raise click.ClickException(
                f"Database check could not complete ({type(error).__name__})."
            ) from error
        click.echo("Supabase insert/read/delete check passed; temporary row removed.")

    return app


if __name__ == "__main__":
    create_app().run()
