"""Verify the offline archive and rehearse stopped-volume migration without sockets."""
# SPDX-License-Identifier: Apache-2.0
import hashlib
import json
import os
from pathlib import Path
import secrets
import selectors
import shutil
import sqlite3
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
BUILD = ROOT / "build"
BINARY = BUILD / "pi-rev-01-r2/portfolio-primary"


def inspect_archive():
    with tarfile.open(BUILD / "pi-rev-01-r2/primary-image/portfolio-primary.oci.tar") as archive:
        def read(name):
            return archive.extractfile(name).read()

        def blob(desc):
            algorithm, hexdigest = desc["digest"].split(":")
            data = read("blobs/sha256/" + hexdigest)
            assert algorithm == "sha256" and len(data) == desc["size"]
            assert hashlib.sha256(data).hexdigest() == hexdigest
            return data

        entry, = json.loads(read("index.json"))["manifests"]
        manifest = json.loads(blob(entry))
        config = json.loads(blob(manifest["config"]))
        layer, = manifest["layers"]
        assert config["config"]["User"] == "65532:65532"
        assert config["rootfs"]["diff_ids"] == [layer["digest"]]
        from io import BytesIO
        with tarfile.open(fileobj=BytesIO(blob(layer))) as files:
            names = files.getnames()
            assert all(n == "portfolio" or n.startswith("usr/share/licenses/portfolio/") for n in names)
            assert files.extractfile("portfolio").read() == BINARY.read_bytes()
            for n in ("LICENSE", "NOTICE"):
                assert files.extractfile("usr/share/licenses/portfolio/" + n).read() == (ROOT / n).read_bytes()
        print("Verified offline OCI manifest", entry["digest"])


def host_cycle(volume, password):
    with subprocess.Popen([BINARY, "host", "--data-home", volume], env={**os.environ, "PORTFOLIO_HTTP_LISTEN":"127.0.0.1:0"}, stdin=subprocess.DEVNULL,
                          stdout=subprocess.DEVNULL, stderr=subprocess.PIPE) as proc:
        try:
            with selectors.DefaultSelector() as sel:
                sel.register(proc.stderr, selectors.EVENT_READ)
                if not sel.select(15) or b"scheduler ready" not in proc.stderr.readline():
                    raise RuntimeError("scheduler did not reach readiness")
            competing = subprocess.run([BINARY, "owner-reset", "--data-home", volume],
                                       input=password, capture_output=True, timeout=10)
            if competing.returncode == 0:
                raise RuntimeError("concurrent administration acquired installation lock")
        finally:
            proc.terminate()
            proc.wait(timeout=15)
        if proc.returncode != 0:
            raise RuntimeError("host failed graceful termination")


def identities(volume):
    path = volume / "portfolio/registry.sqlite3"
    with sqlite3.connect(path.as_uri() + "?mode=ro", uri=True) as db:
        return db.execute("select profile_id,generation from profile_generations order by profile_id").fetchall()


def rehearse():
    with tempfile.TemporaryDirectory(dir=BUILD / "tmp") as temp:
        source = Path(temp) / "old"
        source.mkdir(mode=0o700)
        password = (secrets.token_urlsafe(32) + "\n").encode()
        subprocess.run([BINARY, "owner-init", "--data-home", source], input=password, check=True)
        original = identities(source)
        assert original
        host_cycle(source, password)
        destination = Path(temp) / "new"
        shutil.copytree(source, destination)
        assert identities(destination) == original
        subprocess.run([BINARY, "owner-reset", "--data-home", destination],
                       input=(secrets.token_urlsafe(32) + "\n").encode(), check=True)
        host_cycle(destination, password)
        assert identities(destination) == original
        print("Verified native headless readiness, exclusive locking, shutdown and stopped-volume migration")


if __name__ == "__main__":
    inspect_archive()
    rehearse()
