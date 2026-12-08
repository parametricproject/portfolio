"""Inventory exact target sources, emitted assets and pinned frontend build inputs."""
# SPDX-License-Identifier: Apache-2.0
import hashlib
import json
import re
from pathlib import Path
import subprocess


def inventory(root):
    rows = subprocess.check_output(["go", "list", "-buildvcs=false", "-mod=readonly", "-deps", "-json", "./cmd/portfolio"],
                                  cwd=root, text=True)
    decoder = json.JSONDecoder()
    packages = []
    headers = []
    at = 0
    while at < len(rows):
        pkg, at = decoder.raw_decode(rows, at)
        while at < len(rows) and rows[at].isspace():
            at += 1
        module = pkg.get("Module")
        if module is None or module.get("Main"):
            continue
        files = []
        for filename in sorted(pkg.get("GoFiles", []) + pkg.get("SFiles", [])):
            data = (Path(pkg["Dir"]) / filename).read_bytes()
            file_hash = hashlib.sha256(data).hexdigest()
            files.append({"file": filename, "sha256": file_hash})
            if b"Lesser General Public License" in data or b"Library General Public License" in data:
                headers.append({"package": pkg["ImportPath"], "file": filename, "sha256": file_hash})
        packages.append({"package": pkg["ImportPath"], "module": module["Path"], "version": module["Version"],
                         "files": files})
    lock = json.loads((root / "frontend/package-lock.json").read_bytes())
    frontend = [{"path": name, **{k: item[k] for k in ("version", "license", "integrity", "os", "cpu", "optional") if k in item}}
                for name, item in sorted(lock["packages"].items()) if name]
    dist = root / "frontend/dist"
    assets = [{"file": item.relative_to(dist).as_posix(), "bytes": item.stat().st_size,
               "sha256": hashlib.sha256(item.read_bytes()).hexdigest()} for item in sorted(dist.rglob("*")) if item.is_file()]
    graph = subprocess.check_output(["go", "mod", "graph"], cwd=root, text=True).splitlines()
    go_root = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
    vendored = [{"module": name, "version": version} for name, version in
                re.findall(r"^# (\S+) (v\S+)$", (go_root / "src/vendor/modules.txt").read_text(), re.M)]
    # File-specific terms are additional to the module-root licenses in the SBOM.
    libc_terms = {
        ("modernc.org/libc/sys/types", "types_linux_amd64.go"): ["LGPL-2.1-or-later"],
        ("modernc.org/libc/uuid/uuid", "uuid_linux_amd64.go"):
            ["LGPL-2.1-or-later", "BSD-3-Clause", "GPL-3.0-or-later WITH GCC-exception-3.1"],
        ("modernc.org/libc", "int128.go"): ["MIT"],
        ("modernc.org/libc", "ccgo_linux_amd64.go"): ["BSD-2-Clause"],
    }
    terms = [{"package": p["package"], **file, "additionalSourceTerms": libc_terms[(p["package"],file["file"])]}
             for p in packages for file in p["files"] if (p["package"],file["file"]) in libc_terms]
    if len(terms) != len(libc_terms):
        raise ValueError("reassess file-level attribution for changed libc selection")
    return {"toolchainVendoredModules": vendored, "selectedFileTerms": terms, "target": "linux/amd64", "goGraph": sorted(graph), "compiledThirdParty": packages,
            "generatedHeaderReview": headers, "frontendLock": frontend, "embeddedAssets": assets,
            "base": "scratch", "runtimeOSPackages": []}
