"""Admission checks after an owned Antigravity native command-child proof."""
from dataclasses import asdict, replace
import hashlib
from pathlib import Path
import sys
import uuid

from binding import (BindingError, Membership, NativeIdentity, capture_pane, check_native,
                     make_binding, recheck)


def antigravity_identity(pane, rows, pid, start, project):
    if pane.pid != pid or pane.process_started != start or pane.project != str(project):
        raise BindingError("native_command_child_target_changed")
    children = [row for row in rows if row.get("event") == "CommandChild"]
    cids = {row.get("conversation_id") for row in rows}
    if (len(children) != 1 or len(cids) != 1 or children[0].get("owned_process_chain") is not True
            or children[0].get("environment_conversation_matches") is not True
            or children[0].get("rpc_trajectory_bound") is not True):
        raise BindingError("native_command_child_proof_unverified")
    native = NativeIdentity("antigravity", children[0].get("conversation_id"), pid, start, str(project),
                            "antigravity_command_child", ())
    check_native(pane, native)
    return native


def check_antigravity_fixture(tmux, socket_path, project, pid, start, read_events):
    target = tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_id}").strip()
    observed_pids, server_pids = set(), set()
    def pane(pane_id):
        current = capture_pane(tmux, socket_path, pane_id)
        observed_pids.add(current.pid)
        server_pids.add(current.server_pid)
        return current
    selected_pane = pane(target)
    selected_native = antigravity_identity(selected_pane, read_events(), pid, start, project)
    member = [Membership(str(uuid.uuid4()), str(uuid.uuid4()), 1, True)]
    selected = make_binding(member[0], selected_pane, selected_native)
    cases = {}
    def exercise(name, binding, current_member, current_target=target, expected=None, after_native=None, mutate=False):
        reads = 0
        def native(current):
            nonlocal reads
            reads += 1
            value = antigravity_identity(current, read_events(), pid, start, project)
            if after_native is not None:
                after_native()
            return replace(value, native_id=str(uuid.uuid4())) if mutate else value
        reason = None
        try:
            recheck(binding, lambda: current_member[0], lambda: pane(current_target), native)
        except BindingError as error:
            reason = str(error)
        cases[name] = {"passed": reason == expected, "expected_reason": expected,
                       "reason": reason, "native_identity_reads": reads, "additional_model_inputs": 0}
        if reason != expected:
            raise BindingError("fixture_unexpected_outcome_" + name)
        return cases[name]
    exercise("confirm_native_command_child", selected, member)
    exercise("different_controller", selected, [replace(member[0], controller_id=str(uuid.uuid4()))],
             expected="membership_target_changed")
    exercise("different_session", selected, [replace(member[0], session_id=str(uuid.uuid4()))],
             expected="membership_target_changed")
    member[0] = replace(member[0], epoch=2, active=False)
    exercise("excluded_membership", selected, member, expected="membership_inactive")
    member[0] = replace(member[0], epoch=3, active=True)
    exercise("old_membership_after_rejoin", selected, member, expected="membership_epoch_changed")
    rejoined = make_binding(member[0], selected_pane, selected_native)
    exercise("confirm_rejoined_membership", rejoined, member)
    details = exercise("changed_native_proof", rejoined, member, mutate=True, expected="native_binding_changed")
    details["mutation_scope"] = "synthetic native evidence mutation; native conversation was not switched"
    def change_membership():
        member[0] = replace(member[0], epoch=4)
    exercise("membership_changes_during_read", rejoined, member, after_native=change_membership,
             expected="membership_epoch_changed")
    member[0] = rejoined.membership
    if pane(target) != selected_pane:
        raise BindingError("fixture_native_changed_during_membership_checks")
    tmux("new-window", "-d", "-t", "fixture", "-n", "other", "-c", str(project),
         sys.executable, "-c", "import time; time.sleep(60)")
    other = tmux("display-message", "-p", "-t", "fixture:1.0", "#{pane_id}").strip()
    exercise("other_owned_pane", rejoined, member, current_target=other, expected="pane_binding_changed")
    def respawn():
        tmux("respawn-pane", "-k", "-t", target, "-c", str(project),
             sys.executable, "-c", "import time; time.sleep(60)")
    exercise("pane_respawn_during_read", rejoined, member, after_native=respawn, expected="pane_binding_changed")
    replacement = pane(target)
    if replacement.pane_id != selected_pane.pane_id or replacement.pid == selected_pane.pid:
        raise BindingError("fixture_pane_respawn_not_verified")
    details = exercise("old_invitation_after_respawn", rejoined, member, expected="pane_binding_changed")
    if details["native_identity_reads"] != 0:
        raise BindingError("fixture_replacement_native_proof_was_read")
    tmux("kill-server")
    tmux("new-session", "-d", "-s", "fixture", "-c", str(project),
         sys.executable, "-c", "import time; time.sleep(60)")
    reused = tmux("display-message", "-p", "-t", "fixture:0.0", "#{pane_id}").strip()
    details = exercise("server_replaced_at_same_socket_path", rejoined, member, current_target=reused,
                       expected="tmux_server_changed")
    if reused != target or details["native_identity_reads"] != 0:
        raise BindingError("fixture_server_reuse_not_verified")
    return {"status": "antigravity_cooperative_invitation_verified", "fixture_only": True,
            "scope": "fresh owned command-child proof followed by controller-side admission checks",
            "additional_model_inputs": 0, "product_membership_registry_verified": False,
            "membership_checks_preserved_native_pane": True, "same_pane_id_new_pid_observed": True,
            "same_socket_path_and_pane_id_reused": True, "binding_observed": {"pane": asdict(selected_pane), "native": asdict(selected_native)},
            "observed_pane_pids": sorted(observed_pids), "observed_tmux_server_pids": sorted(server_pids),
            "case_count": len(cases), "cases": cases,
            "source_sha256": {name: hashlib.sha256(Path(__file__).with_name(name).read_bytes()).hexdigest()
                              for name in ("binding.py", "cooperative.py")}}
