#!/usr/bin/python3
"""Read-only Office metrics collector. Linux, Python 3.9+. GPL-3.0.

The timer is the only writer. No panel input, shell commands, full manifests,
credentials, probe bodies or kubectl diagnostics go into the snapshot or logs.
"""
import http.client
import ipaddress
import json
import math
import os
import re
import selectors
import stat
import subprocess
import sys
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime
from pathlib import Path

OUTPUT = Path("/run/muffin-office-monitor/office.json")
INTERVAL = 30
SNAPSHOT_LIMIT = 512 * 1024
COMMAND_LIMIT = 4 * 1024 * 1024
POD_NET = ipaddress.IPv4Network("10.42.0.0/16")
CONFIG = Path("/etc/muffin-panel/office-targets.json")
PROBE_TARGETS = set()
BUSINESS = {}
PRODUCTION = set()
COUNTERS = ("limit", "running", "queued", "rejected", "queueDepth")


def require(ok):
    if not ok:
        raise ValueError("invalid Office monitor input")


def parse_sites(data):
    require(isinstance(data, dict) and set(data) == {"names", "production", "probes"})
    names, production, pairs = data["names"], data["production"], data["probes"]
    require(isinstance(names, dict) and isinstance(production, list) and isinstance(pairs, list))
    for ns, label in names.items():
        require(re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", ns))
        require(isinstance(label, str) and label.strip() and label.isprintable() and len(label) <= 80)
    require(all(isinstance(ns, str) and ns in names for ns in production))
    targets = set()
    for pair in pairs:
        require(isinstance(pair, list) and len(pair) == 2 and all(isinstance(v, str) for v in pair))
        ns, name = pair
        require(ns in names and re.fullmatch(r"[a-z0-9](?:[a-z0-9.-]{0,251}[a-z0-9])?", name))
        targets.add((ns, name))
    require(len(targets) == len(pairs))
    return names, set(production), targets


def load_sites():
    global BUSINESS, PRODUCTION, PROBE_TARGETS
    try:
        fd = os.open(CONFIG, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        BUSINESS, PRODUCTION, PROBE_TARGETS = {}, set(), set()
        return
    with os.fdopen(fd, "rb") as f:
        info = os.fstat(fd)
        require(stat.S_ISREG(info.st_mode) and info.st_uid == 0 and info.st_nlink == 1
                and stat.S_IMODE(info.st_mode) == 0o600 and 0 < info.st_size <= 65536)
        data = f.read(65537)
    require(len(data) <= 65536)
    BUSINESS, PRODUCTION, PROBE_TARGETS = parse_sites(json.loads(data))


# Emit one tab-separated row per controller or container. Kubernetes names,
# quantities and IPs cannot contain separators. Never select an entire object.
TAB = r'{{"\t"}}'
END = r'{{"\n"}}'
OWNER = '{{range .metadata.ownerReferences}}{{if .controller}}{{.kind}}:{{.uid}}{{end}}{{end}}'


def table(*fields):
    return '{{range .items}}' + TAB.join(fields) + END + '{{end}}'


def containers(path, *fields):
    return ('{{range .items}}{{$p := .}}{{range .' + path + '}}'
            '{{if or (eq .name "office") (eq .name "ocr")}}'
            + TAB.join(fields) + END + '{{end}}{{end}}{{end}}')


# Missing containerStatuses is normal for an unscheduled Pod. Keep its row.
STATUS = ('{{$name := .name}}{{range $p.status.containerStatuses}}{{if eq .name $name}}'
          + TAB + '{{.ready}}' + TAB + '{{.restartCount}}' + TAB
          + '{{if .state.running}}Running{{else if .state.waiting}}Waiting'
            '{{else if .state.terminated}}Terminated{{else}}Unknown{{end}}'
          + TAB + '{{with .state.running}}{{.startedAt}}{{end}}{{end}}{{end}}')

PROJECTIONS = {
    "deployments.apps": containers(
        "spec.template.spec.containers", '{{$p.metadata.namespace}}', '{{$p.metadata.name}}',
        '{{$p.metadata.uid}}', '{{$p.spec.replicas}}', '{{.name}}', '{{.image}}',
        '{{with .resources.limits}}{{with .cpu}}{{.}}{{end}}{{end}}',
        '{{with .resources.limits}}{{with .memory}}{{.}}{{end}}{{end}}'),
    "replicasets.apps": table('{{.metadata.namespace}}', '{{.metadata.uid}}', OWNER),
    "pods": containers(
        "spec.containers", '{{$p.metadata.namespace}}', '{{$p.metadata.name}}',
        '{{with $p.spec.nodeName}}{{.}}{{end}}', '{{with $p}}' + OWNER + '{{end}}',
        '{{with $p.status.phase}}{{.}}{{end}}', '{{if $p.metadata.deletionTimestamp}}1{{else}}0{{end}}',
        '{{if not $p.spec.hostNetwork}}{{with $p.status.podIP}}{{.}}{{end}}{{end}}',
        '{{.name}}', '{{.image}}' + STATUS),
    "pods.metrics.k8s.io": containers(
        "containers", '{{$p.metadata.namespace}}', '{{$p.metadata.name}}', '{{.name}}',
        '{{.usage.cpu}}', '{{.usage.memory}}', '{{$p.timestamp}}'),
}


def command(kind):
    return ("/usr/local/bin/kubectl", "get", kind, "-A", "--request-timeout=8s",
            "-o", "go-template=" + PROJECTIONS[kind])


def query(kind):
    # Bound both the pipe and the wall clock, including discovery and pagination.
    env = {"PATH": "/usr/local/bin:/usr/bin:/bin", "LANG": "C.UTF-8",
           "HOME": str(OUTPUT.parent), "KUBECONFIG": "/etc/rancher/k3s/k3s.yaml"}
    deadline = time.monotonic() + 13
    data = bytearray()
    with subprocess.Popen(command(kind), stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL, env=env) as proc, selectors.DefaultSelector() as sel:
        try:
            sel.register(proc.stdout, selectors.EVENT_READ)
            while True:
                delay = deadline - time.monotonic()
                if delay <= 0 or not sel.select(delay):
                    raise TimeoutError()
                chunk = os.read(proc.stdout.fileno(), 65536)
                if not chunk:
                    break
                data.extend(chunk)
                require(len(data) <= COMMAND_LIMIT)
            require(proc.wait(timeout=max(0, deadline - time.monotonic())) == 0)
        finally:
            if proc.poll() is None:
                proc.kill()
    return [line.split("\t") for line in data.decode("utf-8").splitlines()]


def epoch(value):
    if not value:
        return None
    try:
        stamp = datetime.fromisoformat(value.replace("Z", "+00:00"))
        return int(stamp.timestamp()) if stamp.tzinfo else None
    except (ValueError, OSError, OverflowError):
        return None


def quantity(value, cpu):
    """Kubernetes Quantity to millicores or MiB, without rounding before aggregation."""
    match = re.fullmatch(r"(\d+(?:\.\d+)?(?:[Ee][+-]?\d+)?)(n|u|m|k|[KMGTPE]i?)?", value)
    if not match:
        return None
    suffix = match[2] or ""
    if suffix.endswith("i"):
        base = 1024 ** ("KMGTPE".index(suffix[0]) + 1)
    else:
        base = 1000.0 ** ("num kMGTPE".index(suffix.replace("K", "k") or " ") - 3)
    result = float(match[1]) * base * (1000 if cpu else 1 / 1048576)
    return result if math.isfinite(result) else None


def rounded(number, digits):
    return round(number, digits) if number is not None else None


def sample(rows, at):
    result = {}
    for ns, pod, container, cpu, memory, stamp in rows:
        when = epoch(stamp)
        if when is not None and at - 120 <= when <= at + 15:
            result[ns, pod, container] = (when, quantity(cpu, True), quantity(memory, False))
    return result


def counters(value):
    if (isinstance(value, dict) and
            all(type(value.get(k)) is int and 0 <= value[k] < 2**53 for k in COUNTERS)):
        return {k: value[k] for k in COUNTERS}
    return None


def probe(address):
    ip = ipaddress.IPv4Address(address)
    require(ip in POD_NET and str(ip) == address)
    conn = http.client.HTTPConnection(address, 3300, timeout=1.25)
    try:
        conn.request("GET", "/readyz", headers={"Connection": "close", "Accept": "application/json"})
        with conn.getresponse() as response:
            require(response.status == 200 and not response.getheader("Content-Encoding"))
            body = response.read(16385)
            require(len(body) <= 16384)
            data = json.loads(body)
            require(isinstance(data, dict))
            return counters(data.get("slots")), counters(data.get("reads"))
    finally:
        conn.close()


def image_version(image):
    repo = image.partition("@")[0]
    short = repo.rsplit("/", 1)[-1]
    match = re.fullmatch(r"office:([A-Za-z0-9_][A-Za-z0-9_.-]{0,127})", short)
    if not match:
        return None
    tag = match[1]
    if not (re.search(r"(?:^|/)muffin/office:", repo) or tag.startswith("0.23.0-")):
        return None
    version = re.match(r"v?(\d+\.\d+\.\d+)(?:[-._]|$)", tag)
    return short, version[1] if version else tag


def environment(ns, deployment):
    if re.search(r"(?:^|-)(check|trial|test|preview)(?:-|$)", deployment) or ns.endswith("-check"):
        return "check"
    if ns.endswith("-dev"):
        return "dev"
    return "prod" if ns in PRODUCTION or ns.endswith("-prod") else "other"


def deployments(rows):
    items = {}
    for ns, name, uid, count, container, image, cpu, memory in rows:
        tag = image_version(image)
        if not tag or container not in ("office", "ocr") or ns.startswith("migrate-") or int(count) == 0:
            continue
        require(uid and 0 < int(count) <= 100000 and (ns, uid, container) not in items)
        items[ns, uid, container] = dict(
            id="/".join((ns, name, container)), namespace=ns, workload=name, container=container,
            name=BUSINESS.get(ns, name), role=container, env=environment(ns, name),
            version=tag[1], image=tag[0], desired=int(count), pods=[],
            cpuLimit=rounded(quantity(cpu, True), 2), memoryLimit=rounded(quantity(memory, False), 1))
    return items


def history(previous, at, item):
    recent = []
    for row in previous.get(item["id"], []):
        if (isinstance(row, list) and len(row) == 4 and type(row[0]) is int
                and at - 7200 < row[0] < at and type(row[3]) is int and row[3] >= 0
                and all(v is None or type(v) in (int, float) and 0 <= v < 2**53 for v in row[1:3])):
            recent.append(row)
    return recent[-239:] + [[at, item["cpu"], item["memory"], item["ready"]]]


def snapshot(work, replicasets, pods, metrics, previous, at):
    # A Deployment selector alone can match another rollout or a debugging Pod.
    # Follow controller UIDs across both hops and keep the namespace in every key.
    owners = {(ns, uid): owner[11:] for ns, uid, owner in replicasets if owner.startswith("Deployment:")}
    items = deployments(work)
    pending = []
    for row in pods:
        require(len(row) in (9, 13))
        ns, name, node, owner, phase, deleting, address, container, image = row[:9]
        if deleting != "0" or phase in ("Succeeded", "Failed") or not owner.startswith("ReplicaSet:"):
            continue
        item = items.get((ns, owners.get((ns, owner[11:])), container))
        if item is None or image_version(image) is None:
            continue
        ready, restarts, state, started = row[9:] or ("false", "0", phase or "Pending", "")
        start = epoch(started)
        when, cpu, memory = metrics.get((ns, name, container), (None, None, None))
        if state != "Running" or (start is not None and when is not None and when < start):
            cpu = memory = None
        pod = dict(name=name, node=node, started=start, state=state,
                   ready=ready == "true" and state == "Running", restarts=int(restarts),
                   cpu=cpu, memory=memory, slots=None, reads=None)
        item["pods"].append(pod)
        if (address and pod["ready"] and container == "office" and
                (ns, item["workload"]) in PROBE_TARGETS and len(pending) < 16):
            pending.append((pod, address))
    if pending:
        with ThreadPoolExecutor(max_workers=8) as pool:
            jobs = [(pod, pool.submit(probe, address)) for pod, address in pending]
            for pod, job in jobs:
                try:
                    pod["slots"], pod["reads"] = job.result()
                except (ValueError, OSError, http.client.HTTPException, RecursionError):
                    pass  # Only optional counters were unavailable.

    rows = sorted(items.values(), key=lambda item: item["id"])
    for item in rows:
        replicas = item["pods"]
        replicas.sort(key=lambda p: p["name"])
        item["ready"] = sum(p["ready"] for p in replicas)
        item["restarts"] = sum(p["restarts"] for p in replicas)
        for field, digits in (("cpu", 2), ("memory", 1)):
            values = [p[field] for p in replicas]
            item[field] = round(sum(values), digits) if values and None not in values else None
            for pod in replicas:
                pod[field] = rounded(pod[field], digits)
        item["history"] = history(previous, at, item)
    available = any(p["cpu"] is not None or p["memory"] is not None for item in rows for p in item["pods"])
    return dict(version=1, at=at, interval=INTERVAL, metrics=available, items=rows)


def collect(previous):
    with ThreadPoolExecutor(max_workers=4) as pool:
        jobs = {key: pool.submit(query, key) for key in PROJECTIONS}
        work, replicasets, pods = [jobs[key].result() for key in ("deployments.apps", "replicasets.apps", "pods")]
        try:
            usage = sample(jobs["pods.metrics.k8s.io"].result(), int(time.time()))
        except (OSError, ValueError, subprocess.SubprocessError):
            usage = {}
    return snapshot(work, replicasets, pods, usage, previous, int(time.time()))


def read_history():
    try:
        fd = os.open(OUTPUT, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    except FileNotFoundError:
        return {}
    with os.fdopen(fd, "rb") as f:
        info = os.fstat(fd)
        require(stat.S_ISREG(info.st_mode) and info.st_uid == 0 and stat.S_IMODE(info.st_mode) == 0o600)
        data = f.read(SNAPSHOT_LIMIT + 1)
    require(len(data) <= SNAPSHOT_LIMIT)
    doc = json.loads(data)
    require(doc["version"] == 1)
    return {item["id"]: item["history"] for item in doc["items"]}


def publish(data):
    buf = json.dumps(data, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf8")
    require(len(buf) <= SNAPSHOT_LIMIT)
    with tempfile.NamedTemporaryFile(dir=OUTPUT.parent, delete=False) as f:
        try:
            os.fchmod(f.fileno(), 0o600)
            f.write(buf)
            f.flush()
            f.close()
            os.replace(f.name, OUTPUT)
        finally:
            if not f.closed:
                f.close()
            Path(f.name).unlink(missing_ok=True)


def main():
    require(len(sys.argv) == 1 and os.geteuid() == 0)
    info = OUTPUT.parent.lstat()
    require(stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and stat.S_IMODE(info.st_mode) == 0o700)
    load_sites()
    publish(collect(read_history()))


if __name__ == "__main__":
    try:
        main()
    except Exception:
        sys.exit("Office collection failed; previous snapshot retained")
