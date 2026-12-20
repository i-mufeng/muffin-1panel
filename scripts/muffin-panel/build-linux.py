"""Assemble Linux amd64 CE binaries from this checkout without editing its embedded defaults."""
import argparse
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


def build(component, root, output):
    source = root / component
    if component == "core":
        web = source / "cmd/server/web"
        if not (web / "index.html").is_file() or not any(
                b"/capabilities" in bundle.read_bytes()
                for bundle in (web / "assets").rglob("muffin-cluster-*.js")):
            raise SystemExit("Run the production frontend build before building core")
    elif not (source / "utils/vm/helper/bin/1panel-kvm-amd64").is_file():
        raise SystemExit("Run agent/utils/vm/helper/prepare.sh before building agent")
    with tempfile.TemporaryDirectory(prefix="ce-") as temp:
        stage = Path(temp) / component
        shutil.copytree(source, stage)
        conf = stage / "cmd/server/conf/app.yaml"
        content = conf.read_text(encoding="utf-8")
        if content.count("mode: dev") != 1:
            raise SystemExit("Unexpected upstream config. Review mode before release.")
        conf.write_text(content.replace("mode: dev", "mode: stable").replace("level: debug", "level: info"),
                        encoding="utf-8")
        binary = output / ("1panel-" + component)
        env = dict(os.environ, GOOS="linux", GOARCH="amd64", CGO_ENABLED="0")
        subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
                        "-ldflags=-s -w", "-o", str(binary), "./cmd/server"],
                       check=True, cwd=stage, env=env)
        print(hashlib.sha256(binary.read_bytes()).hexdigest(), binary.name, flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("dest", type=Path)
    parser.add_argument("--component", choices=("core", "agent", "both"), default="both")
    args = parser.parse_args()
    dest = args.dest.resolve()
    repo = Path(__file__).resolve().parents[2]
    if any(d == dest or d in dest.parents for d in (repo / "core", repo / "agent")):
        raise SystemExit("Use an output directory outside of the two source trees")
    dest.mkdir(parents=True, exist_ok=True)
    for item in ("agent", "core") if args.component == "both" else (args.component,):
        build(item, repo, dest)
