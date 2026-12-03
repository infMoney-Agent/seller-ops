import contextlib
import importlib.util
import io
import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("registry_probe", Path(__file__).with_name("registry-probe.py"))
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class RegistryProbeTest(unittest.TestCase):
    def run_main(self, result=None, error=None, requested="auto"):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory) / "output"
            env = {"IMAGE_REGISTRY": "registry.example", "IMAGE_NAMESPACE": "team", "REGISTRY_USERNAME": "user", "REGISTRY_PASSWORD": "private-password", "REGISTRY_TRANSFER_MODE": requested, "GITHUB_OUTPUT": str(output)}
            stdout = io.StringIO()
            with patch.dict(os.environ, env, clear=True), patch.object(module, "probe", return_value=result, side_effect=error), contextlib.redirect_stdout(stdout):
                module.main()
            return json.loads(stdout.getvalue()), output.read_text()

    def test_fast_path_uses_registry(self):
        result, output = self.run_main({"mib_per_second": 4.0})
        self.assertEqual(result["mode"], "direct")
        self.assertEqual(output, "mode=direct\n")

    def test_slow_path_keeps_ssh(self):
        result, _ = self.run_main({"mib_per_second": 0.1})
        self.assertEqual(result["mode"], "ssh")

    def test_failure_falls_back_without_exposing_upload_url(self):
        result, output = self.run_main(error=TimeoutError("private-password?token=private-token"))
        self.assertEqual(result["mode"], "ssh")
        self.assertEqual(result["error"], "TimeoutError")
        self.assertNotIn("private", json.dumps(result) + output)

    def test_operator_override(self):
        result, _ = self.run_main({"mib_per_second": 4.0}, requested="ssh")
        self.assertEqual(result["mode"], "ssh")

    def test_upload_cannot_send_token_to_another_origin(self):
        for target in ("http://registry.example/upload", "https://other.example/upload", "https://registry.example:444/upload"):
            with self.subTest(target=target), self.assertRaises(ValueError):
                module.same_origin("https://registry.example", target)
        self.assertEqual(module.same_origin("https://registry.example", "/v2/upload?session=1"), "https://registry.example/v2/upload?session=1")


if __name__ == "__main__":
    unittest.main()
