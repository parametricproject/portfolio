# Recipient materials for Linux x86-64

Copyright Kenny R. Portfolio's owner-authored code is Apache-2.0. Each third-party component retains its terms. The signed release inventory binds the following companions to an exact executable, source snapshot, OCI configuration, manifest and offline package.

| Artifact | Material and recipient route |
|---|---|
| Static executable, including embedded browser assets | Convey binary-notices.tar, the matching portfolio-source.tar and rebuild-inputs.tar together with the executable. Extract binary-notices.tar to read the notices and SBOM. |
| Curated application source | Includes owner LICENSE and NOTICE, this map, pinned Go and npm manifests, build scripts and complete GNU license/exception texts. The generated libc translations are in the accompanying module ZIP, not vendored in application source. |
| Scratch OCI image | The layer contains the executable and /usr/share/licenses/portfolio, including Go LICENSE/PATENTS, per-module notices, frontend.md and this map. Supply the matching source and offline build companions with the image. |
| Build context | rootfs contains the same executable and notice bytes as the OCI layer. The companion source and inputs apply to this conveyance too. |
| Offline package | The nested OCI archive is identical to the standalone OCI archive. binary-notices.tar and the target inventory are accessible without importing the image. Supply the source and rebuild companions alongside this package. |

The CycloneDX file lists the ten linked Go **module-root** licenses. The target inventory identifies each selected third-party module file by SHA-256 and records additionalSourceTerms for the four libc sources. It also records the toolchain vendor module versions. modernc.org/sqlite v1.40.1 wraps translated SQLite engine material, whose upstream SQLite code is public domain. Preserve the translator/wrapper, dependency and third-party notices. Go runtime and toolchain-vendored packages are grouped under the recorded Go version. Svelte, esm-env and clsx notices are in frontend.md. The compiler, frontend build tools and other-platform optional packages are distinct from the shipped scratch runtime.

| Selected material from modernc.org/libc v1.66.10 | Terms and evidence |
|---|---|
| Module LICENSE and supplemental COPYRIGHT-MUSL / LICENSE-GO | Root BSD-3-Clause and distinct upstream terms. Original module notices accompany the image, executable companion and exact module ZIP. |
| sys/types/types_linux_amd64.go | Generated glibc header material, LGPL-2.1-or-later notices. Size/offset types are selected for file operations. All line comments including copyright notices are retained in sys_types_types_linux_amd64.go.txt. |
| uuid/uuid/uuid_linux_amd64.go | glibc LGPL-2.1-or-later; Theodore Ts'o UUID header's three-condition BSD-style grant; GCC GPL-3.0-or-later with GCC Runtime Library Exception 3.1. uuid_uuid_uuid_linux_amd64.go.txt includes each notice. Full LGPL 2.1, GPL 3 and exception texts accompany this map. |
| int128.go | Adapted uint128 code, copyright Luke Champine, MIT. int128.go.txt carries the complete additional grant. |
| ccgo_linux_amd64.go | Poul-Henning Kamp two-clause BSD terms for selected generated code. ccgo_linux_amd64.go.txt carries the full notice. |

For an offline rebuild use an empty private directory and the exact toolchain from build-provenance.json. Extract portfolio-source.tar there, create build/, and extract rebuild-inputs.tar under build/. The latter contains the pinned Go download cache (including historical module metadata), staged Linux frontend dependencies and matching npm source tarballs. Run make primary-image. Compare the rebuilt executable and OCI archive against their entries in the verified SHA256SUMS. For a modified library, unpack the matching module ZIP separately, make your library changes, and use a local Go module replacement in a disposable copy of the application. Rebuild the executable with make build. Keep required notices and rights to modify and debug library changes. A modified executable will have a different digest.

The GCC-derived portion of the UUID translation originates in GCC’s stddef.h. For this generation and non-GCC compilation workflow the GCC Runtime Library Exception applies. The combined executable is distributed under Apache-2.0. The translated source retains its original licenses and notices. You may modify the combined work for your own use and reverse engineer it to debug modifications to the LGPL-covered library. The complete bundle includes Licensing_and_Source/RIGHTS.md, source, notices, fixture and tool attributions, and SOURCE-AND-REBUILD.md. Keep these materials with the distributed artifacts.
