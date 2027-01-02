"""Exercise first-run, port conflicts and restart against the packaged Linux CLI."""
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys
import tempfile
import time
import urllib.request

binary = Path(sys.argv[1]).resolve()
address = "http://127.0.0.1:27863"


def request(path, data=None):
    body = json.dumps(data).encode() if data else None
    req = urllib.request.Request(address + "/api/" + path, body, {"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=3) as response:
        return json.load(response)


with tempfile.TemporaryDirectory() as data:
    command = [str(binary), "-data", data]
    password = secrets.token_urlsafe(20)
    for first in (True, False):
        process = subprocess.Popen(command)
        try:
            for _ in range(60):
                assert process.poll() is None
                try:
                    status = request("status")
                    break
                except OSError:
                    time.sleep(0.1)
            else:
                raise RuntimeError("Server did not start")
            assert status["setup"] is first
            if first:
                assert status["deployment"] == "cli"
                with urllib.request.urlopen(address + "/Say-It-Setup.html") as wizard:
                    assert b"Docker Compose" in wizard.read()
                busy = subprocess.run([str(binary), "-data", os.path.join(data, "other")],
                                      capture_output=True, timeout=6)
                assert busy.returncode and b"-listen" in busy.stderr
            assert request("login", {"Setup": first, "Password": password})["token"]
        finally:
            process.terminate()
            process.wait(timeout=6)
        assert process.returncode == 0
    print("PASS: CLI setup, port conflict, SIGTERM and persistent login")
