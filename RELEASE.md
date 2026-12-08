# Obtain and verify Portfolio

The official repository is https://github.com/parametricproject/portfolio. Select the complete Public Beta bundle for Linux x86-64. Read the publisher designation and confirm that the selected release is current through the independently known address parametricprojecthq@gmail.com. Confirm the publisher fingerprint, certificate digest, verifier manifest, inventory digest, inner and outer archive identities, and withdrawal status before the status deadline. Obtain a compatible trusted Java 25 runtime separately.

Verify the outer archive digest before opening it. Follow VERIFY.md in the verified archive to authenticate the detached OpenPGP v6 composite signature and check all twelve payloads and the OCI descriptor chain before installation. Keep Licensing_and_Source with the distribution. Its rebuilding instructions also cover modified-library builds.

Updates are manual. Preserve a stopped backup, deployment definition, TLS configuration and matching previous image. Follow docs/installation.md for storage reuse, readiness and rollback. Beta versions may require a deliberate reset. Consult the release-specific compatibility guide before updating.
