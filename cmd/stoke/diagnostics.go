package main

import (
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/strio-dev/stoke/internal/runner"
	"github.com/strio-dev/stoke/internal/workflow"
)

// Use the retained report for human diagnostics; stdout remains the JSON result.
func printFailureSummary(out io.Writer, report *runner.Report, targets []string, options runner.Options, nativeCI bool, runErr error) {
	if report == nil {
		return
	}
	var text strings.Builder
	failed, exports := []string{}, []string{}
	for _, task := range report.Tasks {
		if task.Status == "failed" {
			failed = append(failed, workflow.Job{Name: task.Name, Task: task.Task, Matrix: task.Matrix}.Label())
		}
		for _, export := range task.Exports {
			if export.Destination != "" && !slices.Contains(exports, export.Destination) {
				exports = append(exports, export.Destination)
			}
		}
	}
	if len(failed) != 0 {
		fmt.Fprintf(&text, "Failed tasks: %s\n", strings.Join(failed, ", "))
	} else {
		text.WriteString("Workflow failed; inspect the retained report.\n")
	}
	fmt.Fprintf(&text, "Report: %s\n", filepath.Join(report.Directory, "run.json"))
	if nativeCI {
		var producers []string
		var collect func(error)
		collect = func(err error) {
			switch err := err.(type) {
			case *runner.CIRestoreError:
				producers = append(producers, err.Producer)
			case interface{ Unwrap() []error }:
				for _, cause := range err.Unwrap() {
					collect(cause)
				}
			case interface{ Unwrap() error }:
				collect(err.Unwrap())
			}
		}
		collect(runErr)
		slices.Sort(producers)
		producers = slices.Compact(producers)
		if len(producers) != 0 {
			for _, producer := range producers {
				fmt.Fprintf(&text, "Cache-only restoration failed for producer %q.\n", producer)
			}
			text.WriteString("If the reported cause is an unavailable producer cache entry, check that the producer completed and wrote --cache-to, and that the consumer reads the same repository with --cache-from and working credentials; a shared --cache-dir must be the same actual storage.\n")
			text.WriteString("For that cache case, alternatively run the producer and consumer in the same job; use --co-locate during CI generation.\n")
			text.WriteString("Fix the reported cause before rerunning through the CI provider with the original success gates.\n")
		} else if os.Getenv("GITHUB_ACTIONS") == "true" {
			text.WriteString("Use GitHub's Re-run job to retry with its native prerequisites.\n")
		} else {
			text.WriteString("Retry through the CI provider with the original success gates.\n")
		}
		text.WriteString("If inputs or prerequisites changed, rerun the workflow and its gates.\n")
		text.WriteString("Do not invoke a CI task directly to bypass native success gates.\n")
		text.WriteString("Use a fresh job workspace or preserve existing output/event/export destinations elsewhere before retrying.\n")
	} else {
		target := "all originally selected tasks"
		if len(targets) != 0 {
			target = strings.Join(targets, ", ")
		}
		fmt.Fprintf(&text, "After fixing the cause, rerun the original gated targets: %s, with the same inputs and execution options.\n", target)
		text.WriteString("Fresh tasks and side effects may execute again.\n")
	}
	if !nativeCI && options.OutputDir != "" {
		fmt.Fprintf(&text, "Choose a fresh --output path instead of %q.\n", options.OutputDir)
	}
	if !nativeCI && options.EventPath != "" {
		fmt.Fprintf(&text, "Choose a fresh --events file instead of %q.\n", options.EventPath)
	}
	for _, path := range exports {
		if nativeCI {
			fmt.Fprintf(&text, "Selected export destination must be absent before retry. Preserve existing files elsewhere: %q.\n", path)
		} else {
			fmt.Fprintf(&text, "A retry can update the selected export at %q. Move it aside to keep the earlier result.\n", path)
		}
	}
	_, _ = io.WriteString(out, text.String())
	if os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("GITHUB_STEP_SUMMARY") != "" {
		file, err := os.OpenFile(os.Getenv("GITHUB_STEP_SUMMARY"), os.O_WRONLY|os.O_APPEND, 0)
		if err == nil {
			_, err = fmt.Fprintf(file, "### Stoke failed\n\n<pre>%s</pre>\n", html.EscapeString(text.String()))
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
		}
		if err != nil {
			_, _ = fmt.Fprintf(out, "stoke: could not append GitHub summary: %v\n", err)
		}
	}
}
