from uuid import uuid4

from supabase import Client

CHECK_TABLE = "arguss_connection_checks"


class DatabaseCheckError(RuntimeError):
    pass


def check_database(client: Client) -> None:
    """Verify a real insert/read and remove only this run's temporary row."""
    # Fail before writing if the verification table is missing or inaccessible.
    client.table(CHECK_TABLE).select("id").limit(1).execute()
    record = {"id": str(uuid4()), "payload": "arguss-connectivity-check"}

    try:
        client.table(CHECK_TABLE).insert(record).execute()
        response = (
            client.table(CHECK_TABLE)
            .select("id,payload")
            .eq("id", record["id"])
            .execute()
        )
        if response.data != [record]:
            raise DatabaseCheckError("The inserted record could not be read back correctly.")
    finally:
        # Also attempt cleanup if an insert timed out after committing remotely.
        try:
            client.table(CHECK_TABLE).delete().eq("id", record["id"]).execute()
        except Exception as error:
            raise DatabaseCheckError(
                f"Cleanup failed; check {CHECK_TABLE} for probe ID {record['id']}."
            ) from error

    remaining = client.table(CHECK_TABLE).select("id").eq("id", record["id"]).execute()
    if remaining.data:
        raise DatabaseCheckError(f"Cleanup did not remove probe ID {record['id']}.")
