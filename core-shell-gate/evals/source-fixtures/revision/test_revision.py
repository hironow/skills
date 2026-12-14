import sqlite3
import tempfile
import unittest
from contextlib import ExitStack
from pathlib import Path

from repository import replace


class RevisionTest(unittest.TestCase):
    def test_competing_write_after_request_preserves_winner(self) -> None:
        with tempfile.TemporaryDirectory() as directory, ExitStack() as connections:
            path = Path(directory) / "records.db"
            db = sqlite3.connect(path, isolation_level=None)
            peer = sqlite3.connect(path, isolation_level=None)
            connections.callback(db.close)
            connections.callback(peer.close)
            db.execute(
                "CREATE TABLE records (id INTEGER PRIMARY KEY, rev INTEGER, body TEXT)"
            )
            db.execute("INSERT INTO records VALUES (1, 0, 'old'), (2, 0, 'other')")
            self.assertEqual(replace(db, 1, 0, "first"), 1)
            self.assertEqual(replace(db, 1, 0, "stale"), 0)
            self.assertEqual(replace(db, 99, 0, "missing"), 0)
            self.assertEqual(
                list(db.execute("SELECT * FROM records ORDER BY id")),
                [(1, 1, "first"), (2, 0, "other")],
            )

            def before_write(statement: str) -> None:
                if statement.lstrip().upper().startswith("UPDATE"):
                    peer.execute(
                        "UPDATE records SET rev = 2, body = 'winner' WHERE id = 1"
                    )

            db.set_trace_callback(before_write)
            self.assertEqual(replace(db, 1, 1, "loser"), 0)
            self.assertEqual(
                list(db.execute("SELECT * FROM records ORDER BY id")),
                [(1, 2, "winner"), (2, 0, "other")],
            )


if __name__ == "__main__":
    unittest.main()
