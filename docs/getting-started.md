# Get started

Stoke runs on Linux AMD64 and ARM64.

## Build Stoke

The first release is being prepared. In a Stoke source checkout, use Nix to
build the CLI for your Linux architecture.

```sh
nix build --no-update-lock-file path:.#stoke --out-link result-stoke
export PATH="$PWD/result-stoke/bin:$PATH"
stoke version
```

Keep the checkout and its `result-stoke` link available while using the CLI.

## Prepare rootless execution

For development and qualification, build Coopr from the revision selected by
this checkout's SDK.

```sh
nix build --no-update-lock-file \
  github:strio-dev/coopr/f4dfd0aa0d1f2aa67cc3477c2aead7909d0d03a5#coopr \
  --out-link result-coopr
export STOKE_COOPR_BINARY="$PWD/result-coopr/bin/coopr"
```

The first workflow uses [selected-file exports](reference/workflow.md#outputs).
This source revision supplies that capability. Coopr `0.6.0` predates selected-file
exports. The absolute executable path remains valid when the tutorial changes
directories. See [engine selection](guides/coopr-api.md) for capability checks
and executable overrides. Review its patched-toolchain requirement before
using the engine in production.

Use a regular Linux account with user namespaces enabled, subordinate UID and GID allocations in `/etc/subuid` and `/etc/subgid`, and working `newuidmap` and `newgidmap` helpers. Container execution also needs an OCI runtime such as `crun`, an appropriate containers/image signature policy and usable containers/storage support.

These requirements also apply when Stoke runs inside a container or CI job. See [security and runtime](guides/security.md).

## Run your first workflow

Follow the [first-workflow tutorial](tutorials/first-workflow.md) to build,
test and export one text file and rerun the workflow in the same workspace.

For existing Coopr definitions, follow [native image/component builds](guides/native-coopr.md). They can feed normal `from`/`copy.from` tasks and explicit publication tasks in the same workflow. A run with no targets selects every root task, including declared publication; choose a build/test target when delivery is not wanted.

Flags precede target names. The default definition path is `stoke.yaml`. For local definitions the context defaults to the directory containing the YAML file; for an OCI root it defaults to the current directory. Use `--context` to select another caller directory. Reusable templates can separately carry an explicit `assets` allowlist; select those files with component scope. See [packaged components](guides/packaged-components.md).
