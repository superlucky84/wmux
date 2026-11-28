"""Claude Code 2.1.326 in an owned tmux server: registry, `!` ancestry, peer delivery and its transcript receipt.

The fixture uses a dedicated test folder (trusted once in Claude), no tools, safe mode and low effort. It reads the
registry and transcript of its own session only.
"""
import glob
import hashlib
import json
import os
import socket
import subprocess
import sys
import tempfile
import time
import uuid
from pathlib import Path

PROJECT = Path(__file__).resolve().parents[2] / ".cache" / "phase2-claude" / "proj"
OUT = Path(sys.argv[1])
ROOT = Path(os.environ.get("CLAUDE_CONFIG_DIR", str(Path.home() / ".claude")))
report = {"steps": {}, "model_prompts": 0, "statuses_seen": []}
env = {k: v for k, v in os.environ.items() if k not in ("TMUX", "TMUX_PANE")}
env["TERM"] = "xterm-256color"
work = Path(tempfile.mkdtemp(prefix="wmux-cl-", dir="/tmp"))
sock = str(work / "s")
sid = str(uuid.uuid4())


def tmux(*args):
    return subprocess.run(["tmux", "-S", sock, *args], capture_output=True, text=True, env=env).stdout


def screen():
    return tmux("capture-pane", "-p", "-t", "w:0.0")


def wait(pred, seconds):
    deadline = time.time() + seconds
    while time.time() < deadline:
        value = pred()
        if value:
            return value
        time.sleep(0.4)
    return None


def registry(pid):
    try:
        data = json.loads((ROOT / "sessions" / f"{pid}.json").read_text())
    except (OSError, ValueError):
        return None
    status = data.get("status")
    if status and (not report["statuses_seen"] or report["statuses_seen"][-1] != status):
        report["statuses_seen"].append(status)
    return data


def transcript():
    paths = glob.glob(str(ROOT / "projects" / "*" / (sid + ".jsonl")))
    entries = []
    if len(paths) == 1:
        for line in Path(paths[0]).read_text().splitlines():
            try:
                entries.append(json.loads(line))
            except ValueError:
                pass
    return entries


def text_of(entry):
    content = (entry.get("message") or {}).get("content")
    if isinstance(content, str):
        return content
    if isinstance(content, list):
        return " ".join(c.get("text", "") for c in content if isinstance(c, dict))
    return ""


def send_peer(pid, data, body, message_id):
    endpoint = data["messagingSocketPath"]
    digest = hashlib.sha256(os.path.abspath(endpoint).encode()).hexdigest()
    key = json.loads((ROOT / "sessions" / f"{pid}.{digest}.key").read_text()).get("peerToken")
    frame = {"type": "user", "message": {"role": "user", "content": body}, "priority": "next", "from": "wmux-phase2",
             "msgV": 1, "msg_id": message_id, "session_id": sid}
    payload = (json.dumps({"type": "auth", "token": key}) + "\n" + json.dumps(frame, ensure_ascii=False) + "\n").encode()
    s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    s.settimeout(5)
    s.connect(endpoint)
    s.sendall(payload)
    s.shutdown(socket.SHUT_WR)
    answer = b""
    try:
        while True:
            part = s.recv(4096)
            if not part:
                break
            answer += part
    except socket.timeout:
        answer += b"<timeout>"
    s.close()
    return answer.decode(errors="replace")[:300]


def receipt(message_id):
    for e in transcript():
        origin = e.get("origin") or {}
        if isinstance(origin, dict) and origin.get("msg_id") == message_id:
            return {"type": e.get("type"), "uuid": e.get("uuid"), "origin_keys": sorted(origin.keys()),
                    "verifiedPeerPid": origin.get("verifiedPeerPid")}
    return None


def reply_after(token):
    for e in transcript():
        if e.get("type") == "assistant" and token in text_of(e):
            return {"uuid": e.get("uuid"), "parentUuid": e.get("parentUuid"), "stop": (e.get("message") or {}).get("stop_reason")}
    return None


