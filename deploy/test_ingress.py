"""Offline regression checks for the optional routes (same PyYAML as release CI)."""

import subprocess
import sys
import unittest
from pathlib import Path

import yaml


def render(*args):
    script = Path(__file__).with_name("render-ingress.py")
    return subprocess.run([sys.executable, script, *args], capture_output=True, text=True)


class IngressTest(unittest.TestCase):
    def routes(self, target, host, *options):
        output = render(target, "--host", host, *options)
        self.assertEqual(output.returncode, 0, output.stderr)
        self.assertNotIn("_PLACEHOLDER", output.stdout)
        docs = yaml.safe_load_all(output.stdout)
        routes = [doc["spec"] for doc in docs if doc["kind"] == "Ingress"]
        for route in routes:
            self.assertEqual([rule["host"] for rule in route["rules"]], [host])
        return routes

    def test_routes(self):
        for host, secret in (("a.example.test", None), ("b.lab.test", "edge-cert")):
            with self.subTest(host=host):
                opts = ["--tls-secret", secret] if secret else []
                routes = self.routes("console", host, *opts)
                self.assertEqual(len(routes), 2)
                paths = []
                for route in routes:
                    self.assertEqual(route["tls"], [{
                        "hosts": [host], "secretName": secret or "clusterium-console-tls",
                    }])
                    paths.extend(p["path"] for p in route["rules"][0]["http"]["paths"])
                self.assertCountEqual(paths, [
                    "/", "/settings", "/settings/access", "/sign-in", "/ops", "/__map", "/_next/static", "/models", "/clusterium-icon.png",
                    "/api/v1/topology", "/api/v1/stream", "/readyz",
                ])
                console_paths = {
                    "/": "Exact", "/settings": "Exact", "/settings/access": "Exact",
                    "/sign-in": "Exact", "/ops": "Prefix",
                }
                core_paths = {
                    "/__map": "Exact", "/_next/static": "Prefix", "/models": "Prefix",
                    "/clusterium-icon.png": "Exact", "/api/v1/topology": "Exact", "/api/v1/stream": "Exact", "/readyz": "Exact",
                }
                for route in routes:
                    for page in route["rules"][0]["http"]["paths"]:
                        path = page["path"]
                        if path in console_paths:
                            path_type, service = console_paths[path], "clusterium-private-console"
                        else:
                            path_type, service = core_paths[path], "clusterium-core"
                        with self.subTest(path=path):
                            self.assertEqual(page["pathType"], path_type)
                            self.assertEqual(page["backend"], {"service": {"name": service, "port": {"name": "http"}}})
                preview, = self.routes("preview", host)
                self.assertEqual([p["path"] for p in preview["rules"][0]["http"]["paths"]], ["/test"])

    def test_invalid_input_produces_no_manifests(self):
        cases = [
            ["console"], ["preview"], ["console", "--host", "a.test", "--tls-secret", "bad/name"],
            ["preview", "--host", "b.test", "--tls-secret", "unused"],
        ]
        for host in ("", "*.test", "https://a.test", "a.test:80", "a..test", "a.test\n",
                     "-a.test", "a" * 64 + ".test", "127.0.0.1", "a." * 127 + "test"):
            cases.append(["console", "--host", host])
        for args in cases:
            with self.subTest(args=args):
                output = render(*args)
                self.assertNotEqual(output.returncode, 0)
                self.assertEqual(output.stdout, "")


if __name__ == "__main__":
    unittest.main()
