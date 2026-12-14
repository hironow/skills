import sqlite3

from domain import next_revision


def replace(db: sqlite3.Connection, key: int, expected: int, body: str) -> int:
    revision = next_revision(expected)
    return db.execute(
        "UPDATE records SET body = ?, rev = ? WHERE id = ? AND rev = ?",
        (body, revision, key, expected),
    ).rowcount