try:
    PROJECT.mkdir(parents=True, exist_ok=True)
    (PROJECT / "README.md").write_text("wmux Phase 2 Claude test folder. Safe to delete.\n")
    tmux("-f", "/dev/null", "new-session", "-d", "-s", "w", "-x", "150", "-y", "50", "-c", str(PROJECT), "claude", "--session-id", sid,
         "--name", "wmux-phase2-" + sid[:8], "--safe-mode", "--tools", "", "--effort", "low", "--strict-mcp-config")
    pid = int(tmux("display-message", "-p", "-t", "w:0.0", "#{pane_pid}").strip())
    first = wait(lambda: screen() if ("trust" in screen().lower() or "❯" in screen() or ">" in screen()) else None, 40) or ""
    if "trust" in first.lower():
        report["steps"]["trust_prompt"] = [l for l in first.splitlines() if l.strip()][-8:]
        tmux("send-keys", "-t", "w:0.0", "Enter")
        time.sleep(3)
    data = wait(lambda: registry(pid), 40)
    report["steps"]["registry_keys"] = sorted(data.keys()) if data else None
    report["steps"]["registry_status_idle"] = wait(lambda: (registry(pid) or {}).get("status") == "idle", 40)
    report["steps"]["screen_ready"] = [l for l in screen().splitlines() if l.strip()][-6:]

    chain = work / "chain.txt"
    tmux("send-keys", "-t", "w:0.0", "-l", f"!printenv TMUX_PANE > {chain}; p=$$; while [ $p -gt 1 ]; do ps -o pid=,comm= -p $p >> {chain}; p=$(ps -o ppid= -p $p | tr -d ' '); done")
    time.sleep(0.5)
    tmux("send-keys", "-t", "w:0.0", "Enter")
    wait(lambda: chain.exists() and chain.read_text().count("\n") >= 2, 20)
    time.sleep(2)
    lines = chain.read_text().splitlines() if chain.exists() else []
    report["steps"]["bang_tmux_pane"] = lines[0] if lines else None
    report["steps"]["bang_ancestry_includes_claude"] = any(l.split()[0] == str(pid) for l in lines[1:] if l.split())
    report["steps"]["bang_ancestry"] = [" ".join(l.split()[:1] + [os.path.basename(l.split()[-1])]) for l in lines[1:6] if l.split()]
    wait(lambda: (registry(pid) or {}).get("status") == "idle", 60)
    time.sleep(1)

    m1 = str(uuid.uuid4())
    report["steps"]["peer_idle_answer"] = send_peer(pid, registry(pid), "Reply with exactly the word WMUXPEERONE and nothing else.", m1)
    report["model_prompts"] += 1
    report["steps"]["peer_idle_receipt"] = wait(lambda: receipt(m1), 60)
    report["steps"]["peer_idle_reply"] = wait(lambda: reply_after("WMUXPEERONE"), 90)
    report["steps"]["idle_after_reply"] = wait(lambda: (registry(pid) or {}).get("status") == "idle", 60)

    tmux("send-keys", "-t", "w:0.0", "-l", "draft kept here")
    time.sleep(1)
    m2 = str(uuid.uuid4())
    report["steps"]["peer_draft_answer"] = send_peer(pid, registry(pid), "Reply with exactly the word WMUXPEERTWO and nothing else.", m2)
    report["model_prompts"] += 1
    report["steps"]["peer_draft_receipt"] = wait(lambda: receipt(m2), 60)
    report["steps"]["peer_draft_reply"] = wait(lambda: reply_after("WMUXPEERTWO"), 90)
    time.sleep(2)
    report["steps"]["draft_still_visible"] = "draft kept here" in screen()
    report["steps"]["screen_after_draft"] = [l for l in screen().splitlines() if l.strip()][-8:]
    report["steps"]["transcript_types"] = sorted({e.get("type") for e in transcript() if e.get("type")})
finally:
    subprocess.run(["tmux", "-S", sock, "kill-server"], capture_output=True)
    OUT.write_text(json.dumps(report, ensure_ascii=False, indent=2))
    print(json.dumps(report, ensure_ascii=False)[:3500])
