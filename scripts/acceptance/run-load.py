"""Isolated Docker/k6 acceptance run. Python 3 stdlib only, no production URL.

Creates uniquely named resources and a fresh output directory; leaves volumes
and stopped containers for diagnosis. No real R2/GitHub credentials are used.
"""
import argparse
import json
import pathlib
import sqlite3
import subprocess
import time
import uuid


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--context", default="default")
    parser.add_argument("--image", required=True)
    parser.add_argument("--fixture", type=pathlib.Path, required=True)
    parser.add_argument("--out", type=pathlib.Path, required=True)
    parser.add_argument("--duration", type=int, default=120)
    args = parser.parse_args()
    if not 30 <= args.duration <= 900:
        parser.error("duration must be 30..900 seconds")
    fixture = args.fixture.resolve(strict=True)
    metadata = json.loads((fixture / "fixture.json").read_text(encoding="utf-8"))
    if metadata.get("fixture") != "synthetic-5000-100000" or metadata.get("apps") != 5000 or metadata.get("assets") != 100000:
        parser.error("the exact synthetic acceptance fixture is required")
    output = args.out.resolve()
    output.mkdir(parents=True, exist_ok=False)
    name = "hub-load-" + uuid.uuid4().hex[:12]
    app, stage, network, volume = (name + suffix for suffix in ("-app", "-stage", "-network", "-data"))
    report = {"fixture": metadata, "duration_seconds": args.duration, "vus": 50,
              "app_cpus": 2, "app_memory_bytes": 1073741824,
              "includes_litestream": False, "includes_caddy_tls": False,
              "resources": {"app": app, "stage": stage, "network": network, "volume": volume},
              "samples": [], "started_at_unix": time.time()}
    prefix = ["docker", "--context", args.context]
    live = []
    def docker(*argv, check=True):
        return subprocess.run(prefix + list(argv), check=check, capture_output=True, text=True, timeout=90)
    def sample(phase):
        stats = docker("stats", "--no-stream", "--format", "{{json .}}", app)
        cgroup = docker("exec", app, "cat", "/sys/fs/cgroup/memory.current", "/sys/fs/cgroup/memory.peak", "/sys/fs/cgroup/memory.events", "/sys/fs/cgroup/cpu.stat")
        wal = docker("exec", app, "stat", "-c", "%s", "/data/app.db-wal", check=False)
        memory = cgroup.stdout.splitlines()
        report["samples"].append({"at_unix": time.time(), "phase": phase,
                                  "memory_current_bytes": int(memory[0]), "memory_peak_bytes": int(memory[1]),
                                  "docker_stats": json.loads(stats.stdout),
                                  "cgroup": cgroup.stdout, "wal_bytes": int(wal.stdout) if wal.returncode == 0 else None})
    try:
        report["host"] = json.loads(docker("info", "--format", '{{json .}}').stdout)
        # Keep only facts relevant to test reproducibility, not Docker identity/config.
        report["host"] = {k: report["host"].get(k) for k in ("NCPU", "MemTotal", "OSType", "Architecture", "KernelVersion", "OperatingSystem", "ServerVersion")}
        report["image"] = json.loads(docker("image", "inspect", args.image).stdout)[0]["Id"]
        docker("network", "create", "--internal", network)
        docker("volume", "create", volume)
        docker("run", "-d", "--name", stage, "--network", "none", "--user", "0:0", "-v", volume + ":/data", "--entrypoint", "sleep", args.image, "1800")
        live.append(stage)
        for filename in ("app.db", "app.db.state.json"):
            docker("cp", str(fixture / filename), stage + ":/data/" + filename)
        script = pathlib.Path(__file__).with_name("load.js").resolve()
        docker("cp", str(script), stage + ":/data/load.js")
        docker("exec", stage, "sh", "-c", "mkdir /data/warmup /data/measured && chown -R 10001:10001 /data && chmod 0755 /data /data/warmup /data/measured && chmod 0644 /data/load.js")
        env = {"APP_ENV": "test", "APP_ADDR": "0.0.0.0:8080", "APP_BASE_URL": "http://app:8080",
               "SQLITE_PATH": "/data/app.db", "OPS_STATE_PATH": "/data/app.db.state.json",
               "BACKUP_REPLICA_PREFIX": metadata["replica_prefix"],
               "SECURITY_EVENT_R2_ENDPOINT": "https://example.invalid", "SECURITY_EVENT_R2_BUCKET": "acceptance-only",
               "SECURITY_EVENT_R2_ACCESS_KEY_ID": "acceptance-only", "SECURITY_EVENT_R2_SECRET_ACCESS_KEY": "acceptance-only",
               "SECURITY_EVENT_PREFIX": "security-events/acceptance-only/", "SOURCE_HEALTH_CHECKS_ENABLED": "false"}
        env_args = [x for k, v in env.items() for x in ("-e", k + "=" + v)]
        docker("run", "-d", "--name", app, "--network", network, "--network-alias", "app", "--cpus", "2", "--memory", "1g", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges=true", "--tmpfs", "/tmp:size=256m,mode=1777", "-v", volume + ":/data", *env_args, args.image)
        live.append(app)
        deadline = time.monotonic() + 60
        while docker("exec", app, "ops", "healthcheck", check=False).returncode:
            if time.monotonic() > deadline:
                raise RuntimeError("acceptance app readiness deadline")
            time.sleep(0.5)
        k6 = "grafana/k6:1.8.3@sha256:2cd9cd09e4119340a122aaf06f30cf3009c19db23b87954909fba0d3eda58e08"
        report["k6"] = k6
        for phase in ("warmup", "measured"):
            print("Starting " + phase, flush=True)
            command = prefix + ["run", "--rm", "--name", name + "-" + phase, "--network", network,
                       "--memory", "512m", "--user", "10001:10001", "-v", volume + ":/data:ro", "-v", volume + ":/results",
                       "--workdir", "/results/" + phase, "-e", "WARMUP=" + ("1" if phase == "warmup" else "0"),
                       "-e", "DURATION=" + str(args.duration) + "s", k6, "run", "--quiet", "/data/load.js"]
            # A named /results volume keeps the scanner from writing on the host.
            # The script writes an absolute path; each phase is copied before the next.
            with (output / (phase + ".log")).open("w", encoding="utf-8") as log:
                process = subprocess.Popen(command, stdout=log, stderr=subprocess.STDOUT)
                try:
                    limit = time.monotonic() + args.duration + 90
                    while process.poll() is None:
                        sample(phase)
                        if time.monotonic() > limit:
                            docker("stop", "--timeout", "5", name + "-" + phase, check=False)
                            raise RuntimeError("k6 execution deadline")
                        time.sleep(5)
                    code = process.wait()
                finally:
                    if process.poll() is None:
                        docker("stop", "--timeout", "5", name + "-" + phase, check=False)
                        process.wait(timeout=15)
            report[phase + "_exit_code"] = code
            docker("cp", stage + ":/data/summary.json", str(output / (phase + "-summary.json")))
            if code not in (0, 99):
                raise RuntimeError("k6 failed; see " + phase + ".log")
        docker("stop", "--timeout", "30", app)
        live.remove(app)
        report["container_state"] = json.loads(docker("inspect", app).stdout)[0]["State"]
        logs = docker("logs", app)
        (output / "app.log").write_text(logs.stdout + logs.stderr, encoding="utf-8")
        docker("cp", stage + ":/data/app.db", str(output / "final.db"))
        with sqlite3.connect(output / "final.db") as db:
            report["after"] = {"apps": db.execute("SELECT count(*) FROM apps").fetchone()[0],
                "assets": db.execute("SELECT count(*) FROM release_assets").fetchone()[0],
                "indexed": db.execute("SELECT count(*) FROM app_search").fetchone()[0],
                "integrity": db.execute("PRAGMA integrity_check").fetchone()[0],
                "foreign_keys": db.execute("PRAGMA foreign_key_check").fetchall(),
                "site_stats": db.execute("SELECT metric,sum(count) FROM daily_site_stats GROUP BY metric").fetchall()}
        report["database_lock_errors"] = sum(logs.stdout.count(x) + logs.stderr.count(x) for x in ("database is locked", "database table is locked", "SQLITE_BUSY"))
        assert report["after"]["apps"] == 5000 and report["after"]["assets"] == 100000
        assert report["after"]["indexed"] == 4500 and report["after"]["integrity"] == "ok" and not report["after"]["foreign_keys"]
        assert report["container_state"]["ExitCode"] == 0 and not report["container_state"]["OOMKilled"]
        report["gate_passed"] = report["warmup_exit_code"] == 0 and report["measured_exit_code"] == 0 and report["database_lock_errors"] == 0
        print("Measured k6 exit: " + str(report["measured_exit_code"]), flush=True)
    finally:
        for container in reversed(live):
            docker("stop", "--timeout", "30", container, check=False)
        report["completed_at_unix"] = time.time()
        (output / "report.json").write_text(json.dumps(report, indent=2), encoding="utf-8")
    return 0 if report["gate_passed"] else 99


if __name__ == "__main__":
    raise SystemExit(main())
