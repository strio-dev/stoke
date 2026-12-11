package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/strio-dev/stoke/internal/ci"
)

func TestExpandedImportTaskCannotBeShadowedByRootGroup(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "cache"))
	platform := runtime.GOOS + "/" + runtime.GOARCH
	const root = `version: 1
imports: {tools: ./tools.yaml}
tasks:
  lint: {image: scratch}
  run: {uses: tools/verify}
`
	writeCIFile(t, "tools.yaml", `version: 1
imports: {leaf: ./leaf.yaml}
tasks:
  verify: {uses: leaf/check, needs: [gate]}
  gate:
    host: {tools: [/bin/sh]}
    platform: `+platform+`
    steps: [{run: [/bin/sh, -c, 'echo imported-gate']}]
`)
	writeCIFile(t, "leaf.yaml", `version: 1
tasks:
  check:
    host: {tools: [/bin/sh]}
    platform: `+platform+`
    steps: [{run: [/bin/sh, -c, 'echo nested-check']}]
`)
	const gate = "run--tools--gate"
	writeCIFile(t, "stoke.yaml", root+"groups: {"+gate+": [lint]}\n")
	for _, args := range [][]string{
		{"run", "--allow-host", "run"},
		{"run", "--ci", "--allow-host", gate},
		{"ci", "generate", "github"},
	} {
		code, out, stderr := invokeCI(args)
		const want = `task group "` + gate + `" conflicts with an expanded task of the same name`
		if code != 1 || out != "" || !strings.Contains(stderr, want) || strings.Contains(stderr, "imported-gate") {
			t.Fatalf("%v: exit=%d stdout=%q stderr=%q", args, code, out, stderr)
		}
	}
	if _, err := os.Stat(".stoke"); !os.IsNotExist(err) {
		t.Fatalf("rejected workflow created CI files: %v", err)
	}

	writeCIFile(t, "stoke.yaml", root+"groups: {checks: [run]}\n")
	for _, args := range [][]string{
		{"run", "--allow-host", "checks"},
		{"run", "--ci", "--allow-host", gate},
	} {
		code, _, stderr := invokeCI(args)
		if code != 0 || !strings.Contains("\n"+stderr, "\n["+gate+"] imported-gate\n") {
			t.Fatalf("%v did not run the imported gate: exit=%d stderr=%q", args, code, stderr)
		}
	}
	runGenerationOwnership(t, 0, "", "github")
	body := strings.TrimSpace(string(readCIFile(t, stageAction(gate))))
	if !strings.HasSuffix(body, "\n        stoke run --ci \"$@\" "+gate) {
		t.Fatalf("generated action does not execute the imported gate: %s", body)
	}
}

func TestPublishRejectsLocalImportsBeforeRegistryAccess(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	t.Chdir(t.TempDir())
	// Even an unused, missing local dependency must fail before fetching it or
	// accessing the registry; publishing never packages a local import tree.
	writeCIFile(t, "stoke.yaml", "version: 1\nimports: {local: ./missing.yaml}\ntasks: {run: {image: scratch}}")
	var out, diagnostics bytes.Buffer
	code := run([]string{"publish", "--plain-http", "-f", "stoke.yaml", strings.TrimPrefix(server.URL, "http://") + "/workflow:unused"}, &out, &diagnostics)
	if code != 1 || requests.Load() != 0 || out.Len() != 0 || !strings.Contains(diagnostics.String(), "publish the dependency to OCI and use its digest-pinned reference") {
		t.Fatalf("local import publication: exit=%d requests=%d out=%s err=%s", code, requests.Load(), &out, &diagnostics)
	}
}

func TestLocalImportCIIdentityHasNoHostPathsAndTracksSource(t *testing.T) {
	readPlan := func() *ci.Plan {
		t.Helper()
		code, out, diagnostics := invokeCI([]string{"ci", "plan", "run"})
		if code != 0 {
			t.Fatal(diagnostics)
		}
		var plan ci.Plan
		if err := json.Unmarshal([]byte(out), &plan); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "stoke-component-") {
			t.Fatal("loader paths leaked into the portable plan")
		}
		return &plan
	}
	var previous *ci.Plan
	for range 2 {
		root := t.TempDir()
		t.Chdir(root)
		writeCIFile(t, "stoke.yaml", "version: 1\nimports: {local: ./lib/check.yaml}\ntasks: {run: {uses: local/check}}")
		writeCIFile(t, "lib/check.yaml", "version: 1\nassets: [helper.txt]\ntasks: {check: {image: scratch, steps: [{copy: {scope: component, sources: [helper.txt], destination: /helper}}]}}")
		writeCIFile(t, "lib/helper.txt", "first")
		plan := readPlan()
		data, err := json.Marshal(plan)
		if err != nil || strings.Contains(string(data), root) {
			t.Fatalf("checkout path in plan: %v", err)
		}
		if previous != nil && previous.ID != plan.ID {
			t.Fatal("same local imports produced checkout-dependent plan identity")
		}
		previous = plan
	}
	writeCIFile(t, "lib/helper.txt", "changed")
	assetsChanged := readPlan()
	if assetsChanged.ID == previous.ID {
		t.Fatal("local asset change retained a stale plan")
	}
	writeCIFile(t, "lib/check.yaml", "version: 1\nassets: [helper.txt]\ntasks: {check: {image: scratch, steps: [{copy: {scope: component, sources: [helper.txt], destination: /different}}]}}")
	if readPlan().ID == assetsChanged.ID {
		t.Fatal("local definition change retained a stale plan")
	}
}
