"""Private file publication fixture, not a general installer or native config API."""
import hashlib
import os
from pathlib import Path
import re
import tempfile

from binding import BindingError
from session_command import read_private, write_result

BEGIN, END = b"# WMUX_FIXTURE_STATE_BEGIN\n", b"# WMUX_FIXTURE_STATE_END\n"


def digest(body):
    return hashlib.sha256(body).hexdigest()


def with_states(body, states):
    import json
    lines = []
    for key, state in sorted(states.items()):
        lines.append("[hooks.state." + json.dumps(key) + "]")
        for field, value in sorted(state.items()):
            if field == "enabled" and type(value) is bool:
                lines.append("enabled = " + ("true" if value else "false"))
            elif field == "trusted_hash" and isinstance(value, str) and re.fullmatch(r"sha256:[0-9a-f]{64}", value):
                lines.append("trusted_hash = " + json.dumps(value))
            else:
                raise BindingError("fixture_state_not_reviewed_shape")
        lines.append("")
    block = BEGIN + ("\n".join(lines) + "\n").encode() + END
    if not body.count(BEGIN) and not body.count(END):
        return body + (b"\n" if body and not body.endswith(b"\n") else b"") + block
    if body.count(BEGIN) != 1 or body.count(END) != 1 or body.index(BEGIN) >= body.index(END):
        raise BindingError("fixture_state_markers_invalid")
    start, finish = body.index(BEGIN), body.index(END) + len(END)
    return body[:start] + block + body[finish:]


def checked_target(project):
    project = Path(project).resolve(strict=True)
    path = project / ".codex" / "config.toml"
    if path.is_symlink() or path.parent.is_symlink() or not path.is_file():
        raise BindingError("fixture_target_changed")
    return path


def publish(project, before, after):
    """Detect already-visible changes; external writers can race the last check."""
    path = checked_target(project)
    if path.read_bytes() != before:
        raise BindingError("fixture_config_changed_before_publish")
    descriptor, temporary = tempfile.mkstemp(prefix=".wmux-publish-", dir=str(path.parent))
    try:
        with os.fdopen(descriptor, "wb") as stream:
            stream.write(after)
            stream.flush()
            os.fsync(stream.fileno())
        if checked_target(project) != path or path.read_bytes() != before:
            raise BindingError("fixture_config_changed_before_publish")
        os.replace(temporary, path)
    finally:
        Path(temporary).unlink(missing_ok=True)


def prepare(request_path, project, before, after):
    target = checked_target(project)
    write_result(request_path, {"fixture_only": True, "project": str(Path(project).resolve()),
        "target": str(target), "before_sha256": digest(before), "after_sha256": digest(after),
        "after_utf8": after.decode()})


def transaction(request_path):
    request_path = Path(request_path)
    request = read_private(request_path)
    if request.get("fixture_only") is not True or not isinstance(request.get("after_utf8"), str):
        raise BindingError("fixture_publish_request_invalid")
    target = checked_target(request["project"])
    if str(target) != request.get("target") or not re.fullmatch(r"[0-9a-f]{64}", request.get("before_sha256", "")):
        raise BindingError("fixture_publish_target_invalid")
    after = request["after_utf8"].encode()
    if digest(after) != request.get("after_sha256"):
        raise BindingError("fixture_publish_after_hash_invalid")
    return request, target, after


def child_publish(request_path, crash_after_publish=False):
    request, target, after = transaction(request_path)
    before = target.read_bytes()
    if digest(before) != request["before_sha256"]:
        raise BindingError("fixture_config_changed_before_publish")
    journal = Path(request_path).with_suffix(".journal.json")
    write_result(journal, {key: request[key] for key in ("project", "target", "before_sha256", "after_sha256")})
    publish(request["project"], before, after)
    if crash_after_publish:
        os._exit(17)
    write_result(Path(request_path).with_suffix(".ack.json"), {"published": True})


def reconcile(request_path):
    request, target, after = transaction(request_path)
    journal = read_private(Path(request_path).with_suffix(".journal.json"))
    if any(journal.get(key) != request[key] for key in ("project", "target", "before_sha256", "after_sha256")):
        raise BindingError("fixture_publish_journal_mismatch")
    current = digest(target.read_bytes())
    if current == request["after_sha256"]:
        return "committed"
    if current == request["before_sha256"]:
        return "not_applied"
    return "conflict_preserved"
