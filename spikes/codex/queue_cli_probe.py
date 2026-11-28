"""Codex 0.172 exploration in an owned tmux server: thread ID via `!`, rollout events, `codex queue` on a live TUI."""
import glob
import json
import os
import subprocess
import sys
import tempfile
import time
from pathlib import Path

PROJECT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", ".cache", "phase0-codex", "proj")
OUT = Path(sys.argv[1])
report = {"steps": {}, "model_prompts": 0}
env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
env["TERM"] = "xterm-256color"
root = Path(tempfile.mkdtemp(prefix="wmux-cx-", dir="/tmp"))
sock = str(root / "s")


def tmux(*args, check=True):
    r = subprocess.run(["tmux", "-S", sock, *args], capture_output=True, text=True, env=env)
    if check and r.returncode:
        raise RuntimeError(f"tmux {args[0]}: {r.stderr}")
    return r.stdout


def screen():
    return tmux("capture-pane", "-p", "-t", "w:0.0")


def wait(pred, seconds, what):
    deadline = time.time() + seconds
    while time.time() < deadline:
        s = screen()
        if pred(s):
            return s
        time.sleep(0.5)
    raise RuntimeError("timeout: " + what + "\n" + screen()[-1500:])


def rollout(thread):
    files = glob.glob(os.path.expanduser(f"~/.codex/sessions/*/*/*/rollout-*-{thread}.jsonl"))
    return files[0] if files else None


def events(path):
    out = []
    if not path:
        return out
    for line in Path(path).read_text().splitlines():
        try:
            e = json.loads(line)
        except json.JSONDecodeError:
            continue
        payload = e.get("payload", {}) if isinstance(e.get("payload"), dict) else {}
        kind = payload.get("type")
        item = {"type": e.get("type"), "payload_type": kind}
        if kind in ("user_message", "agent_message"):
            item["text"] = (payload.get("message") or "")[:120]
        if kind in ("task_started", "task_complete", "turn_started", "turn_complete"):
            item["keys"] = sorted(payload.keys())[:12]
        out.append(item)
    return out


try:
    tmux("-f", "/dev/null", "new-session", "-d", "-s", "w", "-x", "140", "-y", "45", "-c", PROJECT, "codex")
    s = wait(lambda s: "›" in s or "trust" in s.lower(), 60, "codex ready")
    report["steps"]["startup_screen_tail"] = s.strip().splitlines()[-6:]
    time.sleep(2)
    tid_file = root / "tid.txt"
    tmux("send-keys", "-t", "w:0.0", "-l", f"!printf '%s' \"$CODEX_THREAD_ID\" > {tid_file}")
    time.sleep(0.5)
    tmux("send-keys", "-t", "w:0.0", "Enter")
    deadline = time.time() + 20
    while time.time() < deadline and not (tid_file.exists() and tid_file.read_text()):
        time.sleep(0.3)
    thread = tid_file.read_text() if tid_file.exists() else ""
    report["steps"]["shell_thread_id"] = thread
    time.sleep(2)
    report["steps"]["after_shell_screen_tail"] = screen().strip().splitlines()[-8:]
    if not thread:
        raise RuntimeError("no thread id from ! shell")
    report["steps"]["rollout_after_shell"] = events(rollout(thread))

    # Idle: queue one message from outside.
    q = subprocess.run(["codex", "queue", "--thread", thread, "--message", "Reply with exactly the word WMUXQONE and nothing else."],
                       capture_output=True, text=True, timeout=60, env=env)
    report["model_prompts"] += 1
    report["steps"]["queue_idle"] = {"exit": q.returncode, "stdout": q.stdout[-600:], "stderr": q.stderr[-600:]}
    try:
        wait(lambda s: "WMUXQONE" in s and s.count("WMUXQONE") >= 2, 90, "idle queued reply")
        report["steps"]["idle_reply_seen"] = True
    except RuntimeError as e:
        report["steps"]["idle_reply_seen"] = False
        report["steps"]["idle_timeout_screen"] = str(e)[-1500:]
    time.sleep(3)
    report["steps"]["rollout_after_idle_queue"] = events(rollout(thread))[-12:]

    # Draft: type without Enter, then queue.
    tmux("send-keys", "-t", "w:0.0", "-l", "draft kept here")
    time.sleep(1)
    q = subprocess.run(["codex", "queue", "--thread", thread, "--message", "Reply with exactly the word WMUXQTWO and nothing else."],
                       capture_output=True, text=True, timeout=60, env=env)
    report["model_prompts"] += 1
    report["steps"]["queue_with_draft"] = {"exit": q.returncode, "stdout": q.stdout[-600:], "stderr": q.stderr[-600:]}
    time.sleep(25)
    s = screen()
    report["steps"]["draft_screen_tail"] = s.strip().splitlines()[-10:]
    report["steps"]["draft_still_visible"] = "draft kept here" in s
    report["steps"]["queued_two_ran"] = s.count("WMUXQTWO") >= 2
    report["steps"]["rollout_after_draft_queue"] = events(rollout(thread))[-12:]
finally:
    report["screen_final"] = screen().strip().splitlines()[-15:] if Path(sock).exists() else []
    subprocess.run(["tmux", "-S", sock, "kill-server"], capture_output=True)
    OUT.write_text(json.dumps(report, ensure_ascii=False, indent=2))
    print(json.dumps({k: (v if k != "steps" else list(v)) for k, v in report.items() if k != "screen_final"}, ensure_ascii=False))
