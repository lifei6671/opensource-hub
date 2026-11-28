"""Isolated Docker/k6 acceptance run. Python 3 stdlib only, no production URL.

Creates uniquely named resources and a fresh output directory; leaves volumes
and stopped containers for diagnosis. Full-stack mode accepts only dedicated
test R2 credentials; GitHub and production services are never contacted.
"""
import argparse
import hashlib
import json
import os
import pathlib
import re
import sqlite3
import subprocess
import time
import uuid


def stop_container(docker, container, errors, grace=30):
    # A timed-out Docker client does not prove the daemon stopped its container.
    try:
        docker("stop", "--timeout", str(grace), container, check=False)
    except (OSError, subprocess.SubprocessError) as error:
        errors.append(str(error))

    def inspect():
        try:
            return docker("inspect", "--format", "{{.State.Running}}", container, check=False)
        except (OSError, subprocess.SubprocessError) as error:
            errors.append(str(error))
            return None

    result = inspect()
    if result is not None:
        if result.returncode and "no such" in result.stderr.lower():
            return
        if result.returncode == 0 and result.stdout.strip() == "false":
            return
    try:
        docker("kill", container, check=False)
    except (OSError, subprocess.SubprocessError) as error:
        errors.append(str(error))
    result = inspect()
    if result is None or result.returncode or result.stdout.strip() != "false":
        raise RuntimeError("cannot confirm acceptance container stopped: " + container)


def loopback_url(mapping):
    match = re.fullmatch(r"127\.0\.0\.1:(\d{1,5})", mapping.strip())
    if match is None or not 1 <= int(match[1]) <= 65535:
        raise RuntimeError("test container must publish only a loopback port")
    return "http://127.0.0.1:" + match[1]


