"""Check real release archives and run the installer through a local transport."""

import argparse
import hashlib
import os
from pathlib import Path
import platform
import shutil
import struct
import subprocess
import sys
import tarfile
import tempfile


ROOT = Path(__file__).resolve().parents[2]
MOCK = '''#!{python}
import os, pathlib, shutil, sys
if pathlib.Path(sys.argv[0]).name == "uname":
    print("Linux" if sys.argv[1] == "-s" else os.environ["TEST_ARCH"])
else:
    if sys.argv[sys.argv.index("--proto") + 1] != "=https":
        sys.exit(2)
    if sys.argv[sys.argv.index("--proto-redir") + 1] != "=https":
        sys.exit(2)
    releases = "https://github.com/strio-dev/stoke/releases"
    if "-w" in sys.argv:
        if sys.argv[-1] != releases + "/latest":
            sys.exit(22)
        print(os.environ.get("TEST_LATEST", releases + "/tag/" + os.environ["TEST_VERSION"]), end="")
        sys.exit(0)
    base = releases + "/download/" + os.environ["TEST_VERSION"] + "/"
    if not sys.argv[-1].startswith(base):
        sys.exit(22)
    name = sys.argv[-1][len(base):]
    if name not in ("SHA256SUMS", "stoke-linux-amd64.tar.gz", "stoke-linux-arm64.tar.gz"):
        sys.exit(22)
    shutil.copyfile(pathlib.Path(os.environ["TEST_ASSETS"]) / name, sys.argv[sys.argv.index("-o") + 1])
'''


def check_archive(asset, arch):
    with tarfile.open(asset) as archive:
        members = archive.getmembers()
        names = {member.name for member in members}
        assert {"LICENSE", "stoke", "third-party/NOTICE", "third-party/go/LICENSE",
                "third-party/go/PATENTS", "third-party/go-modules/modules.txt",
                "third-party/go-modules/github.com/strio-dev/coopr/LICENSE",
                "third-party/go-modules/github.com/strio-dev/bale/LICENSE",
                "third-party/go-modules/oras.land/oras-go/v2/LICENSE"} <= names, names
        assert len(names) == len(members), "duplicate archive members"
        assert all(member.isfile() for member in members), members
        assert all(member.name in ("LICENSE", "stoke") or member.name.startswith("third-party/")
                   for member in members), members
        assert archive.extractfile("LICENSE").read() == (ROOT / "LICENSE").read_bytes()
        assert archive.getmember("stoke").mode == 0o755
        binary = archive.extractfile("stoke").read()
    assert binary[:6] == b"\x7fELF\x02\x01", "expected little-endian ELF64"
    assert struct.unpack_from("<H", binary, 18)[0] == {"amd64": 62, "arm64": 183}[arch]
    offset = struct.unpack_from("<Q", binary, 32)[0]
    size, count = struct.unpack_from("<HH", binary, 54)
    assert all(struct.unpack_from("<I", binary, offset + index * size)[0] != 3
               for index in range(count)), "release binary requires a dynamic loader"
    return binary


