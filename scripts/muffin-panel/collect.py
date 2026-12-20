#!/usr/bin/python3
"""Read-only Kubernetes snapshot collector. Python 3.9+, Linux. GPL-3.0.

Install config.example.json as /etc/muffin-panel/config.json, owned by root.
Configure one local node (ssh: null). Remote nodes require existing SSH trust.
Probe files supply display data only. This process never probes site URLs.
"""
import ipaddress
import json
import os
import re
import shlex
import stat
import subprocess
import sys
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

CONFIG = Path("/etc/muffin-panel/config.json")
TARGET = Path("/run/muffin-panel")
STAMP = re.compile(r"[0-9]{8}T[0-9]{6}Z")
ROLES = {"control-plane": "控制节点", "worker": "工作节点"}
QUERIES = {"nodes": "nodes", "pods": "pods", "claims": "pvc",
           "work": "deploy,daemonset,statefulset"}


def require(condition):
    if not condition:
        raise ValueError("invalid collector input")


def trusted(info, kind):
    require(kind(info.st_mode) and info.st_uid == 0 and not (info.st_mode & 0o022))


def directory(path):
    for parent in (*reversed(path.parents), path):
        trusted(parent.lstat(), stat.S_ISDIR)


def read_json(path, limit=2 * 1024 * 1024):
    directory(path.parent)
    # No writable ancestors, symlinks, FIFOs, devices or unbounded JSON files.
    trusted(path.lstat(), stat.S_ISREG)
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as f:
        trusted(os.fstat(fd), stat.S_ISREG)
        data = f.read(limit + 1)
    require(len(data) <= limit)
    return json.loads(data)


def valid_path(value, root=False):
    require(isinstance(value, str) and len(value) <= 512)
    if root and value == "/":
        return
    require(value.startswith("/") and all(
        part not in (".", "..") and re.fullmatch(r"[A-Za-z0-9_.-]{1,128}", part)
        for part in value.split("/")[1:]))


def address(value):
    require(isinstance(value, str) and str(ipaddress.IPv4Address(value)) == value)


def validate(cfg):
    require(set(cfg) == {"nodes", "backups", "probes"})
    nodes, backups, probes = cfg["nodes"], cfg["backups"], cfg["probes"]
    require(isinstance(nodes, list) and 1 <= len(nodes) <= 64)
    ids, ips = set(), set()
    for node in nodes:
        require(set(node) == {"id", "ip", "role", "mounts", "ssh"})
        key = node["id"]
        require(re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_-]{0,30}", key))
        require(key not in ids and node["ip"] not in ips and node["role"] in ROLES)
        address(node["ip"])
        ids.add(key)
        ips.add(node["ip"])
        paths = node["mounts"]
        require(isinstance(paths, list) and 1 <= len(paths) <= 8)
        for path in paths:
            valid_path(path, root=True)
        require(len(paths) == len(set(paths)))
        ssh = node["ssh"]
        if ssh is not None:
            require(set(ssh) == {"user", "address", "port"})
            require(re.fullmatch(r"[a-z_][a-z0-9_-]{0,31}", ssh["user"]))
            address(ssh["address"])
            require(type(ssh["port"]) is int and 1 <= ssh["port"] <= 65535)
    require(sum(n["ssh"] is None for n in nodes) == 1)
    require(set(backups) == {"local", "business", "replicaNode", "replica", "timer", "service"})
    require(backups["replicaNode"] in ids)
    for key in ("local", "business", "replica"):
        valid_path(backups[key])
    for kind in ("timer", "service"):
        require(re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.@-]{0,199}\." + kind, backups[kind]))
    require(set(probes) == {"sites", "results"})
    for path in probes.values():
        valid_path(path)
        require(path.endswith(".json"))
    return cfg


def run(*args):
    return subprocess.check_output(args, timeout=18, stderr=subprocess.DEVNULL, text=True)


