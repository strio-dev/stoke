package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	cooprwire "github.com/strio-dev/coopr/api"
	"github.com/strio-dev/stoke/internal/runner"
)

func TestHumanDiagnosticsPreserveRunJSONAndGatedRetry(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("XDG_STATE_HOME", filepath.Join(root, "state"))
			t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
			contextDir := filepath.Join(root, "context")
			if err := os.Mkdir(contextDir, 0700); err != nil {
				t.Fatal(err)
			}
			command := "printf 'fragment'; printf 'ed\\nsecond\\nlast'; printf errtail >&2"
			if fail {
				command += "; exit 7"
			}
			document := fmt.Sprintf("version: 1\ntasks:\n  check:\n    platform: %s/%s\n    host: {tools: [/bin/sh]}\n    steps: [{run: [/bin/sh, -c, %q]}]\n  artifact:\n    platform: %s/%s\n    needs: [check]\n    host: {tools: [/bin/sh]}\n    steps: [{run: [/bin/sh, -c, 'echo packaged']}]\n", runtime.GOOS, runtime.GOARCH, command, runtime.GOOS, runtime.GOARCH)
			file := filepath.Join(contextDir, "stoke.yaml")
			if err := os.WriteFile(file, []byte(document), 0600); err != nil {
				t.Fatal(err)
			}
			summary := filepath.Join(root, "summary.md")
			if err := os.WriteFile(summary, nil, 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GITHUB_ACTIONS", "true")
			t.Setenv("GITHUB_STEP_SUMMARY", summary)
			output, events := filepath.Join(root, "outputs"), filepath.Join(root, "events.jsonl")
			var out, diagnostics bytes.Buffer
			code := run([]string{"run", "-f", file, "--allow-host", "--output", output, "--events", events, "artifact"}, &out, &diagnostics)
			wantCode, wantStatus := 0, "passed"
			if fail {
				wantCode, wantStatus = 1, "failed"
			}
			var report runner.Report
			if code != wantCode || json.Unmarshal(out.Bytes(), &report) != nil || report.Status != wantStatus {
				t.Fatalf("exit/JSON contract: %d %s %s", code, &out, &diagnostics)
			}
			for _, line := range []string{"[check] fragmented\n", "[check] second\n", "[check] last\n", "[check] errtail\n"} {
				if !strings.Contains(diagnostics.String(), line) {
					t.Fatalf("human log lost attribution: %s", &diagnostics)
				}
			}
			captured, err := os.ReadFile(filepath.Join(output, "check", "stdout.log"))
			if err != nil || string(captured) != "fragmented\nsecond\nlast" {
				t.Fatalf("raw captured stdout changed: %q %v", captured, err)
			}
			stepSummary, err := os.ReadFile(summary)
			if err != nil {
				t.Fatal(err)
			}
			if fail {
				for _, text := range []string{"Failed tasks: check", filepath.Join(report.Directory, "run.json"), "original gated targets: artifact", "fresh --output", "fresh --events"} {
					if !strings.Contains(diagnostics.String(), text) || !strings.Contains(string(stepSummary), text) {
						t.Fatalf("failure guidance missing %q: %s / %s", text, &diagnostics, stepSummary)
					}
				}
				if report.Tasks[1].Status != "skipped" || strings.Contains(diagnostics.String(), "[artifact] packaged") {
					t.Fatal("failed prerequisite did not block artifact")
				}
			} else if len(stepSummary) != 0 || strings.Contains(diagnostics.String(), "Retry") {
				t.Fatal("successful invocation received failure guidance")
			}
		})
	}
}

