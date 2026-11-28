"""Codex 0.172: thread/queue/add from an owned stdio app-server while a plain TUI owns the thread."""
import glob
import json
import os
import queue as q
import subprocess
import sys
import tempfile
import threading
import time
import uuid
from pathlib import Path

PROJECT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", ".cache", "phase0-codex", "proj")
OUT = Path(sys.argv[1])
report = {"steps": {}, "model_prompts": 0}
env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
env["TERM"] = "xterm-256color"
root = Path(tempfile.mkdtemp(prefix="wmux-cx-", dir="/tmp"))
sock = str(root / "s")


def tmux(*args):
    return subprocess.run(["tmux", "-S", sock, *args], capture_output=True, text=True, env=env).stdout


def screen():
    return tmux("capture-pane", "-p", "-t", "w:0.0")


def wait(pred, seconds):
    deadline = time.time() + seconds
    while time.time() < deadline:
        if pred():
            return True
        time.sleep(0.4)
    return False


def rollout_lines(thread):
    files = glob.glob(os.path.expanduser(f"~/.codex/sessions/*/*/*/rollout-*-{thread}.jsonl"))
    if not files:
        return []
    out = []
    for line in Path(files[0]).read_text().splitlines():
        try:
            out.append(json.loads(line))
        except json.JSONDecodeError:
            pass
    return out


def turns(thread):
    seq = []
    for e in rollout_lines(thread):
        p = e.get("payload") if isinstance(e.get("payload"), dict) else {}
        t = p.get("type")
        if t == "task_started":
            seq.append(("started", p.get("turn_id"), (p.get("turn_attribution") or {}).get("turn_trigger")))
        elif t == "task_complete":
            seq.append(("complete", p.get("turn_id"), str(p.get("last_agent_message"))[:30]))
        elif t == "item_completed" and isinstance(p.get("item"), dict) and p["item"].get("type") == "UserMessage":
            seq.append(("user", p.get("turn_id"), p["item"].get("client_id")))
    return seq


class AppServer:
    def __init__(self):
        self.p = subprocess.Popen(["codex", "app-server"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
                                  text=True, env=env, cwd=PROJECT)
        self.n = 0
        self.replies = {}
        self.notes = []
        self.lock = threading.Lock()
        threading.Thread(target=self.read, daemon=True).start()

    def read(self):
        for line in self.p.stdout:
            try:
                m = json.loads(line)
            except json.JSONDecodeError:
                continue
            with self.lock:
                if "id" in m and ("result" in m or "error" in m):
                    self.replies[m["id"]] = m
                elif "method" in m:
                    self.notes.append({"method": m["method"], "thread": (m.get("params") or {}).get("threadId")})

    def call(self, method, params, timeout=30):
        self.n += 1
        rid = self.n
        self.p.stdin.write(json.dumps({"jsonrpc": "2.0", "id": rid, "method": method, "params": params}) + "\n")
        self.p.stdin.flush()
        deadline = time.time() + timeout
        while time.time() < deadline:
            with self.lock:
                if rid in self.replies:
                    return self.replies.pop(rid)
            time.sleep(0.05)
        raise RuntimeError("timeout " + method)

    def notify(self, method):
        self.p.stdin.write(json.dumps({"jsonrpc": "2.0", "method": method}) + "\n")
        self.p.stdin.flush()

    def close(self):
        self.p.terminate()
        try:
            self.p.wait(5)
        except subprocess.TimeoutExpired:
            self.p.kill()


app = None
try:
    tmux("-f", "/dev/null", "new-session", "-d", "-s", "w", "-x", "140", "-y", "45", "-c", PROJECT, "codex")
    wait(lambda: "›" in screen(), 60)
    time.sleep(2)
    tid = root / "tid.txt"
    tmux("send-keys", "-t", "w:0.0", "-l", f"!printf '%s' \"$CODEX_THREAD_ID\" > {tid}")
    time.sleep(0.4)
    tmux("send-keys", "-t", "w:0.0", "Enter")
    wait(lambda: tid.exists() and tid.read_text(), 20)
    thread = tid.read_text()
    report["steps"]["thread"] = thread
    time.sleep(2)

    app = AppServer()
    init = app.call("initialize", {"clientInfo": {"name": "wmux_phase2_probe", "version": "0"}, "capabilities": {"experimentalApi": True}})
    report["steps"]["initialize_ok"] = "result" in init
    app.notify("initialized")

    client3 = str(uuid.uuid4())
    add = app.call("thread/queue/add", {"threadId": thread, "clientUserMessageId": client3,
                                        "input": [{"type": "text", "text": "Reply with exactly the word WMUXQTHREE and nothing else."}]})
    report["model_prompts"] += 1
    report["steps"]["queue_add_idle"] = add.get("result") or add.get("error")
    seen = wait(lambda: "WMUXQTHREE" in screen() and screen().count("WMUXQTHREE") >= 2, 90)
    report["steps"]["idle_tui_ran_it"] = seen
    time.sleep(3)
    report["steps"]["idle_turns"] = turns(thread)[-4:]
    report["steps"]["idle_client_id_matched"] = any(x[0] == "user" and x[2] == client3 for x in turns(thread))
    report["steps"]["own_appserver_turn_notes_idle"] = [n for n in app.notes if n["method"].startswith("turn/") and n["thread"] == thread]

    # Busy: a direct prompt in the TUI, then a queued message while it works.
    tmux("send-keys", "-t", "w:0.0", "-l", "Count from 1 to 25, one number per line, nothing else.")
    time.sleep(0.4)
    tmux("send-keys", "-t", "w:0.0", "Enter")
    report["model_prompts"] += 1
    wait(lambda: any(x[0] == "started" for x in turns(thread)[-2:]) and turns(thread)[-1][0] != "complete", 30)
    client4 = str(uuid.uuid4())
    add = app.call("thread/queue/add", {"threadId": thread, "clientUserMessageId": client4,
                                        "input": [{"type": "text", "text": "Reply with exactly the word WMUXQFOUR and nothing else."}]})
    report["model_prompts"] += 1
    report["steps"]["queue_add_busy"] = add.get("result") or add.get("error")
    listed = app.call("thread/queue/list", {"threadId": thread})
    report["steps"]["queue_list_while_busy"] = listed.get("result") or listed.get("error")
    wait(lambda: "WMUXQFOUR" in screen() and screen().count("WMUXQFOUR") >= 2, 120)
    time.sleep(3)
    t = turns(thread)
    report["steps"]["busy_turns"] = t[-8:]
    report["steps"]["busy_client_id_matched"] = any(x[0] == "user" and x[2] == client4 for x in t)
    report["steps"]["own_appserver_turn_notes_total"] = [n for n in app.notes if n["method"].startswith("turn/")]
    report["steps"]["own_appserver_note_methods"] = sorted({n["method"] for n in app.notes})
    listed = app.call("thread/queue/list", {"threadId": thread})
    report["steps"]["queue_list_after"] = listed.get("result") or listed.get("error")
finally:
    if app:
        app.close()
    report["screen_final"] = screen().strip().splitlines()[-14:]
    subprocess.run(["tmux", "-S", sock, "kill-server"], capture_output=True)
    OUT.write_text(json.dumps(report, ensure_ascii=False, indent=2))
    print(json.dumps(report["steps"], ensure_ascii=False)[:3000])