def stop_driver(process, errors):
    try:
        process.terminate()
    except OSError as error:
        errors.append(str(error))
    try:
        process.wait(timeout=15)
        return
    except subprocess.TimeoutExpired:
        pass
    try:
        process.kill()
    except OSError as error:
        errors.append(str(error))
    process.wait(timeout=15)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--context", default="default")
    parser.add_argument("--image", required=True)
    parser.add_argument("--fixture", type=pathlib.Path, required=True)
    parser.add_argument("--out", type=pathlib.Path, required=True)
    parser.add_argument("--duration", type=int, default=120)
    parser.add_argument("--full-stack", action="store_true")
    parser.add_argument("--r2-test-config", type=pathlib.Path)
    parser.add_argument("--native-k6", type=pathlib.Path, help="run k6 v1.8.3 outside the target Docker host; full-stack only")
    args = parser.parse_args()
    if not 30 <= args.duration <= 900:
        parser.error("duration must be 30..900 seconds")
    native_k6 = None
    if args.native_k6 is not None:
        if not args.full_stack:
            parser.error("--native-k6 requires --full-stack")
        native_k6 = args.native_k6.resolve(strict=True)
        version = subprocess.run([str(native_k6), "version"], capture_output=True, text=True, check=True, timeout=10).stdout.strip()
        if re.match(r"k6(?:\.exe)? v1\.8\.3 ", version) is None:
            parser.error("native k6 v1.8.3 required")
    fixture = args.fixture.resolve(strict=True)
    metadata = json.loads((fixture / "fixture.json").read_text(encoding="utf-8"))
    if metadata.get("fixture") != "synthetic-5000-100000" or metadata.get("apps") != 5000 or metadata.get("assets") != 100000:
        parser.error("the exact synthetic acceptance fixture is required")
    child_env = dict(os.environ)
    secrets = []
    if args.full_stack:
        if args.r2_test_config is None or not metadata.get("dedicated_r2"):
            parser.error("full stack requires a fresh --r2-test-config fixture")
        r2 = json.loads(args.r2_test_config.resolve(strict=True).read_text(encoding="utf-8-sig"))
        if r2.get("schema_version") != 1 or r2.get("environment") != "dedicated-test" or not r2.get("prefix") or not metadata["replica_prefix"].startswith(r2["prefix"].rstrip("/") + "/performance/"):
            parser.error("dedicated-test fixture prefix mismatch")
        for key, value in {"BACKUP_R2_ENDPOINT": r2["endpoint"], "BACKUP_R2_BUCKET": r2["bucket"],
                           "BACKUP_R2_ACCESS_KEY_ID": r2["primary"]["access_key_id"],
                           "BACKUP_R2_SECRET_ACCESS_KEY": r2["primary"]["secret_access_key"]}.items():
            child_env[key] = value
        secrets = [r2["primary"]["access_key_id"], r2["primary"]["secret_access_key"]]
        # Never restart an independent fixture on an already-used replica chain.
        with (fixture / ".load-claimed").open("x", encoding="utf-8") as claim:
            claim.write(str(time.time()))
    elif args.r2_test_config is not None:
        parser.error("--r2-test-config requires --full-stack")
    # Match the isolated fixture password, never inherit a real admin credential.
    child_env["ADMIN_PASSWORD"] = "acceptance-only-password"
    secrets.append(child_env["ADMIN_PASSWORD"])
    output = args.out.resolve()
    output.mkdir(parents=True, exist_ok=False)
    name = "hub-load-" + uuid.uuid4().hex[:12]
    app, stage, network, volume = (name + suffix for suffix in ("-app", "-stage", "-network", "-data"))
    replica, proxy, egress = (name + suffix for suffix in ("-replica", "-proxy", "-egress"))
    report = {"fixture": metadata, "duration_seconds": args.duration, "vus": 50,
              "app_cpus": 2, "app_memory_bytes": 1073741824,
              "includes_litestream": args.full_stack, "includes_caddy": args.full_stack, "includes_caddy_tls": False,
              "stack_memory_budget_bytes": 1610612736 if args.full_stack else 1073741824,
              "resources": {"app": app, "stage": stage, "network": network, "volume": volume},
              "samples": [], "started_at_unix": time.time()}
    if native_k6 is not None:
        report["native_driver"] = {"version": version, "sha256": hashlib.sha256(native_k6.read_bytes()).hexdigest(), "outside_docker_host": True, "process_memory_limit_bytes": None}
        native_config = output / "native-k6-config.json"
        native_config.write_text("{}", encoding="utf-8")
    prefix = ["docker", "--context", args.context]
    live = []
    containers = {"app": app}
    active_process = None
    def redact(value):
        for secret in secrets:
            if secret:
                value = value.replace(secret, "[redacted]")
        return value
    def docker(*argv, check=True):
        return subprocess.run(prefix + list(argv), check=check, capture_output=True, text=True, timeout=90, env=child_env)
    def sample(phase):
        stats = docker("stats", "--no-stream", "--format", "{{json .}}", *containers.values())
        stat_rows = {row["Name"]: row for row in (json.loads(line) for line in stats.stdout.splitlines())}
        stack = {}
        for role, container in containers.items():
            cgroup = docker("exec", container, "cat", "/sys/fs/cgroup/memory.current", "/sys/fs/cgroup/memory.peak", "/sys/fs/cgroup/memory.events", "/sys/fs/cgroup/cpu.stat")
            memory = cgroup.stdout.splitlines()
            stack[role] = {"memory_current_bytes": int(memory[0]), "memory_peak_bytes": int(memory[1]),
                           "docker_stats": stat_rows[container], "cgroup": cgroup.stdout}
        wal = docker("exec", app, "stat", "-c", "%s", "/data/app.db-wal", check=False)
        report["samples"].append({"at_unix": time.time(), "phase": phase,
                                  "native_driver_pid": active_process.pid if native_k6 is not None and active_process is not None else None,
                                  **stack["app"], "stack": stack,
                                  "stack_memory_current_bytes": sum(v["memory_current_bytes"] for v in stack.values()),
                                  "wal_bytes": int(wal.stdout) if wal.returncode == 0 else None})
        with (output / "samples.jsonl").open("a", encoding="utf-8") as log:
            log.write(json.dumps(report["samples"][-1]) + "\n")
        if len(report["samples"]) % 8 == 0:
            print(f"{phase}: {len(report['samples'])} samples, stack memory {report['samples'][-1]['stack_memory_current_bytes'] / 1048576:.1f} MiB", flush=True)
    def stop(container, grace=30):
        errors = []
        try:
            stop_container(docker, container, errors, grace)
        finally:
            if errors:
                report.setdefault("cleanup_errors", []).extend(redact(e) for e in errors)
    try:
        report["host"] = json.loads(docker("info", "--format", '{{json .}}').stdout)
        # Keep only facts relevant to test reproducibility, not Docker identity/config.
        report["host"] = {k: report["host"].get(k) for k in ("NCPU", "MemTotal", "OSType", "Architecture", "KernelVersion", "OperatingSystem", "ServerVersion")}
        if native_k6 is not None:
            report["native_driver"]["outside_docker_host"] = True if os.name == "nt" and report["host"]["OSType"] == "linux" else None
        report["image"] = json.loads(docker("image", "inspect", args.image).stdout)[0]["Id"]
        docker("network", "create", "--internal", network)
        docker("volume", "create", volume)
        live.append(stage)
        docker("run", "-d", "--name", stage, "--network", "none", "--no-healthcheck", "--user", "0:0", "-v", volume + ":/data", "--entrypoint", "sleep", args.image, "1800")
        for filename in ("app.db", "app.db.state.json"):
            docker("cp", str(fixture / filename), stage + ":/data/" + filename)
        script = pathlib.Path(__file__).with_name("load.js").resolve()
        docker("cp", str(script), stage + ":/data/load.js")
        if args.full_stack:
            for filename in ("litestream.yml", "Caddyfile"):
                docker("cp", str(pathlib.Path(__file__).resolve().parents[2] / "deployments" / filename), stage + ":/data/" + filename)
        docker("exec", stage, "sh", "-c", "mkdir /data/preflight /data/warmup /data/measured && chown -R 10001:10001 /data && chmod 0755 /data /data/preflight /data/warmup /data/measured && chmod 0644 /data/load.js")
        env = {"APP_ENV": "test", "APP_ADDR": "0.0.0.0:8080", "APP_BASE_URL": "http://app:8080",
               "SQLITE_PATH": "/data/app.db", "OPS_STATE_PATH": "/data/app.db.state.json",
               "BACKUP_REPLICA_PREFIX": metadata["replica_prefix"],
               "SECURITY_EVENT_R2_ENDPOINT": "https://example.invalid", "SECURITY_EVENT_R2_BUCKET": "acceptance-only",
               "SECURITY_EVENT_R2_ACCESS_KEY_ID": "acceptance-only", "SECURITY_EVENT_R2_SECRET_ACCESS_KEY": "acceptance-only",
               "SECURITY_EVENT_PREFIX": "security-events/acceptance-only/", "SOURCE_HEALTH_CHECKS_ENABLED": "false"}
        if args.full_stack:
            env["LITESTREAM_METRICS_URL"] = "http://litestream:9090/metrics"
        env_args = [x for k, v in env.items() for x in ("-e", k + "=" + v)] + ["-e", "ADMIN_PASSWORD"]
        live.append(app)
        docker("run", "-d", "--name", app, "--network", network, "--network-alias", "app", "--cpus", "2", "--memory", "1g", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges=true", "--tmpfs", "/tmp:size=256m,mode=1777", "-v", volume + ":/data", *env_args, args.image)
        deadline = time.monotonic() + 60
        while docker("exec", app, "ops", "healthcheck", check=False).returncode:
            if time.monotonic() > deadline:
                raise RuntimeError("acceptance app readiness deadline")
            time.sleep(0.5)
        if args.full_stack:
            docker("network", "create", egress)
            replica_env = [x for k in ("BACKUP_R2_ENDPOINT", "BACKUP_R2_BUCKET", "BACKUP_R2_ACCESS_KEY_ID", "BACKUP_R2_SECRET_ACCESS_KEY") for x in ("-e", k)]
            live.append(replica)
            replica_ports = ["-p", "127.0.0.1::9090"] if native_k6 is not None else []
            docker("run", "-d", "--name", replica, "--network", egress, "--no-healthcheck", "--memory", "384m", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges=true", "--tmpfs", "/tmp:size=64m,mode=1777", "-v", volume + ":/data", *replica_ports, *replica_env,
                   "-e", "SQLITE_PATH=/data/app.db", "-e", "OPS_STATE_PATH=/data/app.db.state.json", "-e", "BACKUP_REPLICA_PREFIX=" + metadata["replica_prefix"], "--entrypoint", "ops", args.image, "replicate", "--litestream-config", "/data/litestream.yml")
            docker("network", "connect", "--alias", "litestream", network, replica)
            caddy_image = "caddy:2.10.2-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d"
            report["caddy_image"] = caddy_image
            report["resources"].update({"replica": replica, "proxy": proxy, "egress": egress})
            live.append(proxy)
            proxy_ports = ["-p", "127.0.0.1::8080"] if native_k6 is not None else []
            site_domain = "http://:8080" if native_k6 is not None else "http://front:8080"
            docker("run", "-d", "--name", proxy, "--network", network, "--network-alias", "front", "--memory", "128m", "--read-only", "--tmpfs", "/data:size=16m", "--tmpfs", "/config:size=16m", "-v", volume + ":/acceptance:ro", "-e", "SITE_DOMAIN=" + site_domain, *proxy_ports, caddy_image, "caddy", "run", "--config", "/acceptance/Caddyfile", "--adapter", "caddyfile")
            containers.update({"replica": replica, "proxy": proxy})
            if native_k6 is not None:
                base_url = loopback_url(docker("port", proxy, "8080/tcp").stdout)
                metrics_url = loopback_url(docker("port", replica, "9090/tcp").stdout) + "/metrics"
                report["native_driver"].update({"base_url": base_url, "metrics_url": metrics_url})
        k6 = "grafana/k6:1.8.3@sha256:2cd9cd09e4119340a122aaf06f30cf3009c19db23b87954909fba0d3eda58e08"
        report["k6"] = version if native_k6 is not None else k6
        for phase in (("preflight", "warmup", "measured") if args.full_stack else ("warmup", "measured")):
            print("Starting " + phase, flush=True)
            command = prefix + ["run", "--rm", "--name", name + "-" + phase, "--network", network,
                       "--memory", "512m", "--user", "10001:10001", "-v", volume + ":/data:ro", "-v", volume + ":/results",
                       "--workdir", "/results/" + phase, "-e", "WARMUP=" + ("1" if phase == "warmup" else "0"),
                       "-e", "PREFLIGHT=" + ("1" if phase == "preflight" else "0"),
                       "-e", "DURATION=" + str(args.duration) + "s", k6, "run", "--quiet", "/data/load.js"]
            if args.full_stack:
                command[-4:-4] = ["-e", "FULL_STACK=1", "-e", "BASE_URL=http://front:8080"]
            process_env = dict(os.environ)
            if native_k6 is not None:
                command = [str(native_k6), "run", "--quiet", "--config", str(native_config), "--no-usage-report", str(script)]
                process_env = {k: v for k, v in process_env.items() if not k.upper().startswith("K6_")}
                process_env.update({"NATIVE_DRIVER": "1", "FULL_STACK": "1", "BASE_URL": base_url, "METRICS_URL": metrics_url,
                                    "WARMUP": "1" if phase == "warmup" else "0", "PREFLIGHT": "1" if phase == "preflight" else "0",
                                    "DURATION": str(args.duration) + "s", "SUMMARY_PATH": (output / (phase + "-summary.json")).as_posix()})
            # A named /results volume keeps the scanner from writing on the host.
            # The script writes an absolute path; each phase is copied before the next.
            with (output / (phase + ".log")).open("w", encoding="utf-8") as log:
                if native_k6 is None:
                    live.append(name + "-" + phase)
                process = subprocess.Popen(command, stdout=log, stderr=subprocess.STDOUT, env=process_env)
                active_process = process
                try:
                    limit = time.monotonic() + args.duration + 90
                    while process.poll() is None:
                        sample(phase)
                        if time.monotonic() > limit:
                            raise RuntimeError("k6 execution deadline")
                        time.sleep(5)
                    code = process.wait()
                finally:
                    if process.poll() is None:
                        if native_k6 is not None:
                            errors = []
                            try:
                                stop_driver(process, errors)
                            finally:
                                if errors:
                                    report.setdefault("cleanup_errors", []).extend(redact(e) for e in errors)
                        else:
                            stop(name + "-" + phase, 5)
                            process.wait(timeout=15)
                    active_process = None
            report[phase + "_exit_code"] = code
            if native_k6 is None:
                docker("cp", stage + ":/data/summary.json", str(output / (phase + "-summary.json")))
            if code not in (0, 99):
                raise RuntimeError("k6 failed; see " + phase + ".log")
            if phase == "preflight" and code != 0:
                raise RuntimeError("full stack did not initialize within the bounded startup wait")
        stop(app)
        live.remove(app)
        report["container_state"] = json.loads(docker("inspect", app).stdout)[0]["State"]
        logs = docker("logs", app)
        (output / "app.log").write_text(redact(logs.stdout + logs.stderr), encoding="utf-8")
        report["stack_states"] = {"app": report["container_state"]}
        if args.full_stack:
            for role, container, grace in (("replica", replica, 45), ("proxy", proxy, 10)):
                stop(container, grace)
                live.remove(container)
                report["stack_states"][role] = json.loads(docker("inspect", container).stdout)[0]["State"]
                lines = docker("logs", container)
                (output / (role + ".log")).write_text(redact(lines.stdout + lines.stderr), encoding="utf-8")
                assert report["stack_states"][role]["ExitCode"] == 0 and not report["stack_states"][role]["OOMKilled"]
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
            try:
                stop(container, 45 if container == replica else 30)
            except (RuntimeError, subprocess.SubprocessError) as error:
                report.setdefault("cleanup_errors", []).append(redact(str(error)))
        report["completed_at_unix"] = time.time()
        report["gate_passed"] = report.get("gate_passed", False) and not report.get("cleanup_errors")
        (output / "report.json").write_text(json.dumps(report, indent=2), encoding="utf-8")
    return 0 if report["gate_passed"] and not report.get("cleanup_errors") else 99


if __name__ == "__main__":
    raise SystemExit(main())