def query(node, replica=None):
    # Only these two commands can cross SSH. No command templates from configuration.
    if replica is None:
        argv = ["/usr/bin/df", "-Pk", "--", *node["mounts"]]
    else:
        argv = ["/usr/bin/find", replica, "-mindepth", "1", "-maxdepth", "1",
                "-type", "d", "-printf", "%f\\n"]
    ssh = node["ssh"]
    if ssh is None:
        return run(*argv)
    return run("/usr/bin/ssh", "-n", "-T", "-F", "/dev/null",
               "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
               "-o", "UpdateHostKeys=no", "-o", "ForwardAgent=no",
               "-o", "ClearAllForwardings=yes", "-o", "ConnectTimeout=5",
               "-p", str(ssh["port"]), ssh["user"] + "@" + ssh["address"],
               shlex.join(argv))


def disks(node):
    rows = [line.split() for line in query(node).splitlines()[1:]]
    require(len(rows) == len(node["mounts"]))
    result = []
    for path, row in zip(node["mounts"], rows):
        require(len(row) == 6 and row[-1] == path and row[4].endswith("%"))
        result.append(dict(path=path, gb=round(int(row[1])/1048576, 1),
                           free=round(int(row[3])/1048576, 1), percent=int(row[4][:-1])))
    return result


def latest(folder, archive=False):
    root = Path(folder)
    directory(root)
    def valid(p):
        return (STAMP.fullmatch(p.name) and not p.is_symlink() and p.is_dir()
                and (not archive or all(not f.is_symlink() and f.is_file()
                     for f in (p/"SHA256SUMS", p/"backup.tar.gz.gpg"))))
    return max((p.name for p in root.iterdir() if valid(p)), default=None)


def probes(paths):
    tests = read_json(Path(paths["results"]))
    sites = read_json(Path(paths["sites"]))
    require(isinstance(sites, list) and isinstance(tests["checks"], list))
    require(len(sites) == len(tests["checks"]))
    checks = []
    for site, check in zip(sites, tests["checks"]):
        require(site[0] == check["name"])
        checks.append(dict(name=site[0], domain=site[1], ns=site[2], app=site[3],
                           port=site[4], path=site[5], version=site[7],
                           want=site[6], code=check["code"]))
    return tests["ts"], checks


def collect(cfg):
    b = cfg["backups"]
    replica = next(n for n in cfg["nodes"] if n["id"] == b["replicaNode"])
    jobs = {
        key: lambda kind=kind: json.loads(run(
            "kubectl", "get", kind, "-A", "-o", "json", "--request-timeout=12s"))["items"]
        for key, kind in QUERIES.items()
    }
    jobs.update(
        top=lambda: run("kubectl", "top", "nodes", "--no-headers"),
        replica=lambda: query(replica, b["replica"]).splitlines(),
        timer=lambda: run("systemctl", "is-active", b["timer"]).strip(),
        service=lambda: run("systemctl", "show", b["service"], "-p", "Result", "--value").strip(),
        last=lambda: latest(b["local"], archive=True),
        business=lambda: latest(b["business"]),
        checks=lambda: probes(cfg["probes"]),
    )
    for node in cfg["nodes"]:
        jobs["disk:" + node["id"]] = lambda n=node: disks(n)
    out, warnings = {}, []
    with ThreadPoolExecutor(7) as pool:
        pending = {key: pool.submit(fn) for key, fn in jobs.items()}
        for key, future in pending.items():
            try:
                out[key] = future.result()
            except Exception:
                warnings.append(key.partition(":")[2] if key.startswith("disk:") else key)
    return snapshot(cfg, out, warnings)


