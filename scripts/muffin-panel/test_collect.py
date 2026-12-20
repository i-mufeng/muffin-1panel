"""Run from this directory with python3 -B -m unittest -v test_collect."""
import ast
import json
import shlex
import stat
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import collect as c


ROOT = Path(__file__).resolve().parent


def example():
    return json.loads((ROOT / "config.example.json").read_text(encoding="utf8"))


class CollectorTest(unittest.TestCase):
    def test_sample_and_python39_syntax(self):
        self.assertEqual(c.validate(example()), example())
        for script in ("collect.py", "test_collect.py"):
            ast.parse((ROOT / script).read_text(encoding="utf8"), feature_version=(3, 9))

    def test_rejected_config(self):
        for change in (
            lambda cfg: cfg.update(command="custom"),
            lambda cfg: cfg["nodes"][1].update(ssh=None),
            lambda cfg: cfg["nodes"][1].update(ip="192.0.2.10"),
            lambda cfg: cfg["nodes"][1]["ssh"].update(address="-oProxyCommand=bad"),
            lambda cfg: cfg["nodes"][1]["ssh"].update(user="somebody;id"),
            lambda cfg: cfg["nodes"][1]["ssh"].update(port=True),
            lambda cfg: cfg["nodes"][1]["ssh"].update(port=65536),
            lambda cfg: cfg["nodes"][1].update(mounts=["/mnt/../etc"]),
            lambda cfg: cfg["backups"].update(replica="/srv/data\ncommand"),
            lambda cfg: cfg["backups"].update(replicaNode="missing"),
            lambda cfg: cfg["backups"].update(timer="--all.timer"),
            lambda cfg: cfg["backups"].update(service="jobs.timer"),
            lambda cfg: cfg["probes"].update(results="relative.json"),
        ):
            with self.subTest(change=change):
                cfg = example()
                change(cfg)
                with self.assertRaises(ValueError):
                    c.validate(cfg)

    def test_owner_and_modes(self):
        def check(uid, mode):
            c.trusted(SimpleNamespace(st_uid=uid, st_mode=mode), stat.S_ISREG)
        check(0, stat.S_IFREG | 0o600)
        for uid, mode in [(1, stat.S_IFREG | 0o600), (0, stat.S_IFREG | 0o620),
                          (0, stat.S_IFREG | 0o602), (0, stat.S_IFLNK | 0o600)]:
            with self.assertRaises(ValueError):
                check(uid, mode)

    @patch.object(c, "run", return_value="")
    def test_command_boundaries(self, run):
        cfg = c.validate(example())
        local, worker, remote = cfg["nodes"]
        c.query(local)
        run.assert_called_with("/usr/bin/df", "-Pk", "--", "/")
        c.query(worker)
        args = run.call_args.args
        self.assertIn("StrictHostKeyChecking=yes", args)
        self.assertIn("UpdateHostKeys=no", args)
        self.assertEqual(args[-2], "observer@192.0.2.11")
        self.assertEqual(shlex.split(args[-1]), ["/usr/bin/df", "-Pk", "--", "/", "/srv/application-data"])
        c.query(remote, cfg["backups"]["replica"])
        self.assertEqual(shlex.split(run.call_args.args[-1]), [
            "/usr/bin/find", "/var/lib/example/replicas", "-mindepth", "1",
            "-maxdepth", "1", "-type", "d", "-printf", "%f\\n"])

    @patch.object(c, "query")
    def test_disk_and_missing_mount(self, query):
        query.return_value = "header\na 10485760 0 5242880 50% /\n"
        self.assertEqual(c.disks(example()["nodes"][0]),
                         [dict(path="/", gb=10, free=5, percent=50)])
        query.return_value += "a 10485760 0 5242880 50% /\n"
        with self.assertRaises(ValueError):
            c.disks(example()["nodes"][1])

    @patch.object(c, "run", side_effect=TimeoutError())
    @patch.object(c, "latest", return_value=None)
    @patch.object(c, "read_json", side_effect=OSError())
    def test_failures_do_not_disclose_config(self, *_):
        data = c.collect(c.validate(example()))
        self.assertEqual(data["checks"], [])
        self.assertFalse(data["backup"]["copied"])
        self.assertTrue({"nodes", "checks", "data"}.issubset(data["warnings"]))
        self.assertNotIn("observer", json.dumps(data))

    def test_incomplete_probes_are_not_reported_as_passing(self):
        sites = [["demo", "example.org", "demo", "web", 80, "/", 200, "v1"]]
        for checks in ([], [{"name": "other", "code": 200}]):
            with patch.object(c, "read_json", side_effect=[dict(ts=100, checks=checks), sites]):
                with self.assertRaises(ValueError):
                    c.probes(example()["probes"])

    def test_output_contract(self):
        cfg = c.validate(example())
        checks = [{"name": "demo", "code": 200, "extra": "private"}]
        sites = [["demo", "example.org", "demo", "web", 80, "/", 200, "v1"]]
        with patch.object(c, "read_json", side_effect=[dict(ts=100, checks=checks), sites]):
            values = c.probes(cfg["probes"])
        meta = {"namespace": "demo", "name": "web", "labels": {"app": "web"}}
        node = dict(metadata=dict(name="n"), spec={}, status=dict(
            addresses=[dict(address="192.0.2.10", type="InternalIP")],
            conditions=[dict(type="Ready", status="True")],
            capacity=dict(cpu="2", memory="4194304Ki")))
        workload = dict(metadata=meta, status={"readyReplicas": 1}, spec=dict(
            selector={"matchLabels": meta["labels"]}, replicas=1,
            template=dict(spec=dict(containers=[dict(image="example.org/team/web:v1", env="private")]))))
        claim = dict(metadata=meta, spec={"resources": {"requests": {"storage": "1Gi"}}}, status={"phase": "Bound"})
        pod = dict(metadata=meta, spec={"nodeName":"n"}, status={"phase":"Running"})
        out = dict(nodes=[node], work=[workload], claims=[claim], pods=[pod], checks=values,
                   last="20000101T000000Z", replica=["20000101T000000Z"], top="n 100m 5% 1024Mi 25%")
        data = c.snapshot(cfg, out, [])
        self.assertEqual(set(data), set("schema stamp warnings checked nodes work volumes checks podCount backup".split()))
        self.assertEqual(data["schema"], 1)
        self.assertEqual(set(data["nodes"][0]), set("name ip role version os ready scheduling load disks".split()))
        self.assertEqual(data["nodes"][0]["load"], dict(cpu=5, memory=1, maxMem=4, percent=25))
        self.assertEqual(set(data["checks"][0]), set("name domain ns app port path version want code".split()))
        self.assertEqual(set(data["work"][0]), set("name ns at ready target restarts images".split()))
        self.assertEqual(set(data["volumes"][0]), set("name ns vol size status storage".split()))
        self.assertEqual(set(data["backup"]), set("timer result last copied business".split()))
        self.assertTrue(data["backup"]["copied"])
        self.assertNotIn("private", json.dumps(data))


if __name__ == "__main__":
    unittest.main()
