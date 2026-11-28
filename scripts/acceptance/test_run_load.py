import importlib.util
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

spec = importlib.util.spec_from_file_location("run_load", pathlib.Path(__file__).with_name("run-load.py"))
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class CleanupTest(unittest.TestCase):
    def test_app_start_passes_only_isolated_admin_password_via_environment(self):
        class AppStarted(Exception):
            pass
        app_calls = []
        def docker(argv, **kwargs):
            if "info" in argv:
                return subprocess.CompletedProcess(argv, 0, "{}", "")
            if "image" in argv:
                return subprocess.CompletedProcess(argv, 0, '[{"Id":"synthetic-image"}]', "")
            if "run" in argv and "--network-alias" in argv:
                app_calls.append((argv, kwargs["env"]))
                raise AppStarted()
            return subprocess.CompletedProcess(argv, 0, "false", "")
        with tempfile.TemporaryDirectory() as directory:
            fixture = pathlib.Path(directory) / "fixture"
            fixture.mkdir()
            (fixture / "fixture.json").write_text(json.dumps({"fixture":"synthetic-5000-100000", "apps":5000, "assets":100000, "replica_prefix":"synthetic-only"}), encoding="utf-8")
            argv = ["run-load.py", "--image", "synthetic-image", "--fixture", str(fixture), "--out", str(pathlib.Path(directory) / "out")]
            with mock.patch.object(sys, "argv", argv), mock.patch.object(runner.subprocess, "run", side_effect=docker), mock.patch.dict(runner.os.environ, {"ADMIN_PASSWORD":"unrelated-host-secret"}):
                with self.assertRaises(AppStarted):
                    runner.main()
        self.assertEqual(len(app_calls), 1)
        argv, child_env = app_calls[0]
        self.assertEqual(child_env["ADMIN_PASSWORD"], "acceptance-only-password")
        self.assertIn("ADMIN_PASSWORD", argv)
        self.assertEqual(argv[argv.index("ADMIN_PASSWORD") - 1], "-e")
        self.assertNotIn("acceptance-only-password", " ".join(argv))
        self.assertNotIn("unrelated-host-secret", " ".join(argv))

    def test_native_termination_failure_still_kills_and_reaps(self):
        class Process:
            calls = []
            def terminate(self):
                self.calls.append("terminate")
                raise OSError("signal failed")
            def kill(self):
                self.calls.append("kill")
            def wait(self, timeout):
                self.calls.append("wait")
                if self.calls.count("wait") == 1:
                    raise subprocess.TimeoutExpired("k6", timeout)
                return 0
        process, errors = Process(), []
        runner.stop_driver(process, errors)
        self.assertEqual(process.calls, ["terminate", "wait", "kill", "wait"])
        self.assertEqual(len(errors), 1)

    def test_external_driver_accepts_only_loopback_mapping(self):
        self.assertEqual(runner.loopback_url("127.0.0.1:32768\n"), "http://127.0.0.1:32768")
        for mapping in ("0.0.0.0:8080", "example.com:8080", "127.0.0.1:0", "127.0.0.1:99999", "127.0.0.1:80\n0.0.0.0:80"):
            with self.assertRaises(RuntimeError):
                runner.loopback_url(mapping)

    def test_stop_timeout_still_kills_and_confirms_exit(self):
        calls, errors = [], []
        def docker(*args, **kwargs):
            calls.append(args[0])
            if args[0] == "stop":
                raise subprocess.TimeoutExpired(["docker", "stop"], 90)
            if args[0] == "inspect":
                return subprocess.CompletedProcess(args, 0, "true" if calls.count("inspect") == 1 else "false", "")
            return subprocess.CompletedProcess(args, 0, "", "")
        runner.stop_container(docker, "synthetic-only", errors)
        self.assertEqual(calls, ["stop", "inspect", "kill", "inspect"])
        self.assertTrue(errors)

    def test_failed_inspection_after_kill_cannot_report_stopped(self):
        calls, errors = [], []
        def docker(*args, **kwargs):
            calls.append(args[0])
            if args[0] == "inspect":
                raise subprocess.TimeoutExpired(["docker", "inspect"], 90)
            return subprocess.CompletedProcess(args, 0, "", "")
        with self.assertRaises(RuntimeError):
            runner.stop_container(docker, "synthetic-only", errors)
        self.assertEqual(calls, ["stop", "inspect", "kill", "inspect"])
        self.assertEqual(len(errors), 2)

    def test_already_removed_k6_container_needs_no_kill(self):
        calls, errors = [], []
        def docker(*args, **kwargs):
            calls.append(args[0])
            return subprocess.CompletedProcess(args, 1, "", "Error: No such container")
        runner.stop_container(docker, "synthetic-only", errors)
        self.assertEqual(calls, ["stop", "inspect"])
        self.assertEqual(errors, [])
