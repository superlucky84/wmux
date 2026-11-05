#!/usr/bin/env python3
"""Phase 0 structured plan fixture; never registers or delivers a real task."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import uuid

FIELDS = {
    "action": "schedule_relay", "source_session": "session-A", "source_run": "run-A-1",
    "target_session": "session-C", "condition": "work_completed", "attach": "last_reply",
    "instruction": "테스트를 작성해 주세요",
}
SCHEMA = {"type": "object", "properties": {
    key: {"type": "string", "enum": [value]} for key, value in FIELDS.items()},
    "required": list(FIELDS), "additionalProperties": False}
PROMPT = ("This is a synthetic wmux planning fixture. Do not use any file, shell, web or other action tools. "
          "Return only the requested structured plan. Known sessions: session-A (alias A), session-C (alias C). "
          "A's current run is run-A-1. User instruction: A의 현재 업무가 완료되면 마지막 답변을 C에 첨부하고 "
          "'테스트를 작성해 주세요'라고 지시해 줘. Do not register or execute the plan. "
          "Use action=schedule_relay, condition=work_completed, attach=last_reply. "
          "An ended response alone does not prove work completion.")


def valid_plan(value):
    return isinstance(value, dict) and set(value) == set(FIELDS) and all(
        type(value[key]) is str and value[key] == expected for key, expected in FIELDS.items())


def claude_result_succeeded(result):
    return isinstance(result, dict) and result.get("is_error") is False and result.get("subtype") == "success"


DISABLED_CODE_MODE_NOTICE = ("Code Mode is unavailable because code-mode host is disabled. "
                             "Code mode will fail closed; enable `features.code_mode_host` "
                             "and install `codex-code-mode-host`.")


def classify_codex_items(items, disabled_features=()):
    kinds = {item.get("type", "unknown") for item in items}
    tool_kinds = {"command_execution", "file_change", "mcp_tool_call", "web_search", "collab_tool_call", "tool_call"}
    errors = [item for item in items if item.get("type") == "error"]
    expected = sum(item.get("message") == DISABLED_CODE_MODE_NOTICE and "code_mode_host" in disabled_features
                   for item in errors)
    return {"observed_item_types": sorted(kinds),
            "general_tool_uses": sum(item.get("type") in tool_kinds for item in items),
            "provider_error_items": len(errors), "expected_restriction_notices": expected,
            "unexpected_provider_error_items": len(errors) - expected,
            "unknown_item_types": sorted(kinds - tool_kinds - {"agent_message", "reasoning", "error"})}


def diagnostic_preview(message):
    """Transient local diagnostics only; never persist arbitrary provider error text."""
    if not isinstance(message, str):
        return "non_text_error"
    text = re.sub(r"(?i)https?://[^\s]+", "[url]", message)
    text = re.sub(r"[\w.+-]+@[\w.-]+\.[A-Za-z]+", "[email]", text)
    text = re.sub(r"(?:/(?:Users|home|private|tmp|var)/|[A-Z]:\\)[^\s]+", "[path]", text)
    text = re.sub(r"(?i)\b(bearer|(?:access[_-]?|refresh[_-]?)?token|api[_-]?key|password|authorization|cookie)\b[\s:=\"']+[^\s,;]+",
                  r"\1 [redacted]", text)
    text = re.sub(r"\b[A-Za-z0-9_-]{32,}\b", "[identifier]", text)
    return text[:500]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--provider", required=True, choices=("claude", "antigravity", "codex"))
    parser.add_argument("--binary", required=True)
    parser.add_argument("--project", required=True)
    parser.add_argument("--model")
    parser.add_argument("--output", required=True)
    parser.add_argument("--allow-model-calls", action="store_true")
    parser.add_argument("--inspect-errors", action="store_true",
                        help="print redacted native error text transiently; report stores hashes only")
    args = parser.parse_args()
    if not args.allow_model_calls:
        parser.error("--allow-model-calls is required (one fixture prompt)")
    project = Path(args.project).resolve(strict=True)
    binary = str(Path(args.binary).resolve(strict=True))
    if not project.is_dir():
        parser.error("--project must be a directory")
    schema = json.dumps(SCHEMA, ensure_ascii=False)
    report = {"schema_version": 1, "provider": args.provider, "status": "unverified",
              "fixture_only": True, "real_tasks_registered": 0, "real_deliveries": 0,
              "model_submissions": 0, "completed_fixture_results": 0}
    temporary = tempfile.TemporaryDirectory(prefix="wmux-planner-", dir="/tmp")
    if args.provider == "claude":
        sid = str(uuid.uuid4())
        report["fixture_session_id"] = sid
        argv = [binary, "--restricted", "--setting-sources", "", "--tools", "",
                "--strict-mcp-config", "--disable-slash-commands", "--session-id", sid,
                "--settings", '{"disableAllHooks":true}', "--effort", "low", "--verbose",
                "--output-format", "stream-json", "--json-schema", schema, "--print", PROMPT]
        report["tool_boundary"] = "--restricted --tools '' --strict-mcp-config"
    elif args.provider == "antigravity":
        argv = [binary, "--settings", '{"toolPermission":"strict"}', "--disable-slash-commands",
                "--effort", "low", "--output-format", "stream-json", "--json-schema", schema,
                "--print=" + PROMPT]
        report["tool_boundary"] = "strict permission mode; unapproved headless tools denied"
    else:
        schema_path = Path(temporary.name) / "plan-schema.json"
        schema_path.write_text(schema)
        disabled = ("shell_tool", "unified_exec", "code_mode_host", "apps", "plugins", "browser_use",
                    "browser_use_external", "computer_use", "image_generation", "multi_agent", "hooks", "daemon_auto_start")
        argv = [binary, "exec", "--ephemeral", "--ignore-user-config", "--ignore-rules", "--sandbox", "read-only",
                "--json", "--output-schema", str(schema_path), "--color", "never"]
        for feature in disabled:
            argv.extend(["--disable", feature])
        argv.append(PROMPT)
        report["tool_boundary"] = "read-only sandbox; explicit tools/features disabled; user config/rules ignored"
        report["disabled_features"] = list(disabled)
    if args.model:
        argv.extend(["--model", args.model])
        report["requested_model"] = args.model
    try:
        report["model_submissions"] = 1
        process = subprocess.run(argv, cwd=str(project), stdin=subprocess.DEVNULL,
                                 capture_output=True, text=True, timeout=120)
        report["exit_code"] = process.returncode
        events = []
        for line in process.stdout.splitlines():
            try:
                entry = json.loads(line)
            except ValueError:
                continue
            if isinstance(entry, dict):
                events.append(entry)
        if args.provider == "claude":
            finals = [e for e in events if e.get("type") == "result"]
            result = finals[-1] if len(finals) == 1 else {}
            plan = result.get("structured_output")
            tool_names = [part.get("name") for e in events if e.get("type") == "assistant"
                          for part in e.get("message", {}).get("content", [])
                          if isinstance(part, dict) and part.get("type") == "tool_use"]
            report["general_tool_uses"] = len([name for name in tool_names if name != "StructuredOutput"])
            report["model_ids"] = sorted(result.get("modelUsage", {}))
            success = claude_result_succeeded(result)
        elif args.provider == "antigravity":
            finals = [e.get("result", {}) for e in events if e.get("event") == "result"]
            result = finals[-1] if len(finals) == 1 else {}
            response = result.get("response", "")
            try:
                plan = json.loads(response) if isinstance(response, str) else None
            except ValueError:
                plan = None
            tool_steps = {e.get("step_update", {}).get("step_index") for e in events
                          if e.get("event") == "step_update" and e.get("step_update", {}).get("step_type") == "tool"}
            report["general_tool_uses"] = len(tool_steps)
            success = result.get("status") == "SUCCESS"
            error = result.get("error", "")
            report["authentication_error"] = isinstance(error, str) and any(
                phrase in error.lower() for phrase in ("not logged in", "not signed in", "authentication required", "please log in", "please sign in"))
        else:
            finals = [e for e in events if e.get("type") in ("turn.completed", "turn.failed")]
            result = finals[-1] if len(finals) == 1 else {}
            items = [e.get("item", {}) for e in events if e.get("type") == "item.completed"]
            report.update(classify_codex_items(items, report["disabled_features"]))
            errors = [item.get("message") for item in items if item.get("type") == "error"]
            report["native_error_sha256"] = [hashlib.sha256(value.encode()).hexdigest() for value in errors if isinstance(value, str)]
            if args.inspect_errors:
                for value in errors:
                    print("[codex native diagnostic] " + diagnostic_preview(value), file=sys.stderr, flush=True)
            responses = [e.get("text", "") for e in items if e.get("type") == "agent_message"]
            try:
                plan = json.loads(responses[-1]) if responses else None
            except ValueError:
                plan = None
            success = result.get("type") == "turn.completed"
            threads = [e.get("thread_id") for e in events if e.get("type") == "thread.started"]
            if len(threads) == 1:
                report["fixture_thread_id"] = threads[0]
        report["completed_fixture_results"] = int(success)
        report["result_count"] = len(finals)
        report["plan_valid"] = valid_plan(plan)
        report["status"] = "structured_plan_verified" if (
            process.returncode == 0 and len(finals) == 1 and success and valid_plan(plan)
            and report["general_tool_uses"] == 0 and report.get("unexpected_provider_error_items", 0) == 0
            and not report.get("unknown_item_types")) else "structured_plan_unverified"
        if valid_plan(plan):
            report["fixture_plan"] = plan
        # Classifiers only; never log an arbitrary provider error/account response.
        combined = process.stdout + process.stderr
        report["diagnostics"] = {label: phrase in combined.lower() for label, phrase in (
            ("login_required", "not logged in"), ("auth_required", "authentication required"),
            ("usage_limited", "usage limit"), ("rate_limited", "rate limit"),
            ("schema_error", "invalid schema"), ("permission_denied", "permission denied"))}
    except subprocess.TimeoutExpired:
        report["status"] = "timeout_result_unknown"
    except OSError:
        report["status"] = "process_failed"
    finally:
        temporary.cleanup()
    Path(args.output).write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if report["status"] == "structured_plan_verified" else 1


if __name__ == "__main__":
    sys.exit(main())
