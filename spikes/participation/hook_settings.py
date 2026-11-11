"""Owned hook edits for Phase 0 JSON fixtures; this is not a product installer."""
from copy import deepcopy

from binding import BindingError


def validate(document):
    if not isinstance(document, dict) or not isinstance(document.get("hooks", {}), dict):
        raise BindingError("settings_invalid")
    for groups in document.get("hooks", {}).values():
        if not isinstance(groups, list):
            raise BindingError("settings_invalid")
        for group in groups:
            if (not isinstance(group, dict) or not isinstance(group.get("hooks"), list)
                    or not all(isinstance(handler, dict) for handler in group["hooks"])):
                raise BindingError("settings_invalid")


def edit_hooks(document, owned, remove=False, expect_installed=False):
    """Preserve all other entries. Missing/changed owned entries block removal."""
    validate(document)
    validate({"hooks": {event: [group] for event, group in owned.items()}})
    result = deepcopy(document)
    hooks = result.setdefault("hooks", {})
    for event, group in owned.items():
        rows = hooks.setdefault(event, [])
        count = rows.count(group)
        if count > 1 or ((remove or expect_installed) and count != 1):
            raise BindingError("owned_hook_conflict")
        # A changed timeout/matcher around the same handler is not a new install.
        same_handler = [row for row in rows if row.get("hooks") == group["hooks"]]
        if len(same_handler) != count:
            raise BindingError("owned_hook_conflict")
        if remove:
            rows.remove(group)
            if not rows:
                del hooks[event]
        elif not count:
            rows.append(deepcopy(group))
    if not hooks:
        del result["hooks"]
    return result
