# Portfolio Primary Instance

Portfolio is a local-first, keyboard-first workspace for Projects, Skills, Interests, Notes and Reminders. Install the prebuilt Linux x86-64 container from the complete Public Beta bundle. Start with VERIFY.md at the root of the extracted bundle and then follow [installation and recovery](docs/installation.md).

To rebuild from source, use the signed rebuild-inputs.tar and the matching compiler and frontend toolchain described in Licensing_and_Source/SOURCE-AND-REBUILD.md in the complete bundle. Extract the source archive to an empty directory, create build/ there, extract the rebuild kit under build/, and run `make primary-image` from the source root. The executable and offline image are under build/pi-rev-01-r2/. The name is the build identifier. For development tests, use `make verify` with a race-capable C compiler available.

Portfolio source is copyright Kenny R. and licensed under Apache-2.0. Preserve third-party terms and notices. See [recipient rights and source materials](third_party/distribution.md), [contributions](CONTRIBUTING.md) and [security reporting](SECURITY.md).
