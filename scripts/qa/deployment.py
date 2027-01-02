"""Exercise password entry with a private terminal, then test CLI startup and restart."""
import json
import os
import pty
from pathlib import Path
import secrets
import select
import subprocess
import sys
import tempfile
import time
import urllib.request

binary = str(Path(sys.argv[1]).resolve())
address = "http://127.0.0.1:27863"


def request(path, data=None):
    body = json.dumps(data).encode() if data else None
    req = urllib.request.Request(address + "/api/" + path, body, {"Content-Type":"application/json"})
    with urllib.request.urlopen(req, timeout=4) as response:
        return json.load(response)


def prompt(master, expected, answer=None):
    result = b""
    while expected not in result:
        assert select.select([master], [], [], 10)[0], "No terminal prompt"
        result += os.read(master, 4096)
    if answer:
        time.sleep(0.05)
        os.write(master, answer + b"\n")
    return result


def refused(*args):
    result = subprocess.run(args, stdin=subprocess.DEVNULL, capture_output=True, timeout=5)
    assert result.returncode != 0
    return result.stderr


with tempfile.TemporaryDirectory() as data:
    command = [binary, "-data", data]
    password = secrets.token_urlsafe(20)
    assert b"-password" in refused(*command)
    assert b"8 to 72" in refused(*command, "-password", "bad")
    for mode in ("interactive", "restart", "argument"):
        master, slave = pty.openpty()
        args = command if mode != "argument" else [binary, "-data", data+"/new", "-password", password]
        process = subprocess.Popen(args, stdin=slave, stderr=slave)
        try:
            log = b""
            if mode == "interactive":
                secret = password.encode()
                log += prompt(master,b"Password: ",b"short")
                log += prompt(master,b"Password: ",secret)
                log += prompt(master,b"Confirm: ",b"wrong")
                log += prompt(master,b"Password: ",secret)
                log += prompt(master,b"Confirm: ",secret)
            log += prompt(master,b"Say It listening at")
            assert password.encode() not in log, "Password echoed to terminal"
            assert request("status")["setup"] is False
            auth = request("login", {"Password":password})
            assert auth["token"] and auth["onboarding"]=="cli"
            if mode == "interactive":
                assert b"-listen" in refused(binary,"-data",data+"/other","-password",password)
        finally:
            process.terminate()
            process.wait(timeout=6)
            os.close(master)
            os.close(slave)
        assert process.returncode == 0
    print("PASS: hidden password confirmation, invalid inputs, arguments, port conflict and restart")
