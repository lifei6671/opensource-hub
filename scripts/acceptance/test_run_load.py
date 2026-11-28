import importlib.util
import pathlib
import subprocess
import unittest

spec = importlib.util.spec_from_file_location("run_load", pathlib.Path(__file__).with_name("run-load.py"))
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class CleanupTest(unittest.TestCase):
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