def snapshot(cfg, out, warnings):
    hosts = {n["ip"]: n for n in cfg["nodes"]}
    metrics = {f[0]: f for f in (l.split() for l in out.get("top", "").splitlines()) if len(f) == 5}
    nodes, work, volumes = [], [], []
    for node in out.get("nodes", []):
        st, meta = node["status"], node["metadata"]
        ip = next((x["address"] for x in st.get("addresses", []) if x["type"] == "InternalIP"), "")
        host = hosts.get(ip)
        role = "control-plane" if "node-role.kubernetes.io/control-plane" in meta.get("labels", {}) else "worker"
        ready = any(c["type"] == "Ready" and c["status"] == "True" for c in st.get("conditions", []))
        m, load = metrics.get(meta["name"]), None
        if m and m[1].endswith("m") and m[3].endswith("Mi") and m[4].endswith("%"):
            try:
                load = dict(cpu=round(float(m[1][:-1])/int(st["capacity"]["cpu"])/10, 1),
                            memory=round(int(m[3][:-2])/1024, 1), percent=int(m[4][:-1]),
                            maxMem=round(int(st["capacity"]["memory"][:-2])/1048576, 1))
            except (KeyError, ValueError, ZeroDivisionError):
                warnings.append("top")
        info = st.get("nodeInfo", {})
        nodes.append(dict(name=meta["name"], ip=ip, role=ROLES[host["role"] if host else role],
                          version=info.get("kubeletVersion", ""), os=info.get("osImage", ""),
                          ready=ready, scheduling=not node["spec"].get("unschedulable"), load=load,
                          disks=out.get("disk:" + host["id"], []) if host else []))
    pods = [p for p in out.get("pods", []) if p["status"].get("phase") != "Succeeded"]
    for d in out.get("work", []):
        meta, spec, status = d["metadata"], d["spec"], d.get("status", {})
        labels = spec["selector"].get("matchLabels", {})
        match = [p for p in pods if p["metadata"]["namespace"] == meta["namespace"]
                 and labels and all(p["metadata"].get("labels", {}).get(k) == v for k, v in labels.items())]
        assigned = sorted({p["spec"].get("nodeName", "未调度") for p in match})
        restart = sum(t.get("restartCount", 0) for p in match for t in p["status"].get("containerStatuses", []))
        images = [c["image"].split("/")[-1][:64] for c in spec["template"]["spec"]["containers"]]
        work.append(dict(name=meta["name"], ns=meta["namespace"], at=assigned,
                         ready=status.get("readyReplicas", status.get("numberReady", 0)),
                         target=spec.get("replicas", status.get("desiredNumberScheduled", 0)),
                         restarts=restart, images=images))
    for p in out.get("claims", []):
        s, meta = p["spec"], p["metadata"]
        volumes.append(dict(name=meta["name"], ns=meta["namespace"], vol=s.get("volumeName", ""),
                            size=s.get("resources", {}).get("requests", {}).get("storage", ""),
                            status=p.get("status", {}).get("phase", ""), storage=s.get("storageClassName", "")))
    checked, checks = out.get("checks", (0, []))
    last = out.get("last")
    return dict(schema=1, stamp=int(time.time()), warnings=warnings, checked=checked,
                nodes=sorted(nodes, key=lambda n: n["ip"]), work=work, volumes=volumes,
                checks=checks, podCount=len(pods),
                backup=dict(timer=out.get("timer"), result=out.get("service"), last=last,
                            copied=last is not None and last in out.get("replica", []),
                            business=out.get("business")))


def main():
    require(sys.argv[1:] in ([], ["--stdout"]))
    os.environ["PATH"] = "/usr/local/bin:/usr/bin:/bin"
    cfg = validate(read_json(CONFIG, 65536))
    data = collect(cfg)
    buf = json.dumps(data, ensure_ascii=False, allow_nan=False).encode("utf-8")
    require(50 < len(buf) < 512 * 1024)
    if "--stdout" in sys.argv:
        sys.stdout.buffer.write(buf)
        return
    directory(TARGET)
    with tempfile.NamedTemporaryFile(dir=TARGET, delete=False) as f:
        f.write(buf)
        os.fchmod(f.fileno(), 0o644)
    os.replace(f.name, TARGET/"snapshot.json")
    print("updated", len(data["nodes"]), len(data["work"]), len(data["volumes"]),
          len(data["checks"]), "unavailable", data["warnings"])


if __name__ == "__main__":
    main()
