"""Explicit /status observation in owned empty fixture composers only."""
import re
import time

from binding import BindingError, NativeIdentity, check_native


SESSION = re.compile(r"(?m)^\s*Session:\s*([0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})\s*$")
NEW_LOCATION_PROMPT = "Where should the new conversation run?"


def current_worktree_choice(screen):
    return (NEW_LOCATION_PROMPT in screen
            and re.search(r"(?m)^\s*›\s*1\. Use current Git worktree\s{2,}Keep using the current working directory\s*$", screen) is not None)


def status_id(screen):
    values = set(SESSION.findall(screen))
    if len(values) != 1:
        raise BindingError("codex_status_thread_unavailable_or_ambiguous")
    return next(iter(values))


def composer(screen):
    if NEW_LOCATION_PROMPT in screen or "Where should the forked conversation run?" in screen:
        return ""
    lines = screen.rstrip().splitlines()
    for index in range(len(lines) - 1, max(-1, len(lines) - 11), -1):
        if lines[index].lstrip().startswith("›"):
            if re.match(r"\s*›\s*\d+\.\s", lines[index]):
                return ""
            return "\n".join(lines[index:])
    return ""


def status_shapes(screen):
    shapes = []
    for line in screen.splitlines():
        if "session" not in line.lower():
            continue
        pieces = re.split(r"(?i)(session|[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})", line)
        value = ""
        for piece in pieces:
            if piece.lower() == "session":
                value += "Session"
            elif re.fullmatch(r"[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}", piece):
                value += "<uuid>"
            else:
                value += "".join(character if character in " \t:│┃╭╮╰╯─[]()./-" else "x" for character in piece)
        shapes.append(value[:240])
    return shapes[:4]


def read_codex_identity(pane, tmux):
    """The caller owns this fixture; this is not automatic input into user panes."""
    def capture():
        return tmux("capture-pane", "-p", "-t", pane.pane_id)
    before = capture()
    if "Trust this folder?" in before:
        raise BindingError("codex_fixture_trust_required")
    if not composer(before):
        raise BindingError("codex_fixture_composer_not_ready")
    if "/status" in composer(before):
        raise BindingError("codex_status_command_already_pending")
    previous_rows = len(SESSION.findall(before))
    tmux("send-keys", "-t", pane.pane_id, "-l", "--", "/status")
    deadline = time.monotonic() + 5
    while time.monotonic() < deadline:
        visible = capture()
        if "/status" in composer(visible):
            break
        time.sleep(.05)
    else:
        raise BindingError("codex_status_command_not_visible")
    tmux("send-keys", "-t", pane.pane_id, "Enter")
    try:
        deadline = time.monotonic() + 5
        while time.monotonic() < deadline:
            visible = capture()
            pending = "/status" in composer(visible)
            if composer(visible) and not pending:
                try:
                    native_id = status_id(visible)
                except BindingError:
                    pass
                else:
                    native = NativeIdentity("codex", native_id, pane.pid, pane.process_started, pane.project,
                                            "codex_explicit_status", ())
                    check_native(pane, native)
                    return native
            time.sleep(.05)
        error = BindingError("codex_status_thread_unavailable_or_ambiguous")
        error.observation = {"previous_session_rows": previous_rows,
                             "observed_session_rows": len(SESSION.findall(visible)),
                             "observed_distinct_ids": len(set(SESSION.findall(visible))),
                             "composer_command_pending": pending,
                             "session_line_shapes": status_shapes(visible),
                             "known_labels": {label: label in visible.lower() for label in
                                              ("/status", "session", "model", "trust", "update", "loading", "error", "shortcuts")},
                             "bottom_line_shapes": ["".join(character if character in " \t:›│┃╭╮╰╯─[]()./-?" else "x" for character in line)[:180]
                                                    for line in visible.splitlines()[-12:]]}
        raise error
    finally:
        tmux("send-keys", "-t", pane.pane_id, "Escape")