func TestProviderRetryGuidanceAndSelectedDestinationSafety(t *testing.T) {
	file := filepath.Join(t.TempDir(), "summary")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_STEP_SUMMARY", file)
	report := &runner.Report{Directory: "/retained", Tasks: []runner.TaskResult{{Name: "test--matrix-stable-id", Task: "test", Matrix: map[string]string{"mode": "one"}, Status: "failed", Exports: []cooprwire.ExportResult{{Destination: "reports/<test>", Status: "passed"}}}}}
	before, _ := json.Marshal(report)
	var out bytes.Buffer
	printFailureSummary(&out, report, nil, runner.Options{OutputDir: "/prior-output", EventPath: "/prior-events"}, true, nil)
	for _, text := range []string{"Failed tasks: test[mode=one]", "GitHub's Re-run job", "native prerequisites", "rerun the workflow and its gates", "must be absent", "reports/<test>"} {
		if !strings.Contains(out.String(), text) {
			t.Fatalf("missing safe native retry guidance %q: %s", text, &out)
		}
	}
	afterJSON, _ := json.Marshal(report)
	if !bytes.Equal(before, afterJSON) {
		t.Fatal("human summary mutated machine-readable task identity")
	}
	if strings.Contains(out.String(), "ci run --job") || strings.Contains(out.String(), "fresh --output") {
		t.Fatal("native retry suggested editing invocation/gates")
	}
	data, _ := os.ReadFile(file)
	if strings.Contains(string(data), "<test>") || !strings.Contains(string(data), "&lt;test&gt;") {
		t.Fatal("untrusted Markdown/HTML was not escaped")
	}
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("GITLAB_CI", "true")
	out.Reset()
	printFailureSummary(&out, report, []string{"artifact"}, runner.Options{}, false, nil)
	after, _ := os.ReadFile(file)
	if !bytes.Equal(data, after) || !strings.Contains(out.String(), "original gated targets: artifact") || strings.Contains(out.String(), "GitHub") {
		t.Fatal("GitLab direct invocation acquired GitHub retry behavior")
	}
	report.Tasks[0].Status = "passed"
	out.Reset()
	printFailureSummary(&out, report, []string{"artifact"}, runner.Options{}, false, nil)
	if strings.Contains(out.String(), "Failed tasks:") || !strings.Contains(out.String(), "Workflow failed") {
		t.Fatal("post-task cleanup/report failure fabricated a failed task")
	}
}

func TestNativeCIFailureSummaryKeepsReportJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(state, "state"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(state, "cache"))
	writeCIFile(t, "stoke.yaml", fmt.Sprintf("version: 1\ntasks:\n  check:\n    platform: %s/%s\n    host: {tools: [/bin/sh]}\n    steps: [{run: [/bin/sh, -c, 'echo failed; exit 7']}]\n", runtime.GOOS, runtime.GOARCH))
	summary := filepath.Join(t.TempDir(), "summary")
	if err := os.WriteFile(summary, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	code, out, stderr := invokeCI([]string{"run", "--ci", "--allow-host", "check"})
	var report runner.Report
	if code != 1 || json.Unmarshal([]byte(out), &report) != nil || report.Status != "failed" {
		t.Fatalf("native CI JSON/exit contract: %d %s %s", code, out, stderr)
	}
	data, _ := os.ReadFile(summary)
	if !strings.Contains(stderr, "Failed tasks: check") || !strings.Contains(string(data), "Re-run job") || !strings.Contains(string(data), filepath.Join(report.Directory, "run.json")) {
		t.Fatalf("native failure summary missing: %s / %s", stderr, data)
	}
}

