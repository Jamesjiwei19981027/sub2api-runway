"""Run in Linux: exercise shell orchestration with a fake Docker CLI.

The real image, frontend and database are tested separately. These checks
exercise success, failure, pending-task, checksum and rollback control flow.
"""
import gzip
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

FAKE = r'''#!/usr/bin/env python3
import gzip,json,os,pathlib,sys
a=sys.argv[1:]; p=pathlib.Path(os.environ["MOCK_STATE"]); s=json.loads(p.read_text())
s["calls"].append(a)
def done(value="",rc=0):
 p.write_text(json.dumps(s)); print(value,end="" if isinstance(value,str) and value.endswith("\n") else "\n"); sys.exit(rc)
if a[0]=="inspect":
 fmt=a[a.index("-f")+1]
 if ".Config.Labels" in fmt:
  fields={"com.docker.compose.project":"fixture","com.docker.compose.service":"app",
   "com.docker.compose.project.working_dir":str(p.parent),
   "com.docker.compose.project.config_files":str(p.parent/"compose.yml")}
  for k,v in fields.items():
   if '"'+k+'"' in fmt:done(v)
 if ".State.Health" in fmt:done("dead" if s.get("fail") and s["image"]=="sha256:new" else "healthy")
 if ".Image" in fmt:done(s["image"])
if a[:2]==["image","inspect"]:
 fmt=a[a.index("-f")+1]
 if ".Architecture" in fmt:done("amd64/linux")
 if "org.opencontainers.image.revision" in fmt:done("fixture-revision")
 done("sha256:old" if "rollback-" in a[-1] else "sha256:new")
if a[0]=="compose":
 if "config" in a:
  if "--format" in a:done(json.dumps({"services":{"app":{"image":"sub2api:old"}}}))
  done()
 if "up" in a:
  s["image"]="sha256:old" if any(x.endswith("rollback.override.yml") for x in a) else "sha256:new"
  done()
if a[0]=="exec":
 joined=" ".join(a)
 if "to_regclass" in joined:done("t" if s.get("pending") else "f")
 if "COUNT(*)" in joined:done("1" if s.get("pending") else "0")
 if "pg_dump" in joined:done("PGDMP-test-backup")
 if "pg_restore" in joined:done("; mock archive directory")
 done('{"status":"ok"}')
if a[0]=="run" and "tar" in a:
 p.write_text(json.dumps(s)); sys.stdout.buffer.write(gzip.compress(b"app data"));sys.exit(0)
done()
'''


def main():
    source = Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory(prefix="sub2api-release-tests-") as tmp:
        root = Path(tmp)
        bin_dir = root / "bin"
        bin_dir.mkdir()
        fake = bin_dir / "docker"
        fake.write_text(FAKE)
        fake.chmod(0o755)
        for scenario in ("success_rollback", "duplicate", "checksum_failure", "pending_tasks", "automatic_rollback"):
            case = root / scenario
            case.mkdir()
            for name in ("deploy.sh", "rollback.sh", "common.sh"):
                text = (source / name).read_text()
                text = text.replace("/opt/sub2api-backups", str(case / "backups"))
                text = text.replace("/opt/sub2api-release.lock", str(case / "release.lock"))
                (case / name).write_text(text)
                subprocess.run(["bash", "-n", str(case / name)], check=True)
            (case / "release.env").write_text("image=sub2api:test\nrevision=fixture-revision\nshort_revision=fixture\n")
            (case / "image.tar.gz").write_bytes(gzip.compress(b"fixture"))
            (case / "compose.yml").write_text("services:\n  app:\n    image: sub2api:old\n")
            sums = "".join(hashlib.sha256((case / name).read_bytes()).hexdigest() + "  " + name + "\n"
                           for name in ("deploy.sh", "rollback.sh", "common.sh", "release.env", "image.tar.gz"))
            (case / "SHA256SUMS").write_text(sums)
            state = case / "mock.json"
            state.write_text(json.dumps({
                "calls": [], "image": "sha256:new" if scenario == "duplicate" else "sha256:old",
                "pending": scenario == "pending_tasks", "fail": scenario == "automatic_rollback",
            }))
            if scenario == "checksum_failure":
                (case / "image.tar.gz").write_bytes(b"corrupted")
            env = {**os.environ, "PATH": str(bin_dir) + ":" + os.environ["PATH"], "MOCK_STATE": str(state)}
            result = subprocess.run(["bash", str(case / "deploy.sh")], env=env, capture_output=True, text=True)
            after = json.loads(state.read_text())
            if scenario in ("success_rollback", "duplicate"):
                assert result.returncode == 0, result.stdout + result.stderr
                assert after["image"] == "sha256:new"
            else:
                assert result.returncode != 0, scenario
                assert after["image"] == "sha256:old", scenario
            stop_calls = [x for x in after["calls"] if x[0] == "stop"]
            assert len(stop_calls) == (1 if scenario in ("success_rollback", "automatic_rollback") else 0)
            if scenario == "success_rollback":
                backup = Path((case / "last-backup-path.txt").read_text().strip())
                assert (backup / "database.dump").stat().st_size > 0
                assert (backup / "app-data.tar.gz").stat().st_size > 0
                rolled = subprocess.run(["bash", str(case / "rollback.sh"), str(backup)],
                                        env=env, capture_output=True, text=True)
                assert rolled.returncode == 0, rolled.stdout + rolled.stderr
                assert json.loads(state.read_text())["image"] == "sha256:old"
            print("PASS", scenario)


if __name__ == "__main__":
    main()
