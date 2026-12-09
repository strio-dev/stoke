package runner

import (
	"os"
	"path/filepath"
	"testing"

	coopr "github.com/strio-dev/stoke/internal/engine"
	"github.com/strio-dev/stoke/internal/hostfiles"
)

func TestRestoreHostCacheLocalIdentityStates(t *testing.T) {
	for _, state := range []string{"absent", "empty", "whitespace", "valid"} {
		t.Run(state, func(t *testing.T) {
			options := Options{CacheDir: t.TempDir()}
			const key = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
			const platform = "linux/amd64"
			local := filepath.Join(options.CacheDir, "host", key)
			if state != "absent" {
				if err := os.MkdirAll(local, 0700); err != nil {
					t.Fatal(err)
				}
				identity := ""
				if state == "whitespace" {
					identity = " \n\t"
				}
				if state == "valid" {
					workspace := t.TempDir()
					if err := os.WriteFile(filepath.Join(workspace, "out"), []byte("cached output"), 0600); err != nil {
						t.Fatal(err)
					}
					var err error
					identity, err = hostfiles.CaptureWithKey(t.Context(), workspace, []string{"out"}, filepath.Join(local, "oci"), platform, key)
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(filepath.Join(local, "identity"), []byte(identity), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var result coopr.Result
			hit, err := restoreHostCache(t.Context(), options, key, platform, []string{"out"}, t.TempDir(), &result)
			switch state {
			case "absent":
				if hit || err != nil {
					t.Fatalf("absent entry: hit=%v err=%v", hit, err)
				}
			case "empty", "whitespace":
				if hit || err == nil {
					t.Fatalf("invalid identity: hit=%v err=%v", hit, err)
				}
			case "valid":
				if !hit || err != nil {
					t.Fatalf("valid entry: hit=%v err=%v", hit, err)
				}
				data, err := os.ReadFile(filepath.Join(result.Filesystem, "out"))
				if err != nil || string(data) != "cached output" {
					t.Fatalf("restored output=%q err=%v", data, err)
				}
			}
		})
	}
}