func TestCacheOnlyRestoreGuidanceNamesProducerAndPreservesJSON(t *testing.T) {
	for _, github := range []string{"", "true"} {
		t.Run("github="+github, func(t *testing.T) {
			t.Setenv("GITHUB_ACTIONS", github)
			t.Setenv("GITHUB_STEP_SUMMARY", "")
			cause := errors.New("required cache result unavailable")
			runErr := errors.Join(
				fmt.Errorf("task other: %w", &runner.CIRestoreError{Producer: "other", Err: cause}),
				fmt.Errorf("task build: %w", &runner.CIRestoreError{Producer: "build", Err: cause}),
				&runner.CIRestoreError{Producer: "build", Err: cause},
			)
			report := &runner.Report{Directory: "/retained", Status: "failed", Error: runErr.Error(), Tasks: []runner.TaskResult{
				{Name: "build", Task: "build", Status: "failed", Error: cause.Error()},
				{Name: "test", Task: "test", Status: "skipped"},
			}}
			before, _ := json.Marshal(report)
			var out bytes.Buffer
			printFailureSummary(&out, report, []string{"test"}, runner.Options{}, true, runErr)
			for _, text := range []string{`producer "build"`, "If the reported cause is an unavailable producer cache entry", "--cache-to", "--cache-from", "same repository", "working credentials", "same actual storage", "same job", "--co-locate", "Fix the reported cause before rerunning", "original success gates", "Do not invoke a CI task directly"} {
				if !strings.Contains(out.String(), text) {
					t.Fatalf("missing restoration guidance %q: %s", text, &out)
				}
			}
			if strings.Count(out.String(), `producer "build"`) != 1 || strings.Index(out.String(), `producer "build"`) > strings.Index(out.String(), `producer "other"`) {
				t.Fatalf("producer guidance is duplicated or unordered: %s", &out)
			}
			if strings.Contains(out.String(), "Re-run job to retry") || strings.Contains(out.String(), "Retry through the CI provider") {
				t.Fatalf("generic retry obscured cache correction: %s", &out)
			}
			after, _ := json.Marshal(report)
			if !bytes.Equal(before, after) {
				t.Fatal("restoration guidance changed report JSON")
			}
		})
	}
}

// The ordinary API failure fixture exercises the CLI handoff of a failed
// cache-only engine request; the selected consumer must remain skipped.
func TestNativeCIRestoreFailureGuidanceKeepsConsumerSkipped(t *testing.T) {
	for _, tc := range []struct{ name, cause string }{
		{"unavailable-cache", "required cache result unavailable for stage 0"},
		{"missing-checkout-input", `select captured COPY/ADD source: copier: stat: "/message.txt": no such file or directory`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, engine, _ := executionCleanupFixture(t)
			t.Setenv("STOKE_CLEANUP_CODE", "execution_failed")
			t.Setenv("STOKE_CLEANUP_MESSAGE", tc.cause)
			t.Setenv("GITHUB_ACTIONS", "true")
			t.Setenv("GITHUB_STEP_SUMMARY", "")
			writeCIFile(t, "stoke.yaml", "version: 1\nassets: [defs/image.coopr]\ntasks:\n  build:\n    coopr: {files: [defs/image.coopr], files-from: component}\n  test: {from: build, cache: false}\n")
			code, out, stderr := invokeCI([]string{"run", "--ci", "--context", "caller", "--coopr-binary", engine, "test"})
			var report runner.Report
			if code != 1 || json.Unmarshal([]byte(out), &report) != nil || report.Status != "failed" || len(report.Tasks) != 2 || report.Tasks[0].Status != "failed" || report.Tasks[1].Status != "skipped" {
				t.Fatalf("restore failure changed JSON or admitted consumer: exit=%d out=%s stderr=%s", code, out, stderr)
			}
			if !strings.Contains(report.Tasks[0].Error, tc.cause) {
				t.Fatalf("original cause lost in JSON: %s", out)
			}
			for _, text := range []string{`producer "build"`, tc.cause, "If the reported cause is an unavailable producer cache entry, check", "--cache-to", "--cache-from", "For that cache case", "--co-locate", "Fix the reported cause before rerunning", "original success gates"} {
				if !strings.Contains(stderr, text) {
					t.Fatalf("CLI lost conditional restore guidance %q: %s", text, stderr)
				}
			}
			if strings.Contains(stderr, "After correcting the cache or job configuration") {
				t.Fatalf("CLI prescribed cache changes regardless of cause: %s", stderr)
			}
		})
	}
}
