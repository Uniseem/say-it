"""Check the bundled CLI against a loopback Responses endpoint."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread
import json
import os
import subprocess
import sys


class Handler(BaseHTTPRequestHandler):
    accepted = 0

    def log_message(self, *args):
        pass

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        assert self.path == "/responses"
        assert self.headers["Authorization"] == "Bearer fixture"
        assert request["model"] == "deepseek-flash" and request["reasoning"]["effort"] == "none"
        assert [tool["name"] for tool in request["tools"]] == ["submit_spellings"]
        user = [m for m in request["input"] if m.get("role") == "user"][-1]
        rows = json.loads(user["content"][0]["text"])
        assert len(rows) == 10 and rows[0]["llm_text"] == "Gitea"
        assert all(set(r) == {"selected_text", "asr_text", "llm_text"} for r in rows)
        Handler.accepted += 1
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        for event in [
            {"type": "response.created", "response": {"id": "resp_1"}},
            {"type": "response.output_item.done", "item": {"type": "function_call", "name": "submit_spellings",
                "call_id": "call_1", "arguments": json.dumps({"items": [{"position": 1, "word": "Gitea"}]})}},
            {"type": "response.completed", "response": {"id": "resp_1", "status": "completed"}},
        ]:
            self.wfile.write(("data: " + json.dumps(event) + "\n\n").encode())


with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
    Thread(target=server.serve_forever, daemon=True).start()
    env = dict(os.environ, SAYIT_TEST_AGENT_BASE=f"http://127.0.0.1:{server.server_port}", SAYIT_TEST_AGENT_KEY="fixture")
    try:
        subprocess.run(sys.argv[1:], env=env, timeout=60, check=True)
    finally:
        server.shutdown()
    assert Handler.accepted == 1
    print("PASS: bundled Codex, one restricted tool, ten edits and no other fields")
