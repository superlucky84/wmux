package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Probe the OS boundary with a disposable shell. This is deliberately
// separate from provider launch: no provider profile is approved yet.
func TestRoleAccess(t *testing.T) {
	const sandbox = "/usr/bin/sandbox-exec"
	if _, err := os.Stat(sandbox); os.IsNotExist(err) {
		t.Skip(err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "src")
	if err = os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	const base = `(version 1)
 (allow default)
 (deny file-write*)
 (deny process-exec)
 (allow process-exec (literal "/bin/bash"))`
	const grant = `(allow file-write* (subpath (param "SRC")))`
	for _, role := range []string{"implementer", "reviewer", "revoked"} {
		profile := base
		if role == "implementer" {
			profile += grant
		}
		cmd := exec.Command(sandbox, "-D", "SRC="+src, "-p", profile, "/bin/bash", "-c", `
   if (echo test > DESIGN.md); then exit 2; fi
   if /bin/echo unexpected; then exit 3; fi
   if (echo "$1" > src/code); then [ "$1" = implementer ]; else [ "$1" != implementer ]; fi
  `, "probe", role)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v %s", role, err, out)
		}
		data, err := os.ReadFile(filepath.Join(src, "code"))
		if err != nil || string(data) != "implementer\n" {
			t.Fatalf("%s %q %v", role, data, err)
		}
		if _, err = os.Stat(filepath.Join(root, "DESIGN.md")); !os.IsNotExist(err) {
			t.Fatal("design not protected")
		}
	}
}
