{
  lib,
  stoke,
  go,
  python3,
  curl,
  gnutar,
  gzip,
  gawk,
  stdenv,
}:
let
  arch =
    {
      x86_64-linux = "amd64";
      aarch64-linux = "arm64";
    }
    .${stdenv.hostPlatform.system};
in
stoke.overrideAttrs {
  pname = "stoke-release-check";
  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ../cmd
      ../internal
      ../go.mod
      ../go.sum
      ../LICENSE
      ../scripts/release.py
      ../scripts/tests/test_release.py
      ../docs/install.sh
    ];
  };
  nativeBuildInputs = [
    go
    python3
    curl
    gnutar
    gzip
    gawk
  ];
  buildPhase = "true";
  doCheck = true;
  checkPhase = ''
    export GOMAXPROCS="$NIX_BUILD_CORES"
    export GOFLAGS="-p=$NIX_BUILD_CORES"
    export GOCACHE="$TMPDIR/go-cache"
    export STOKE_RELEASE_GO_SOURCE=${go.src}
    python3 scripts/release.py 0.0.0-review "$TMPDIR/assets" --arch ${arch}
    python3 scripts/tests/test_release.py "$TMPDIR/assets" 0.0.0-review --arch ${arch}
  '';
  installPhase = ''
    mkdir -p "$out"
    cp "$TMPDIR/assets/stoke-linux-${arch}.tar.gz" "$TMPDIR/assets/SHA256SUMS" "$out/"
  '';
  postInstall = "";
}
