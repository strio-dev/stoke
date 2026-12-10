package runner

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	cooprwire "github.com/strio-dev/coopr/api"
	coopr "github.com/strio-dev/stoke/internal/engine"
)

const publicationCIWorkflow = `version: 1
tasks:
  build: {image: scratch}
  test: {from: build, cache: false}
  approve: {image: scratch, needs: [test], cache: false}
  publish:
    needs: [approve]
    publish: {from: build, destinations: [registry.invalid/example:test]}
`

func TestCIPublicationRequiresCompleteLocalPrerequisites(t *testing.T) {
	w := fixture(t, publicationCIWorkflow)
	for _, selected := range [][]string{{"publish"}, {"build", "publish"}, {"build", "test", "publish"}, {"test", "approve", "publish"}} {
		t.Run(strings.Join(selected, "+"), func(t *testing.T) {
			request, err := SelectCI(w, selected)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			report, err := runCI(t.Context(), w, request, testOptions(t), fakeEngine{
				execute: func(context.Context, coopr.Program, coopr.Options) (coopr.Result, error) {
					calls++
					return coopr.Result{}, nil
				},
				publish: func(context.Context, cooprwire.Publish, coopr.Options) (coopr.Result, error) {
					calls++
					return coopr.Result{}, nil
				},
			})
			if err == nil || !strings.Contains(err.Error(), "same invocation") || !strings.Contains(err.Error(), "--co-locate publish") || calls != 0 || report != nil {
				t.Fatalf("publication admission: calls=%d report=%#v err=%v", calls, report, err)
			}
		})
	}
}

func TestCIPublicationUsesProducerCheckedInSameInvocation(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "passed", true: "failed-check"}[fail], func(t *testing.T) {
			w := fixture(t, publicationCIWorkflow)
			request, err := SelectCI(w, []string{"build", "test", "approve", "publish"})
			if err != nil {
				t.Fatal(err)
			}
			var calls []string
			failure := errors.New("ordinary check failed")
			report, err := runCI(t.Context(), w, request, testOptions(t), fakeEngine{
				execute: func(_ context.Context, p coopr.Program, opts coopr.Options) (coopr.Result, error) {
					name := string(p.Output)
					calls = append(calls, name)
					if opts.Cache.RequireHit {
						t.Error("co-located producer or gate used cache-only restoration")
					}
					if name == "test" {
						if p.States[0].From.Image != "containers-storage:producer-result" || !opts.Cache.NoCache {
							t.Errorf("test did not freshly check the invocation producer: %#v %#v", p, opts.Cache)
						}
						if fail {
							return coopr.Result{}, failure
						}
					}
					return coopr.Result{ImageID: map[string]string{"build": "producer-result", "test": "test-result", "approve": "approve-result"}[name], Platform: "linux/amd64"}, nil
				},
				publish: func(_ context.Context, p cooprwire.Publish, _ coopr.Options) (coopr.Result, error) {
					calls = append(calls, "publish")
					if p.Source != "producer-result" {
						t.Errorf("publication source %q differs from tested producer result", p.Source)
					}
					return coopr.Result{}, nil
				},
			})
			if fail {
				if !errors.Is(err, failure) || !reflect.DeepEqual(calls, []string{"build", "test"}) || report.Tasks[3].Status != "skipped" {
					t.Fatalf("failed gate did not block publication: calls=%v report=%#v err=%v", calls, report, err)
				}
			} else if err != nil || !reflect.DeepEqual(calls, []string{"build", "test", "approve", "publish"}) || report.Status != "passed" {
				t.Fatalf("co-located execution: calls=%v report=%#v err=%v", calls, report, err)
			}
		})
	}
}

func TestPublicationPrerequisitesExpandTransitiveMatrixSuccessGates(t *testing.T) {
	w := fixture(t, `version: 1
tasks:
  build: {image: scratch}
  checks:
    from: build
    cache: false
    strategy: {matrix: {mode: [first, second]}}
  approve: {image: scratch, needs: [checks]}
  publish:
    needs: [approve]
    publish: {from: build, destinations: [registry.invalid/example:test]}
  unrelated: {image: scratch}
`)
	plan, err := w.Expand(nil)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, group := range plan.Groups {
		for _, job := range group.Jobs {
			if job.Name != "publish" && job.Name != "unrelated" {
				want = append(want, job.Name)
			}
		}
	}
	slices.Sort(want)
	got, err := PublicationPrerequisites(plan, "publish")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("prerequisites=%v want=%v err=%v", got, want, err)
	}
	selected := append([]string{"publish"}, got...)
	for _, omitted := range got {
		partial := slices.DeleteFunc(slices.Clone(selected), func(name string) bool { return name == omitted })
		if _, _, err := projectCI(plan, partial, false); err == nil || !strings.Contains(err.Error(), omitted) {
			t.Fatalf("omitted prerequisite %q accepted: %v", omitted, err)
		}
	}
	projection, restored, err := projectCI(plan, selected, false)
	if err != nil || len(restored) != 0 || len(projection.Groups) != 4 {
		t.Fatalf("complete matrix closure: projection=%#v restore=%v err=%v", projection, restored, err)
	}
}

func TestPublicationPrerequisitesRejectUnknownPublication(t *testing.T) {
	w := fixture(t, publicationCIWorkflow)
	plan, err := w.Expand(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"build", "missing"} {
		if _, err := PublicationPrerequisites(plan, name); err == nil {
			t.Fatalf("non-publication %q accepted", name)
		}
	}
	if _, err := PublicationPrerequisites(nil, "publish"); err == nil {
		t.Fatal("nil plan accepted")
	}
}
