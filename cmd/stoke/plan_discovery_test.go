package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlanShowsRootSelectorsAndRunDefault(t *testing.T) {
	root := t.TempDir()
	library := `version: 1
groups: {imported_group: [verify]}
default-run: imported_group
tasks:
  prepare: {image: scratch}
  verify: {from: prepare}
`
	if err := os.WriteFile(filepath.Join(root, "library.yaml"), []byte(library), 0600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "stoke.yaml")
	for _, configuredDefault := range []bool{true, false} {
		t.Run(map[bool]string{true: "configured", false: "all-root"}[configuredDefault], func(t *testing.T) {
			document := `version: 1
imports: {tools: ./library.yaml}
groups:
  z_delivery: [test, publish]
  a_checks: [test, extra]
tasks:
  extra: {image: scratch}
  test: {uses: tools/verify}
  publish: {publish: {from: test, destinations: [registry.test/result:v1]}}
`
			defaultLine := "Default run: all root tasks (no default-run; includes publication tasks when declared)\n"
			if configuredDefault {
				document += "default-run: a_checks\n"
				defaultLine = "Default run: group a_checks (test, extra)\n"
			}
			if err := os.WriteFile(file, []byte(document), 0600); err != nil {
				t.Fatal(err)
			}
			for _, targets := range [][]string{nil, {"extra"}, {"a_checks"}} {
				var out, diagnostics bytes.Buffer
				args := append([]string{"plan", "-f", file}, targets...)
				if code := run(args, &out, &diagnostics); code != 0 {
					t.Fatalf("%v: exit=%d diagnostics=%s", targets, code, &diagnostics)
				}
				wantHeader := "Selectable root tasks: extra, publish, test\nTask groups:\n  a_checks: test, extra\n  z_delivery: test, publish\n" + defaultLine
				if !strings.HasPrefix(out.String(), wantHeader) || strings.Contains(out.String(), "imported_group") {
					t.Fatalf("wrong root discovery header: %s", &out)
				}
				var jobs []string
				for line := range strings.SplitSeq(out.String(), "\n") {
					if strings.Contains(line, "\tcache=") {
						jobs = append(jobs, strings.SplitN(line, "\t", 2)[0])
					}
				}
				wantJobs := "extra,test--tools--prepare,test,publish"
				if len(targets) != 0 {
					wantJobs = "extra"
					if targets[0] == "a_checks" {
						wantJobs = "extra,test--tools--prepare,test"
					}
				}
				if got := strings.Join(jobs, ","); got != wantJobs {
					t.Fatalf("%v planned %q, want %q", targets, got, wantJobs)
				}
			}
		})
	}
}

func TestPlanHelpExplainsDiscoveryAndSelection(t *testing.T) {
	var direct bytes.Buffer
	for _, args := range [][]string{{"plan", "--help"}, {"help", "plan"}} {
		var out, diagnostics bytes.Buffer
		if code := run(args, &out, &diagnostics); code != 0 {
			t.Fatalf("%v: exit=%d diagnostics=%s", args, code, &diagnostics)
		}
		got := out.String() + diagnostics.String()
		for _, want := range []string{"Usage: stoke plan", "selectable root tasks", "default-run", "publication", "Options precede targets"} {
			if !strings.Contains(got, want) {
				t.Fatalf("%v missing %q: %s", args, want, got)
			}
		}
		if direct.Len() == 0 {
			direct.WriteString(got)
		} else if direct.String() != got {
			t.Fatalf("help alias differs: %q != %q", got, direct.String())
		}
	}
}
