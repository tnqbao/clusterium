"""Offline tests for the host-side enrollment helper. No real credentials."""
import contextlib
import hashlib
import io
import os
from pathlib import Path
import runpy
import stat
import tempfile
import unittest
from unittest.mock import patch

cli = runpy.run_path(str(Path(__file__).with_name("clusterium")))


class AdminKeyCLI(unittest.TestCase):
    def setUp(self):
        self.root = tempfile.TemporaryDirectory()
        self.addCleanup(self.root.cleanup)
        self.private = Path(self.root.name) / "private"
        self.record = {}
        self.output = io.StringIO()

    def fake_service(self, method, payload=None):
        if method == "GET":
            return self.record.get("version", "")
        self.assertEqual(method, "PUT")
        self.assertEqual(payload["version"], self.record.get("version", ""))
        self.assertEqual(set(payload), {"digest", "version"})
        self.record = {"version": "confirmed", "digest": payload["digest"]}

    def invoke(self, mode):
        with contextlib.redirect_stdout(self.output):
            cli["provision"](mode, self.private, self.fake_service)

    def test_init_and_rotation_are_private_and_idempotent(self):
        self.invoke("init-key")
        first, = self.private.iterdir()
        first_key = first.read_text().strip()
        self.assertRegex(first_key, "^[0-9a-f]{64}$")
        self.assertEqual(stat.S_IMODE(self.private.stat().st_mode), 0o700)
        self.assertEqual(stat.S_IMODE(first.stat().st_mode), 0o600)
        self.assertEqual(self.record["digest"], hashlib.sha256(first_key.encode()).hexdigest())
        self.invoke("init-key")
        self.assertEqual(list(self.private.iterdir()), [first])
        with patch("sys.stdin.isatty", return_value=True), patch("builtins.input", return_value="ROTATE"):
            self.invoke("update-key")
        self.assertEqual(first.read_text().strip(), first_key)
        second, = (p for p in self.private.iterdir() if p != first)
        second_key = second.read_text().strip()
        self.assertNotEqual(first_key, second_key)
        self.assertEqual(self.record["digest"], hashlib.sha256(second_key.encode()).hexdigest())
        for key in [first_key, second_key]:
            self.assertNotIn(key, self.output.getvalue())

    def test_noninteractive_rotation_fails_before_file_creation(self):
        self.record["version"] = "configured"
        with patch("sys.stdin.isatty", return_value=False), self.assertRaises(SystemExit):
            self.invoke("update-key")
        self.assertFalse(self.private.exists())

    def test_unsafe_permissions_and_symlinks_are_rejected(self):
        self.private.mkdir()
        os.chmod(self.private, 0o755)
        with self.assertRaises(PermissionError):
            self.invoke("init-key")
        self.private.rmdir()
        self.private.symlink_to(self.root.name, target_is_directory=True)
        with self.assertRaises(OSError):
            self.invoke("init-key")
        self.assertFalse(self.record)

    def test_existing_file_is_not_replaced(self):
        self.private.mkdir(mode=0o700)
        path = self.private / "admin-key-test.txt"
        path.write_text("untouched")
        with patch("secrets.token_hex", return_value="test"), self.assertRaises(FileExistsError):
            self.invoke("init-key")
        self.assertEqual(path.read_text(), "untouched")
        self.assertFalse(self.record)

    def test_ambiguous_ack_keeps_local_recovery_copy(self):
        def timeout(method, payload=None):
            if method == "GET":
                return ""
            raise TimeoutError()
        with self.assertRaises(SystemExit) as error:
            cli["provision"]("init-key", self.private, timeout)
        path, = self.private.iterdir()
        self.assertIn(str(path), str(error.exception))
        self.assertNotIn(path.read_text().strip(), str(error.exception))


if __name__ == "__main__":
    unittest.main()
