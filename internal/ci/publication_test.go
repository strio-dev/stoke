package ci

import (
	"slices"
	"strings"
	"testing"
)

func TestPublicationRequiresCoLocatedPrerequisites(t *testing.T) {
	w := decodeWorkflow(t, `version: 1
tasks:
  build: {image: scratch}
  setup: {image: scratch}
  policy: {image: scratch, needs: [setup], cache: false}
  test:
    from: build
    cache: false
    strategy:
      matrix: {mode: [debug, release]}
  publish:
    needs: [policy, test]
    publish: {from: build, destinations: ['registry.invalid/demo:verified']}
  unrelated: {image: scratch}
`)
	if _, err := Build(w, Config{}); err == nil || !strings.Contains(err.Error(), "--co-locate publish") {
		t.Fatalf("split publication plan must require co-location: %v", err)
	}
	p := buildPlanFixture(t, w, Config{CoLocate: []string{"publish"}})
	group := groupContaining(t, p, "publish")
	if !slices.Equal(group.Members, []string{"build", "policy", "publish", "setup", "test"}) || len(group.Jobs) != 1 || len(group.Jobs[0].Execute) != 6 {
		t.Fatalf("publication unit must include all gates and data prerequisites: %+v", group)
	}
	if len(group.Needs) != 0 || len(p.Groups) != 2 {
		t.Fatalf("unrelated task must remain independent: %+v", p.Groups)
	}
	// Non-publication selection still supports distinct provider jobs and
	// cache-only image prerequisites.
	tests := buildPlanFixture(t, w, Config{Targets: []string{"test"}})
	if len(tests.Groups) != 2 || len(groupNamed(t, tests, "test").Jobs) != 2 {
		t.Fatalf("ordinary test plan unexpectedly co-located: %+v", tests.Groups)
	}
}
