#!/usr/bin/env python3
"""Verify Portfolio's single-platform offline OCI layout without extraction."""
# SPDX-License-Identifier: Apache-2.0
import argparse
import hashlib
import json
import re
import sys
import tarfile


def verify(path, manifest_identity, configuration_identity):
    with tarfile.open(path, "r:") as archive:
        members = {}
        for member in archive:
            if member.name in members or not member.isfile():
                raise ValueError("duplicate or non-regular archive entry")
            members[member.name] = member

        def metadata(name):
            if members[name].size > 1 << 20:
                raise ValueError("oversized OCI metadata")
            with archive.extractfile(members[name]) as stream:
                return json.load(stream)

        def blob(descriptor, media, expected=None):
            identity = descriptor["digest"]
            if (not re.fullmatch(r"sha256:[0-9a-f]{64}", identity)
                    or descriptor["mediaType"] != "application/vnd.oci.image." + media
                    or expected is not None and identity != expected):
                raise ValueError("unexpected OCI descriptor or identity")
            name = "blobs/sha256/" + identity[7:]
            if descriptor["size"] != members[name].size:
                raise ValueError("OCI blob size mismatch")
            with archive.extractfile(members[name]) as stream:
                checksum = hashlib.sha256()
                for chunk in iter(lambda: stream.read(1 << 20), b""):
                    checksum.update(chunk)
            if checksum.hexdigest() != identity[7:]:
                raise ValueError("OCI blob digest mismatch")
            return name

        index = metadata("index.json")
        if metadata("oci-layout") != {"imageLayoutVersion": "1.0.0"} or index["schemaVersion"] != 2:
            raise ValueError("unsupported OCI index")
        entry, = index["manifests"]
        manifest = metadata(blob(entry, "manifest.v1+json", manifest_identity))
        if manifest["schemaVersion"] != 2 or manifest["mediaType"] != entry["mediaType"]:
            raise ValueError("unsupported OCI manifest")
        config = metadata(blob(manifest["config"], "config.v1+json", configuration_identity))
        if (config["os"], config["architecture"], config["config"]["User"]) != ("linux", "amd64", "65532:65532"):
            raise ValueError("unexpected image platform or runtime user")
        layers = manifest["layers"]
        if not layers or config["rootfs"] != {"type": "layers", "diff_ids": [layer["digest"] for layer in layers]}:
            raise ValueError("unexpected uncompressed root filesystem")
        for layer in layers:
            blob(layer, "layer.v1.tar")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive")
    parser.add_argument("manifest", help="expected sha256: digest from the verified handoff")
    parser.add_argument("configuration", help="expected sha256: configuration identity")
    args = parser.parse_args()
    try:
        verify(args.archive, args.manifest, args.configuration)
    except (OSError, ValueError, KeyError, TypeError, tarfile.TarError) as exc:
        sys.exit(f"OCI verification failed: {exc}")
    print("Verified OCI index, manifest, Linux/amd64 configuration and layer bytes.")
