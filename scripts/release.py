"""Build local Linux release archives and checksums without publishing them."""

import argparse
import gzip
import hashlib
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile


def notices(source, staging):
    destination = staging / "third-party"
    (destination / "go").mkdir(parents=True)
    with tarfile.open(os.environ["STOKE_RELEASE_GO_SOURCE"]) as archive:
        for name in ("LICENSE", "PATENTS"):
            (destination / "go" / name).write_bytes(archive.extractfile(f"go/{name}").read())
    vendor = source / "vendor"
    if not vendor.is_dir():
        vendor = staging / "vendor"
        subprocess.run(["go", "mod", "vendor", "-o", str(vendor)], cwd=source, check=True)
    for path in sorted(vendor.rglob("*")):
        name = path.name.lower()
        relative = path.relative_to(vendor)
        legal = name.startswith(("license", "licence", "copying", "notice", "copyright",
                                 "patents", "authors", "unlicense")) or any(
                                     part.lower() == "licenses" for part in relative.parts)
        if path.is_file() and (path.name == "modules.txt" or legal) and path.suffix not in (".go", ".proto"):
            target = destination / "go-modules" / relative
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(path.read_bytes())
    (destination / "NOTICE").write_text(
        "This distribution includes Go and third-party software. The go directory\n"
        "contains the pinned Go toolchain's LICENSE and PATENTS. The go-modules\n"
        "directory preserves vendored dependency license and notice files at their\n"
        "module-relative paths. modules.txt identifies the pinned vendored modules.\n"
        "The inventory may include build and test dependencies. Consult the individual\n"
        "files for their applicable terms and attributions.\n"
    )
    return destination


def build(version, destination, architectures):
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.+-]*", version):
        raise ValueError("version must be an exact release tag or review version")
    source = Path(__file__).resolve().parents[1]
    destination = destination.resolve()
    if destination.exists():
        raise FileExistsError(f"output already exists: {destination}")
    destination.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix=".stoke-release-", dir=destination.parent) as temporary:
        staging = Path(temporary)
        assets = staging / "assets"
        assets.mkdir()
        third_party = notices(source, staging)
        checksums = []
        for arch in architectures:
            binary = staging / f"stoke-{arch}"
            subprocess.run(
                ["go", "build", "-trimpath", "-buildvcs=false",
                 "-ldflags", f"-w -buildid= -X main.version={version}",
                 "-o", str(binary), "./cmd/stoke"],
                cwd=source,
                env={**os.environ, "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": arch},
                check=True,
            )
            archive = assets / f"stoke-linux-{arch}.tar.gz"
            with archive.open("wb") as stream:
                with gzip.GzipFile(filename="", mode="wb", fileobj=stream, mtime=1) as compressed:
                    with tarfile.open(fileobj=compressed, mode="w") as tar:
                        entries = [
                            ("LICENSE", source / "LICENSE", 0o644),
                            ("stoke", binary, 0o755),
                        ]
                        entries.extend((str(path.relative_to(staging)), path, 0o644)
                                       for path in sorted(third_party.rglob("*")) if path.is_file())
                        for name, path, mode in entries:
                            info = tarfile.TarInfo(name)
                            info.size = path.stat().st_size
                            info.mode, info.mtime = mode, 1
                            with path.open("rb") as contents:
                                tar.addfile(info, contents)
            with archive.open("rb") as stream:
                digest = hashlib.file_digest(stream, "sha256").hexdigest()
            checksums.append(f"{digest}  {archive.name}\n")
        (assets / "SHA256SUMS").write_text("".join(checksums))
        assets.rename(destination)
    print(destination)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("output", type=Path)
    parser.add_argument("--arch", choices=("amd64", "arm64"), action="append")
    arguments = parser.parse_args()
    build(arguments.version, arguments.output, arguments.arch or ("amd64", "arm64"))
