package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	cooprwire "github.com/strio-dev/coopr/api"
	"github.com/strio-dev/stoke/internal/runner"
)

func TestExportSummaryUsesConfirmedDestinations(t *testing.T) {
	report := &runner.Report{
		Status: "passed", Directory: "/retained",
		Tasks: []runner.TaskResult{
			{Status: "passed", Exports: []cooprwire.ExportResult{
				{Destination: "/workspace/dist/message.txt", Status: "passed"},
				{Destination: "/workspace/dist/message.txt", Status: "passed"},
				{Destination: "/workspace/dist/skipped.txt", Status: "skipped"},
			}},
			{Status: "failed", Exports: []cooprwire.ExportResult{
				{Destination: "/workspace/dist/failed.txt", Status: "passed"},
			}},
		},
	}
	before, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var summary bytes.Buffer
	printExportSummary(&summary, report)
	want := "Exported: \"/workspace/dist/message.txt\"; report: \"/retained/run.json\"\n"
	if summary.String() != want {
		t.Fatalf("summary = %q, want %q", summary.String(), want)
	}
	after, err := json.Marshal(report)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("summary changed the report")
	}
	summary.Reset()
	report.Status = "failed"
	printExportSummary(&summary, report)
	printExportSummary(&summary, &runner.Report{Status: "passed"})
	printExportSummary(&summary, nil)
	if strings.TrimSpace(summary.String()) != "" {
		t.Fatalf("non-exporting or failed invocation got success summary: %s", &summary)
	}
}