def check(assets, version, architectures):
    assets = assets.resolve()
    expected = {}
    for line in (assets / "SHA256SUMS").read_text().splitlines():
        digest, name = line.split()
        assert name not in expected, "duplicate checksum"
        expected[name] = digest
    assert set(expected) == {f"stoke-linux-{arch}.tar.gz" for arch in architectures}
    with tempfile.TemporaryDirectory(prefix="stoke-release-test-") as temporary:
        root = Path(temporary)
        tools = root / "tools"
        tools.mkdir()
        for name in ("curl", "uname"):
            tool = tools / name
            tool.write_text(MOCK.format(python=sys.executable))
            tool.chmod(0o755)
        downloads = root / "downloads"
        shutil.copytree(assets, downloads)
        scratch = root / "tmp"
        scratch.mkdir()
        for arch in architectures:
            asset = assets / f"stoke-linux-{arch}.tar.gz"
            with asset.open("rb") as stream:
                assert hashlib.file_digest(stream, "sha256").hexdigest() == expected[asset.name]
            binary = check_archive(asset, arch)
            prefix = root / f"prefix {arch}"
            env = {**os.environ, "PATH": f"{tools}:{os.environ['PATH']}",
                   "TMPDIR": str(scratch), "TEST_ARCH": arch, "TEST_VERSION": version,
                   "TEST_ASSETS": str(downloads), "STOKE_INSTALL_PREFIX": str(prefix)}
            result = subprocess.run(["sh", str(ROOT / "docs/install.sh"), version],
                                    env=env, capture_output=True, text=True)
            assert result.returncode == 0, result.stdout + result.stderr
            installed = prefix / "bin/stoke"
            for mask in (0o022, 0o077):
                mode_prefix = root / f"prefix {arch} umask {mask:o}"
                result = subprocess.run(["sh", str(ROOT / "docs/install.sh"), version],
                                        env={**env, "STOKE_INSTALL_PREFIX": str(mode_prefix)},
                                        capture_output=True, text=True, umask=mask)
                assert result.returncode == 0, result.stdout + result.stderr
                for directory in (mode_prefix, *[path for path in mode_prefix.rglob("*") if path.is_dir()]):
                    assert directory.stat().st_mode & 0o777 == 0o755, directory
                for path in mode_prefix.rglob("*"):
                    if path.is_file():
                        mode = 0o755 if path == mode_prefix / "bin/stoke" else 0o644
                        assert path.stat().st_mode & 0o777 == mode, path
                # Reinstalling must preserve caller-owned directory permissions.
                for directory in (mode_prefix, mode_prefix / "bin", mode_prefix / "share"):
                    directory.chmod(0o750)
                result = subprocess.run(["sh", str(ROOT / "docs/install.sh"), version],
                                        env={**env, "STOKE_INSTALL_PREFIX": str(mode_prefix)},
                                        capture_output=True, text=True, umask=mask)
                assert result.returncode == 0, result.stdout + result.stderr
                for directory in (mode_prefix, mode_prefix / "bin", mode_prefix / "share"):
                    assert directory.stat().st_mode & 0o777 == 0o750, directory
            assert installed.read_bytes() == binary
            symbols = subprocess.check_output(["go", "tool", "nm", installed], text=True)
            assert any(line.split()[1:] == ["T", "main.main"] for line in symbols.splitlines()), \
                "release binary lacks named Go function symbols"
            assert (prefix / "share/licenses/stoke/LICENSE").read_bytes() == (ROOT / "LICENSE").read_bytes()
            with tarfile.open(asset) as archive:
                for member in archive.getmembers():
                    if member.name.startswith("third-party/"):
                        installed_notice = prefix / "share/licenses/stoke" / member.name
                        assert installed_notice.read_bytes() == archive.extractfile(member).read()
            assert not list(scratch.iterdir()), "installer leaked temporary files"
            native = {"x86_64": "amd64", "aarch64": "arm64"}.get(platform.machine())
            if arch == native:
                output = subprocess.check_output([installed, "version"], text=True,
                                                 env={"PATH": "/nonexistent", "HOME": str(root)})
                assert output == f"stoke {version}\n", output
            result = subprocess.run(["sh", str(ROOT / "docs/install.sh")],
                                    env=env, capture_output=True, text=True)
            assert result.returncode == 0, result.stdout + result.stderr
            assert installed.read_bytes() == binary
            result = subprocess.run(["sh", str(ROOT / "docs/install.sh")],
                                    env={**env, "TEST_LATEST": "https://github.com/strio-dev/stoke/releases"},
                                    capture_output=True, text=True)
            assert result.returncode != 0 and "No published release found" in result.stderr
            assert installed.read_bytes() == binary, "missing release changed the existing executable"
            with (downloads / asset.name).open("ab") as stream:
                stream.write(b"tampered")
            result = subprocess.run(["sh", str(ROOT / "docs/install.sh"), version],
                                    env=env, capture_output=True, text=True)
            assert result.returncode != 0, "installer accepted a checksum mismatch"
            assert installed.read_bytes() == binary, "failed install changed the existing executable"
            assert not list(scratch.iterdir()), "failed installer leaked temporary files"
            print(f"{arch}: static archive, notices, exact/latest install, missing release and tamper rejection passed")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("assets", type=Path)
    parser.add_argument("version")
    parser.add_argument("--arch", choices=("amd64", "arm64"), action="append")
    arguments = parser.parse_args()
    check(arguments.assets, arguments.version, arguments.arch or ("amd64", "arm64"))
