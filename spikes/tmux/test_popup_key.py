import subprocess
import unittest
from unittest import mock

import popup_key_probe
from popup_key_probe import binding_line, slot


def reply(code=0, out="", err=""):
    return subprocess.CompletedProcess([], code, out, err)


class KeySlotTests(unittest.TestCase):
    """The slot is read from the full table; a per-key query only validates the key name."""

    TABLE = ("bind-key    -T prefix p       previous-window\n"
             "bind-key    -T prefix M-p     previous-window -a\n"
             "bind-key -r -T prefix Up      select-pane -U\n")

    def run_slot(self, per_key, table, key="F12", name="prefix"):
        def query(socket, *arguments):
            return per_key if len(arguments) == 4 else table
        with mock.patch.object(popup_key_probe, "query", side_effect=query):
            return slot("/unused", name, key)

    def test_tmux_3_7_empty_per_key_output_is_resolved_from_the_full_table(self):
        # tmux 3.7.x: a single match goes to the status line and an unbound key exits 0, both with empty output.
        for key, expected in (("p", "occupied"), ("Up", "occupied"), ("F12", "unbound"), ("P", "unbound")):
            self.assertEqual(expected, self.run_slot(reply(), reply(out=self.TABLE), key))

    def test_older_and_newer_per_key_errors_still_mean_a_valid_name(self):
        self.assertEqual("unbound", self.run_slot(reply(1, err="unknown key: F12\n"), reply(out=self.TABLE)))
        self.assertEqual("occupied", self.run_slot(reply(out="bind-key -T prefix p previous-window\n"),
                                                   reply(out=self.TABLE), "p"))

    def test_untrusted_listings_are_indeterminate_not_free(self):
        cases = (
            (reply(1, err="invalid key: not-a-key\n"), reply(out=self.TABLE)),
            (reply(1, err="table wmux-absent doesn't exist\n"), reply(out=self.TABLE)),
            (reply(), reply(1, err="table wmux-absent doesn't exist\n")),
            (reply(), reply(out="")),  # tmux 3.7.x prints a one-binding table on the status line
            (reply(), reply(out="bind-key -T root p previous-window\n")),
            (reply(), reply(out="something unexpected\n")),
            (reply(), reply(out=self.TABLE, err="warning\n")),
        )
        for per_key, table in cases:
            self.assertEqual("indeterminate", self.run_slot(per_key, table))

    def test_binding_text_is_compared_with_version_padding_removed(self):
        def query(socket, *arguments):
            return reply() if len(arguments) == 4 else reply(out="bind-key  -T prefix p  previous-window\n")
        with mock.patch.object(popup_key_probe, "query", side_effect=query):
            self.assertEqual("bind-key -T prefix p previous-window", binding_line("/unused", "prefix", "p"))


if __name__ == "__main__":
    unittest.main()
