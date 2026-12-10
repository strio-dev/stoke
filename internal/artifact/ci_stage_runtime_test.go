package artifact

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestCIRegistryGeneratedStagesWithCoopr executes the commands emitted for
// separate native CI jobs against independent stores and one fixture registry.
func TestCIRegistryGeneratedStagesWithCoopr(t *testing.T) {
	f := newCIRegistryFixture(t)
	checkout := filepath.Join(f.work, "producer-checkout")
	caller := filepath.Join(checkout, "context")
	f.write(filepath.Join(caller, "busybox"), f.read(os.Getenv("STOKE_SMOKE_BUSYBOX")), 0755)
	f.write(filepath.Join(caller, "payload"), []byte("generated stage payload\n"), 0644)
	workflow := filepath.Join(checkout, "stoke.yaml")
	f.write(workflow, f.encode(map[string]any{"version": 1, "tasks": map[string]any{
		"build": map[string]any{"image": "scratch", "steps": []any{
			ciRegistryCopy("", "busybox", "/bin/busybox"),
			ciRegistryCopy("", "payload", "/payload"),
			ciRegistryRun("echo CI_GENERATED_BUILD_RAN"),
		}},
		"test": map[string]any{"from": "build", "cache": false, "outputs": map[string]bool{"filesystem": true}, "steps": []any{
			ciRegistryRun("/bin/busybox cp /payload /result; echo CI_GENERATED_TEST_RAN"),
		}},
	}}), 0600)
	// Generated actions stay outside the explicitly measured context.
	generate := f.commandFor("generate", caller, []string{"ci", "generate", "github", "--context", "context", "--network", "none"})
	generate.Dir = checkout
	if output, err := generate.CombinedOutput(); err != nil {
		t.Fatalf("generate stages: %v\n%s", err, output)
	}
	stage := func(name string) []string {
		t.Helper()
		var action struct {
			Runs struct{ Steps []struct{ Run string } }
		}
		path := filepath.Join(checkout, ".stoke", "ci", "github", name, "action.yml")
		if err := yaml.Unmarshal(f.read(path), &action); err != nil || len(action.Runs.Steps) != 1 {
			t.Fatalf("generated %s action: %v", name, err)
		}
		args := strings.Fields(action.Runs.Steps[0].Run)
		if !reflect.DeepEqual(args, []string{"stoke", "run", "--ci", "--context", "context", "--network", "none", name}) {
			t.Fatalf("generated %s command: %q", name, action.Runs.Steps[0].Run)
		}
		return args[2:]
	}
	build, test := stage("build"), stage("test")
	runStage := func(label, root string, stage, flags []string, success bool) (ciRegistryReport, []byte) {
		t.Helper()
		context := filepath.Join(root, "context")
		command := f.command(label, context, filepath.Join(root, "stoke.yaml"), append(flags, stage...))
		command.Dir = root
		return f.runCommand(label, command, success)
	}
	repository := f.registry + "/cache/generated"
	_, buildLog := runStage("generated-build", checkout, build, []string{"--cache-to", repository}, true)
	f.requireMarkers(buildLog, []string{"[build] CI_GENERATED_BUILD_RAN"}, true)
	consumer := filepath.Join(f.work, "consumer-checkout")
	f.copyCheckout(caller, filepath.Join(consumer, "context"))
	f.write(filepath.Join(consumer, "stoke.yaml"), f.read(workflow), 0644)
	report, testLog := runStage("generated-test", consumer, test, []string{"--cache-from", repository}, true)
	f.requireFile(report, "test", "result", "generated stage payload\n")
	f.requireHits(report, "build")
	f.requireMarkers(testLog, []string{"[build] CI_GENERATED_BUILD_RAN"}, false)
	f.requireMarkers(testLog, []string{"[test] CI_GENERATED_TEST_RAN"}, true)
	missing, missingLog := runStage("generated-missing-build", consumer, test, []string{"--cache-from", f.registry + "/cache/missing"}, false)
	if f.task(missing, "build").Status != "failed" || f.task(missing, "test").Status != "skipped" {
		t.Fatalf("missing prerequisite did not block stage: %+v", missing)
	}
	f.requireMarkers(missingLog, []string{"[build] CI_GENERATED_BUILD_RAN", "[test] CI_GENERATED_TEST_RAN"}, false)
	f.checks = append(f.checks, "generated-build-and-fresh-consumer-stages-share-only-registry-cache", "missing-generated-stage-prerequisite-fails-without-executing-producer-or-consumer")
}
