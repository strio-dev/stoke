package main

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/strio-dev/stoke/internal/runner"
)

// Only confirmed destinations from this successful invocation are reported.
// The caller writes this human summary to stderr, not the JSON result stream.
func printExportSummary(out io.Writer, report *runner.Report) {
	if report == nil || report.Status != "passed" {
		return
	}
	var destinations []string
	for _, task := range report.Tasks {
		if task.Status != "passed" {
			continue
		}
		for _, export := range task.Exports {
			if export.Status == "passed" && export.Destination != "" {
				path := strconv.Quote(export.Destination)
				if !slices.Contains(destinations, path) {
					destinations = append(destinations, path)
				}
			}
		}
	}
	if len(destinations) != 0 {
		_, _ = fmt.Fprintf(out, "Exported: %s; report: %q\n", strings.Join(destinations, ", "), filepath.Join(report.Directory, "run.json"))
	}
}
