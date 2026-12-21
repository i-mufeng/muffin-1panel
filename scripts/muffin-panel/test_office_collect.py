"""Offline tests. Run python3 -B -m unittest -v test_office_collect."""
import ast
import json
import stat
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

import office_collect as c

STAMP = "2026-10-01T12:00:00Z"
NOW = c.epoch(STAMP)
NS = "suite"
IMAGE = "example.invalid/muffin/office:0.23.0-build@sha256:" + "a" * 64


def deployment(role="office", ns=NS, name="office", replicas="1", image=IMAGE):
    return [ns, name, "dep", replicas, role, image, "1500m", "4Gi"]


def pod(role="office", ns=NS, name="office-abc", owner="ReplicaSet:rs", address=""):
    return [ns, name, "node1", owner, "Running", "0", address, role, IMAGE, "true", "2", "Running", STAMP]


def snapshot(work, pods=(), usage=(), previous=None):
    rs = [[d[0], "rs", "Deployment:dep"] for d in work]
    return c.snapshot(work, rs, pods, c.sample(usage, NOW), previous or {}, NOW)


class MonitorTest(unittest.TestCase):
    def setUp(self):
        self.sites = {
            "names": {"demo-prod": "Example", "demo-dev": "Test", "suite": "Office"},
            "production": ["suite"],
            "probes": [["demo-prod", "docs"], ["demo-prod", "docs-check"],
                       ["demo-dev", "web"], ["suite", "editor"]],
        }
        names, production, probes = c.parse_sites(self.sites)
        config = patch.multiple(c, BUSINESS=names, PRODUCTION=production, PROBE_TARGETS=probes)
        config.start()
        self.addCleanup(config.stop)

    def test_private_inventory(self):
        self.assertEqual(c.environment("suite", "editor"), "prod")
        for change in (dict(url="invalid"), dict(names={"*": "Example"}), dict(production=["absent"]),
                       dict(probes=[["demo-prod", "*"]]), dict(probes=[["other", "web"]]),
                       dict(probes=[["demo-prod", "docs"]] * 2)):
            with self.assertRaises(ValueError):
                c.parse_sites(dict(self.sites, **change))

    def test_absent_config_disables_probes(self):
        with patch.object(c.os, "open", side_effect=FileNotFoundError()), \
                patch.object(c.os, "O_NOFOLLOW", 0, create=True), \
                patch.object(c.os, "O_NONBLOCK", 0, create=True):
            c.load_sites()
        self.assertEqual(c.PROBE_TARGETS, set())
        self.assertEqual(c.BUSINESS, {})

    def test_python39_and_fixed_projection(self):
        for file in ("office_collect.py", "test_office_collect.py"):
            ast.parse(Path(__file__).with_name(file).read_text(encoding="utf8"), feature_version=(3, 9))
        self.assertEqual(set(c.PROJECTIONS), {"deployments.apps", "replicasets.apps", "pods", "pods.metrics.k8s.io"})
        for kind in c.PROJECTIONS:
            args = c.command(kind)
            self.assertEqual(args[:6], ("/usr/local/bin/kubectl", "get", kind, "-A", "--request-timeout=8s", "-o"))
            self.assertTrue(args[6].startswith("go-template="))
            self.assertNotRegex(args[6], r"(?i)envFrom|\.env|annotation|secret|message|\.args|\.command")
        self.assertIn("not $p.spec.hostNetwork", c.PROJECTIONS["pods"])
        with self.assertRaises(KeyError):
            c.command("unknown")

    def test_two_engines_owner_chain_and_no_sensitive_fields(self):
        work = [deployment(), deployment("ocr")]
        pods = [pod(), pod("ocr"), pod(name="office-other", owner="ReplicaSet:another"),
                pod(name="office-fake", owner="Job:rs"), pod(ns="another")]
        terminating = pod(name="office-terminating")
        terminating[5] = "1"
        usage = [[NS, "office-abc", "office", "2345000n", "512Mi", STAMP],
                 [NS, "office-abc", "ocr", "10m", "512Ki", STAMP]]
        result = snapshot(work, pods + [terminating], usage)
        self.assertTrue(result["metrics"])
        self.assertNotIn("example.invalid", json.dumps(result))
        self.assertNotIn("sha256", json.dumps(result))
        self.assertEqual(len(result["items"]), 2)
        ocr, main = result["items"]
        self.assertEqual((ocr["role"], ocr["cpu"], ocr["memory"]), ("ocr", 10, 0.5))
        self.assertEqual((main["role"], main["cpu"], main["memory"]), ("office", 2.35, 512))
        self.assertEqual(main["id"], "suite/office/office")
        self.assertEqual(main["version"], "0.23.0")
        self.assertEqual(main["cpuLimit"], 1500)
        self.assertEqual(main["memoryLimit"], 4096)
        self.assertEqual((main["desired"], main["ready"], main["restarts"]), (1, 1, 2))
        self.assertEqual(main["pods"][0]["started"], NOW)
        self.assertEqual(main["history"], [[NOW, 2.35, 512, 1]])

    def test_scaled_down_and_unrelated_images(self):
        rows = [deployment(replicas="0"), deployment(ns="migrate-core"),
                deployment(image="example.invalid/core:0.23.0-unknown"),
                deployment(role="other"), deployment(image="other/office:old")]
        self.assertEqual(snapshot(rows, [pod()])["items"], [])
        self.assertEqual(c.image_version("other/office:0.23.0-stable")[1], "0.23.0")

    def test_check_and_production_are_distinct(self):
        for ns, name, env in (("demo-prod", "docs", "prod"),
                              ("demo-prod", "docs-check", "check"),
                              ("demo-dev", "web", "dev"), ("custom", "docs", "other")):
            entry = snapshot([deployment(ns=ns, name=name)])["items"][0]
            self.assertEqual(entry["env"], env)
            self.assertEqual(entry["ready"], 0)
            self.assertIsNone(entry["cpu"])
            if ns == "demo-prod":
                self.assertEqual(entry["name"], "Example")

    def test_metrics_missing_stale_or_partial(self):
        usage = [[NS, "office-abc", "office", "1875u", "1572864", STAMP],
                 [NS, "other", "office", "10m", "2Gi", "2026-10-01T11:55:00Z"]]
        item = snapshot([deployment(replicas="2")], [pod(), pod(name="other")], usage)["items"][0]
        self.assertEqual(item["pods"][0]["cpu"], 1.88)
        self.assertEqual(item["pods"][0]["memory"], 1.5)
        self.assertIsNone(item["pods"][1]["cpu"])
        self.assertEqual(item["history"], [[NOW, None, None, 2]])
        doc = snapshot([deployment()], [pod()[:9]])
        self.assertFalse(doc["metrics"])
        self.assertEqual(doc["items"][0]["ready"], 0)
        self.assertIsNone(doc["items"][0]["pods"][0]["started"])
        self.assertIsNone(c.quantity("<no value>", True))

    def test_history_bound_deduplicate_and_discard_invalid(self):
        old = [[NOW - i, None, 50, 1] for i in range(400, -1, -1)]
        old += [[NOW - 7201, 2, 0, 1], [NOW + 10, 2, 0, 0], [NOW - 10, "bad", 1, 1]]
        item = snapshot([deployment()], [pod()], previous={NS + "/office/office": old})["items"][0]
        self.assertEqual(len(item["history"]), 240)
        self.assertEqual(item["history"][0][0], NOW - 239)
        self.assertEqual(item["history"][-1], [NOW, None, None, 1])

    @patch.object(c.http.client, "HTTPConnection")
    def test_readiness_is_bounded_and_allowlisted(self, connect):
        response = connect.return_value.getresponse.return_value.__enter__.return_value
        response.status = 200
        response.getheader.return_value = None
        counts = dict(limit=4, running=1, queued=2, rejected=0, queueDepth=5)
        response.read.return_value = json.dumps({"slots": dict(counts, extra="discard"), "reads": counts}).encode()
        address = "10.42.1.7"
        for ns, name in c.PROBE_TARGETS:
            item = snapshot([deployment(ns=ns, name=name)], [pod(ns=ns, address=address)])["items"][0]
            self.assertEqual(item["pods"][0]["slots"], counts)
            self.assertEqual(item["pods"][0]["reads"], counts)
            self.assertNotIn(address, json.dumps(item))
        self.assertEqual(connect.call_count, 4)
        connect.assert_called_with(address, 3300, timeout=1.25)
        self.assertEqual(connect.return_value.request.call_args.args, ("GET", "/readyz"))
        response.read.assert_called_with(16385)
        for ns, name in [(NS, "office"), ("files-prod", "frontend"), ("demo-prod", "other")]:
            item = snapshot([deployment(ns=ns, name=name)], [pod(ns=ns, address=address)])["items"][0]
            self.assertIsNone(item["pods"][0]["reads"])
        for address in ["127.0.0.1", "10.43.0.5", "example.invalid"]:
            with self.assertRaises(ValueError):
                c.probe(address)
        self.assertEqual(connect.call_count, 4)
        response.status = 302
        self.assertIsNone(snapshot([deployment(ns="demo-dev", name="web")],
                                   [pod(ns="demo-dev", address="10.42.1.7")])["items"][0]["pods"][0]["slots"])
        self.assertEqual(connect.call_count, 5)
        self.assertIsNone(c.counters(dict(counts, queued=True)))

    @patch.object(c, "query", side_effect=TimeoutError())
    @patch.object(c, "publish")
    def test_required_query_failure_retains_previous(self, publish, _query):
        with patch.object(c.os, "geteuid", return_value=0, create=True), \
                patch.object(c.sys, "argv", ["office_collect.py"]), \
                patch.object(Path, "lstat", return_value=SimpleNamespace(st_uid=0, st_mode=stat.S_IFDIR | 0o700)), \
                patch.object(c, "load_sites"), patch.object(c, "read_history", return_value={}):
            with self.assertRaises(TimeoutError):
                c.main()
        publish.assert_not_called()

    def test_optional_metrics_failure(self):
        def fake(kind):
            if kind == "pods.metrics.k8s.io":
                raise TimeoutError()
            return {"deployments.apps": [deployment()], "replicasets.apps": [[NS, "rs", "Deployment:dep"]],
                    "pods": [pod()]}[kind]
        with patch.object(c, "query", side_effect=fake):
            doc = c.collect({})
        self.assertFalse(doc["metrics"])
        self.assertIsNone(doc["items"][0]["cpu"])
        self.assertEqual(doc["items"][0]["ready"], 1)

    @patch.object(c.tempfile, "NamedTemporaryFile")
    @patch.object(c.os, "replace")
    @patch.object(c.os, "fchmod", create=True)
    @patch.object(Path, "unlink")
    def test_atomic_private_publish(self, unlink, chmod, replace, temporary):
        f = MagicMock(name="fd")
        f.name = "staging"
        temporary.return_value.__enter__.return_value = f
        c.publish({"items": []})
        chmod.assert_called_once_with(f.fileno(), 0o600)
        f.write.assert_called_once_with(b'{"items":[]}')
        replace.assert_called_once_with("staging", c.OUTPUT)
        with self.assertRaises(ValueError):
            c.publish({"bad": "x" * c.SNAPSHOT_LIMIT})
        replace.assert_called_once()


if __name__ == "__main__":
    unittest.main()
