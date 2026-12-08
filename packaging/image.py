"""Build a local Linux/amd64 OCI archive from the verified static executable."""
# SPDX-License-Identifier: Apache-2.0
from hashlib import sha256
from io import BytesIO
import json
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
from dependencies import inventory as target_inventory

ROOT = Path(__file__).resolve().parents[1]
BUILD = ROOT / "build"
IMAGE = BUILD / "pi-rev-01-r2/primary-image"
BINARY = BUILD / "pi-rev-01-r2/portfolio-primary"


def encoded(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":")).encode()


def digest(data):
    return sha256(data).hexdigest()


def item(archive, path, data, mode=0o444):
    info = tarfile.TarInfo(path)
    info.size = len(data)
    info.mode = mode
    archive.addfile(info, BytesIO(data))


# These are the licenses of the selected module roots. File-level terms are
# documented separately and travel with every binary distribution.
MODULE_LICENSES = {
    "github.com/dustin/go-humanize": "MIT",
    "github.com/google/uuid": "BSD-3-Clause",
    "github.com/remyoudompheng/bigfft": "BSD-3-Clause",
    "golang.org/x/exp": "BSD-3-Clause", "golang.org/x/image": "BSD-3-Clause",
    "golang.org/x/sys": "BSD-3-Clause", "modernc.org/libc": "BSD-3-Clause",
    "modernc.org/mathutil": "BSD-3-Clause", "modernc.org/memory": "BSD-3-Clause",
    "modernc.org/sqlite": "BSD-3-Clause",
}


def components():
    metadata = subprocess.check_output(["go", "version", "-m", BINARY], text=True)
    if not all(flag in metadata for flag in ("CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")):
        raise ValueError("expected a static Linux/amd64 application build")
    runtime_version = metadata.splitlines()[0].split()[-1]
    packages = [("Portfolio", "development", "Apache-2.0"), ("Go", runtime_version, "BSD-3-Clause")]
    notices = {}
    for n in ("LICENSE", "NOTICE"):
        notices[n] = (ROOT / n).read_bytes()
    go_root = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
    if not (go_root / "LICENSE").is_file():
        go_root = Path("/usr/share/licenses/golang")
    for n in ("LICENSE", "PATENTS"):
        notices["Go-" + n] = (go_root / n).read_bytes()
    for line in metadata.splitlines():
        fields = line.split()
        if fields[:1] != ["dep"]:
            continue
        module, version = fields[1:3]
        packages.append((module, version, MODULE_LICENSES[module]))
        directory = BUILD / "gomodcache" / (module + "@" + version)
        files = [f for f in directory.iterdir() if f.is_file() and f.name.startswith(("LICENSE", "COPYRIGHT", "PATENTS", "NOTICE"))]
        if not any(f.name.startswith("LICENSE") for f in files):
            raise ValueError("license file missing for " + module)
        for f in files:
            notices[module.replace("/", "_") + "-" + f.name] = f.read_bytes()
    frontend = (ROOT / "frontend/dist/assets/licenses.md").read_bytes()
    notices["frontend.md"] = frontend
    for name, version, license_id in re.findall(r"^## (.+?) - (\S+) \(([^)]+)\)$", frontend.decode(), re.M):
        packages.append((name, version, license_id))
    libc = BUILD / "gomodcache/modernc.org/libc@v1.66.10"
    for n in ("sys/types/types_linux_amd64.go", "uuid/uuid/uuid_linux_amd64.go"):
        # Preserve every translated header comment, including the UUID grant
        # and GCC exception, in its original order.
        lines = (libc / n).read_text().splitlines(keepends=True)
        notices[n.replace("/", "_") + ".txt"] = "".join(line for line in lines if line.startswith("//")).encode()
    for name, marker in [("int128.go", "Copyright (c) 2019 Luke Champine"),
                         ("ccgo_linux_amd64.go", "Copyright (c) 2003 Poul-Henning Kamp")]:
        source = (libc / name).read_text()
        pos = source.index(marker)
        start = source.rindex("/*", 0, pos)
        end = source.index("*/", pos) + 2
        notices[name + ".txt"] = source[start:end].encode()
    notices["distribution.md"] = (ROOT / "third_party/distribution.md").read_bytes()
    for path in sorted((ROOT / "third_party/licenses").glob("*.txt")):
        notices[path.name] = path.read_bytes()
    if not any(name == "svelte" for name, _, _ in packages):
        raise ValueError("Svelte runtime missing from emitted frontend license inventory")
    return packages, notices


