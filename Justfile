set default-list

build:
    nix build --no-update-lock-file path:.#stoke --out-link result-stoke

# Build both Linux archives locally for review; output must be a new directory.
release-build version output:
    nix develop --no-update-lock-file path:. -c python3 scripts/release.py {{ quote(version) }} {{ quote(output) }}

# Exercise real archive contents and installer checksum rejection locally.
release-check output version:
    nix develop --no-update-lock-file path:. -c python3 scripts/tests/test_release.py {{ quote(output) }} {{ quote(version) }}

test:
    nix develop --no-update-lock-file path:. -c go test -short ./...

vet:
    nix develop --no-update-lock-file path:. -c go vet ./...

lint:
    nix develop --no-update-lock-file path:. -c golangci-lint run

fmt:
    nix develop --no-update-lock-file path:. -c gofmt -w cmd internal
    nix develop --no-update-lock-file path:. -c nixfmt flake.nix nix/*.nix
    nix develop --no-update-lock-file path:. -c just --fmt

check:
    nix flake check --no-update-lock-file path:.

# Literal/native execution, local cache, input changes, gates and cancellation.
integration: build
    nix develop --no-update-lock-file path:. -c python3 scripts/native-smoke.py

# Prove task/matrix overlap, dependency gates, cache isolation and cancellation.
dag-integration: build
    nix develop --no-update-lock-file path:. -c python3 scripts/dag-smoke.py

# Actual packaged workflow and nested Coopr components after offline relocation.
oci-integration: build
    STOKE_BINARY="{{ justfile_directory() }}/result-stoke/bin/stoke" nix develop --no-update-lock-file path:. -c go test -count=1 -timeout=8m -v ./internal/artifact -run '^TestPackagedWorkflowWithCooprBale$'

# Reusable OCI input declarations, invocation isolation and Coopr cache reuse.
input-integration: build
    STOKE_BINARY="{{ justfile_directory() }}/result-stoke/bin/stoke" nix develop --no-update-lock-file path:. -c go test -count=1 -timeout=6m -v ./internal/artifact -run '^TestReusableInputsWithCoopr$'

# Registry cache export, fresh-consumer restore, directional access and failures.
registry-cache-integration: build
    STOKE_BINARY="{{ justfile_directory() }}/result-stoke/bin/stoke" nix develop --no-update-lock-file path:. -c go test -count=1 -timeout=20m -v ./internal/artifact -run '^Test(RegistryCacheWithCoopr|CIRegistryCacheRoundTripWithCoopr)$'

# Real RUN mount sources, side effects, native environments and cleanup.
mount-integration: build
    STOKE_BINARY="{{ justfile_directory() }}/result-stoke/bin/stoke" nix develop --no-update-lock-file path:. -c go test -count=1 -timeout=12m -v ./internal/artifact -run '^TestMountsAndEnvironmentsWithCoopr$'

# AMD64/ARM64 execution through the runner's existing Buildah/QEMU support.
platform-integration: build
    STOKE_BINARY="{{ justfile_directory() }}/result-stoke/bin/stoke" nix develop --no-update-lock-file path:. -c go test -count=1 -timeout=12m -v ./internal/artifact -run '^TestPlatformsWithCoopr$'

# Verify the checked-in composite actions for the handwritten CI example.
ci-check: build
    cd examples/ci/flat && ../../../result-stoke/bin/stoke ci generate --check --co-locate publish

# Ordinary registry cache reuse across independent invocations.
ci-integration: build
    STOKE_BINARY="{{ justfile_directory() }}/result-stoke/bin/stoke" nix develop --no-update-lock-file path:. -c go test -count=1 -timeout=15m -v ./internal/artifact -run '^TestCIRegistry'

docs-build:
    nix build --no-update-lock-file path:.#docs --out-link result-docs

docs-check: docs-build

docs-serve:
    nix run --no-update-lock-file path:.#docs-preview