def build():
    binary = BINARY.read_bytes()
    packages, notices = components()
    sha = digest(binary)
    inventory = {
        "bomFormat": "CycloneDX", "specVersion": "1.5", "version": 1,
        "metadata": {"component": {"type": "application", "name": "Portfolio", "hashes": [{"alg": "SHA-256", "content": sha}]}},
        "components": [{"type": "library", "name": name, "version": version,
                        "licenses": [{"license": {"id": license_id}}],
                        **({"properties": [{"name": "portfolio:license-scope", "value":
                            "Module root. See distribution.md for selected file terms and attribution."}]} if name == "modernc.org/libc" else {})}
                       for name, version, license_id in packages[1:]]
    }
    audit = encoded(target_inventory(ROOT))
    notices["bom.cdx.json"] = encoded(inventory)
    IMAGE.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=IMAGE) as work:
        work = Path(work)
        layer = work / "layer.tar"
        with tarfile.open(layer, "w", format=tarfile.USTAR_FORMAT) as tar:
            item(tar, "portfolio", binary, 0o555)
            for name, data in sorted(notices.items()):
                item(tar, "usr/share/licenses/portfolio/" + name, data)
        context = work / "build-context.tar"
        with tarfile.open(context, "w", format=tarfile.USTAR_FORMAT) as tar:
            item(tar, "Containerfile", (ROOT / "packaging/Containerfile").read_bytes())
            item(tar, "rootfs/portfolio", binary, 0o555)
            for name, data in sorted(notices.items()):
                item(tar, "rootfs/usr/share/licenses/portfolio/" + name, data)
        context.replace(IMAGE / context.name)
        blobs = {}

        def descriptor(kind, data):
            name = digest(data)
            blobs[name] = data
            return {"mediaType": "application/vnd.oci.image." + kind, "digest": "sha256:" + name, "size": len(data)}

        filesystem = descriptor("layer.v1.tar", layer.read_bytes())
        config = descriptor("config.v1+json", encoded({
            "architecture": "amd64", "os": "linux",
            "config": {"User": "65532:65532", "Entrypoint": ["/portfolio"], "Cmd": ["host", "--data-home", "/data"],
                       "Labels": {"org.opencontainers.image.title": "Portfolio Primary Instance", "org.opencontainers.image.licenses": "Apache-2.0"}},
            "rootfs": {"type": "layers", "diff_ids": [filesystem["digest"]]}
        }))
        manifest = descriptor("manifest.v1+json", encoded({"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json", "config": config, "layers": [filesystem]}))
        manifest["annotations"] = {"org.opencontainers.image.ref.name": "localhost/portfolio-primary:pi-rev-01-r2"}
        archive = work / "portfolio-primary.oci.tar"
        with tarfile.open(archive, "w", format=tarfile.USTAR_FORMAT) as tar:
            item(tar, "oci-layout", encoded({"imageLayoutVersion": "1.0.0"}))
            item(tar, "index.json", encoded({"schemaVersion": 2, "manifests": [manifest]}))
            for name, data in sorted(blobs.items()):
                item(tar, "blobs/sha256/" + name, data)
        archive.replace(IMAGE / archive.name)
        (IMAGE / "bom.cdx.json").write_bytes(notices["bom.cdx.json"])
        (IMAGE / "target-inventory.json").write_bytes(audit)
        (IMAGE / "manifest.digest").write_text(manifest["digest"] + "\n")
        (IMAGE / "configuration.digest").write_text(config["digest"] + "\n")
        companion = work / "binary-notices.tar"
        with tarfile.open(companion, "w", format=tarfile.USTAR_FORMAT) as tar:
            for name, data in sorted(notices.items()):
                item(tar, name, data)
        companion.replace(IMAGE / companion.name)
        bundle = work / "portfolio-primary-pi-rev-01-r2-offline.tar"
        with tarfile.open(bundle, "w", format=tarfile.USTAR_FORMAT) as tar:
            for name in ("manifest.digest", "configuration.digest", "bom.cdx.json", "target-inventory.json", "binary-notices.tar", "portfolio-primary.oci.tar"):
                item(tar, name, (IMAGE / name).read_bytes())
            for name in ("LICENSE", "NOTICE", "docs/contracts/owner-beta.md",
                         "docs/governance/primary-distribution.md", "packaging/portfolio-primary.container.example", "packaging/compose.yaml", "packaging/compose.https.yaml", "packaging/.env.example", "packaging/verify-oci.py", "docs/installation.md"):
                item(tar, name, (ROOT / name).read_bytes())
        bundle.replace(IMAGE / bundle.name)
        print(manifest["digest"])


if __name__ == "__main__":
    build()
