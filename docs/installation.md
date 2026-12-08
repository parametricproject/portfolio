# Portfolio Primary Instance container installation

Use the complete Portfolio R2 Public Beta ZIP on Linux x86-64. Use synthetic or nonessential data. Beta schema or archive changes may require an explicit reset, and migration across beta versions is not guaranteed. For the tested configurations see guides/public-beta-limitations.md in the verified ZIP. The following instructions apply to the complete offline container bundle.

## Prepare the host

Install rootless Podman and its systemd Quadlet support, or Docker Engine with the Compose v2 plugin, using the Linux distributor's supported packages. Verify the actual runtime with `podman info` or `docker info` and `docker compose version`. Configure subordinate user/group mappings for rootless Podman. Container-engine access, including membership in the Docker group, is administrative access. Keep the engine socket outside Portfolio.

First complete the verification procedure in VERIFY.md at the bundle root. Use the same Bash shell and the verified RELEASE directory from that procedure. Set the installation inputs as follows. Each new UNPACK path must be unused.

~~~bash
: "${RELEASE:?complete recipient verification first}"
PACKAGE="$RELEASE/primary-image/portfolio-primary-pi-rev-01-r2-offline.tar"
PACKAGE_SHA256=$(awk '$2=="primary-image/portfolio-primary-pi-rev-01-r2-offline.tar" {print $1}' "$RELEASE/SHA256SUMS")
MANIFEST=$(cat "$RELEASE/primary-image/manifest.digest")
CONFIGURATION=$(cat "$RELEASE/primary-image/configuration.digest")
UNPACK="$(mktemp -d)/offline"
~~~

Run this package check as the deployment user before importing the image:

```sh
(
  set -eu
  umask 077
  printf '%s  %s\n' "$PACKAGE_SHA256" "$PACKAGE" | sha256sum --check --strict -
  mkdir -- "$UNPACK"
  cd -- "$UNPACK"
  tar --no-same-owner -xf "$PACKAGE"
  python3 packaging/verify-oci.py portfolio-primary.oci.tar "$MANIFEST" "$CONFIGURATION"
)
```

Require a successful exit before loading. The verifier reads the index, referenced manifest, configuration and each layer as regular archive members, hashes the raw bytes and checks descriptor sizes and platform. It never unpacks the OCI filesystem. On Fedora 44 the Skopeo 1.22.0 OCI archive inspection path attempted a chown under rootless storage and failed with “operation not permitted.” The read-only archive procedure also works with SELinux enforcing.

```sh
(
  set -eu
  cd -- "$UNPACK"
  podman load -i portfolio-primary.oci.tar
  loaded=$(podman image inspect --format '{{.Id}}' localhost/portfolio-primary:pi-rev-01-r2)
  test "${loaded#sha256:}" = "${CONFIGURATION#sha256:}"
  printf 'Verified loaded Portfolio image %s\n' "$loaded"
)
```

For Docker Engine use `docker load -i "$UNPACK/portfolio-primary.oci.tar"` and inspect the loaded reference with `docker image inspect --format '{{.Id}}' localhost/portfolio-primary:pi-rev-01-r2`. The containerd image store can report the manifest as its ID, while a classic store can report the configuration. Compare against the corresponding verified identity. Use the verified immutable reference or unique local tag in the deployment.

Use a private local ext4, XFS or Btrfs directory or a preprovisioned local volume with working SQLite WAL, advisory locks and fsync. The owner-tested configuration is Fedora 44, rootless Podman/Quadlet and local Btrfs. NFS and SMB live storage are unsupported. Allocate space for databases, managed files, staging and backups. Filesystem capacity, quotas and mount ordering are host responsibilities. The application runs as 65532:65532 inside its container. Rootless Podman keep-id maps that identity to the invoking user. With rootful Docker without user namespace remapping, provision a new directory owned by 65532:65532 and mode 0700. For remapped engines determine the mapped host UID/GID first. On SELinux hosts use a private :Z label on dedicated directories. Never relabel a home directory or a shared system directory.

Choose an existing private data path and a specific LAN interface. Check mount identity with `findmnt -T "$PORTFOLIO_DATA"` and check published ports with `ss -ltn`. For separately mounted storage order service startup after the mount and verify its expected UUID and filesystem before starting the runtime. A normal host start requires an existing registry. Run initialization only after confirming the intended backing volume. Expose TCP 8188 for HTTP and 8443 for HTTPS to the intended LAN through the host firewall. Keep router forwarding disabled.

## Rootless Podman

Use the deployment definitions in "$UNPACK/packaging". Run the following steps from "$UNPACK" so the relative packaging paths resolve.

~~~bash
cd -- "$UNPACK"
~~~

Set PORTFOLIO_DATA to the absolute private directory, PORTFOLIO_LAN_IP to the host LAN IP and PORTFOLIO_IMAGE to the verified local image ID. Run the one-time administrative command from a private terminal. Its output is a single-use setup credential valid for 15 minutes. Stop the application and repeat this command if the grant expires before owner creation.

```sh
podman run --rm --pull=never --log-driver=none --network=none --read-only \
  --cap-drop=all --security-opt=no-new-privileges --userns=keep-id:uid=65532,gid=65532 \
  -v "$PORTFOLIO_DATA:/data:Z" "$PORTFOLIO_IMAGE" setup-code --data-home /data
```

Copy packaging/portfolio-primary.container.example into the rootless user's ~/.config/containers/systemd/portfolio-primary.container. Substitute the verified image ID, private directory and LAN IP. Choose one canonical browser origin. Configure local DNS or host mDNS for portfolio.local, use a unique hostname for multiple installations, or set the origin to http://LAN_IP:8188 with the actual address. The application requires an exact host match. After changing hostname, use the newly configured address on every client. Run `systemctl --user daemon-reload` then `systemctl --user start portfolio-primary.service`. For unattended startup provision user lingering through the host administrator and confirm reboot behavior with the unit's WantedBy setting.

## Docker Engine and Compose

Set the shell variables PORTFOLIO_DATA and PORTFOLIO_IMAGE to the same absolute bind directory and verified local image you will configure in .env. Docker Compose reads .env itself; plain docker commands use your shell variables. For a new deployment copy compose.yaml, compose.https.yaml and .env.example from "$UNPACK/packaging" to a persistent project directory. Copy .env.example to .env and set PORTFOLIO_IMAGE, PORTFOLIO_LAN_IP, PORTFOLIO_HTTP_ORIGIN and PORTFOLIO_DATA. Use that directory for Compose commands. Existing deployments keep their current directory and service definition. The optional PORTFOLIO_HTTP_PORT and PORTFOLIO_HTTPS_PORT change host port mappings. Include the published port in each canonical origin. Verify the dedicated directory and its backing filesystem before initialization. The private :Z bind label must apply to both administrative and service containers. A normal service start refuses a missing registry. Initialize through a one-shot administrative container with logging disabled, then start Compose.

```sh
docker run --rm --pull=never --log-driver=none --network=none --read-only \
  --cap-drop=all --security-opt=no-new-privileges -v "$PORTFOLIO_DATA:/data:Z" \
  "$PORTFOLIO_IMAGE" setup-code --data-home /data
docker compose up -d
```

For named volumes explicitly create and verify the intended persistent volume, provision its mapped ownership, and use that same existing volume for initialization, service, backup and recovery. In Compose declare it external to prevent accidental creation during service start. Keep volume removal out of update procedures.

## Browser setup and everyday use

Open http://portfolio.local:8188 or the configured canonical IP origin. LAN HTTP exposes credentials, setup codes and application traffic to network interception. Prefer a trusted network or provision HTTPS before onboarding. Enter the host-issued credential and a local password of at least 15 characters, then log in. Setup closes when the owner verifier is created. Browser access always requires authentication for consumer data. A profile organizes data under the single owner account.

Ordinary HTTP sessions expire after eight hours, HTTPS sessions after 24 hours and explicitly remembered HTTPS sessions after 30 days by default. The password-confirmed session policy applies to subsequent logins. Ordinary cookies are browser-session cookies. Every session has a fixed server deadline with no sliding renewal or inactivity extension. Browsers can restore session cookies after closing. Each login generates fresh random cookie and CSRF values. All sessions end on host restart, password change or administrative reset, including remembered sessions. Use the session inventory to sign out an individual browser session. Prefer distinct browser profiles for fully independent cookie sessions.

## Activate and maintain HTTPS

First resume, reconcile, and commit or explicitly discard pending drafts in the original browser origin on each device. Browser storage belongs to that origin. Changing the hostname, port or scheme isolates those drafts. Leave the original origin accessible until its pending work has been resolved. The connection change requires a fresh login.

On the host prepare a separate private TLS directory accessible to the container identity. Supply the certificate chain, leaf first, and matching private key. Use mode 0600 for the key and prevent other users from modifying the directory or files. The certificate must cover the chosen canonical hostname or IP and the client must trust its issuing chain. Create host.json in that directory:

```json
{"Origin":"https://portfolio.local:8443","Listen":"0.0.0.0:8443","ChainPath":"/run/portfolio-tls/chain.pem","KeyPath":"/run/portfolio-tls/key.pem"}
```

Mount only this directory at /run/portfolio-tls with a private :Z label. A writable mount supports authenticated replacement. Run `check-https-config --file /run/portfolio-tls/host.json` using the same image, UID mapping and mount. Stop the service, add the mount, and explicitly change its command to `host --data-home /data --https-config /run/portfolio-tls/host.json`. In Quadlet use Volume and Exec. For a new Compose deployment enable COMPOSE_FILE=compose.yaml:compose.https.yaml and set PORTFOLIO_TLS in the persistent .env. Use docker compose config to verify the merged TLS mount and command, then docker compose up -d. Existing working custom TLS overrides remain valid across updates. For Quadlet keep the command and TLS mount in the installed unit or a persistent .container.d drop-in. This activates HTTPS and records enforcement in the registry. The HTTP port redirects root navigation to the configured HTTPS origin and rejects API requests. Restart invalidates prior sessions. TLS 1.3 negotiates a supported group with preference for X25519MLKEM768. Certificate authentication remains conventional.

System Settings → Connectivity displays the active configuration and expiration. Replace the pair over authenticated HTTPS with the current password. The protected directory must be writable for replacement. The host publishes the new pair by renaming portfolio-active.pem and confirms durable storage after synchronizing its directory. If expired or inaccessible, stop the service, fix permissions or provision a valid bootstrap pair. Save the existing override separately in protected storage and move it out of the active filename while stopped if replacing the bootstrap pair. Revalidate the effective configuration before starting. A missing or invalid configuration after activation blocks startup. Explicit LAN HTTP recovery requires stopping the service, running `allow-http --data-home /data` in a local one-shot container with the same storage, and removing the HTTPS activation command options. Keep HTTP restricted to the trusted LAN.

## Recovery, migration and updates

For forgotten credentials stop the host. Run the same administrative container as for initialization with `-i`, using `owner-reset --data-home /data` and redirect a private file containing the replacement password into stdin. For Docker stop Compose with `docker compose stop`; for Podman stop the user unit. Restart with unchanged data and TLS settings. The previous verifier and all sessions expire. Check that the original profiles and content remain accessible.

Use native profile export for one profile, its references and managed files. Keep the archive private. Review native restore preview, confirm the target and replacement, then verify content and references. Use native rollback when offered. A profile archive excludes the owner verifier, installation and certificate configuration.

For a whole installation stop every service or container that can write the volume. Confirm shutdown and prevent automatic source restart. Snapshot or copy the **entire stopped data directory**, including registry, profiles, managed bytes, receipts and installation metadata. Preserve ownership, modes, extended attributes and ACLs, for example with an administrator-operated `rsync -aHAX --numeric-ids "$PORTFOLIO_DATA/" "$EMPTY_BACKUP/"` to a verified empty destination. Verify copied bytes with a checksum comparison while the source remains stopped. Protect the backup as sensitive cleartext including password verifier and authored content. Back up the separate private TLS directory and deployment configuration under their own access controls.

Restore into a newly provisioned empty destination. Verify available storage, mapped ownership, SELinux labels, content checksums and expected mount. With the source fenced against restart, deliberately enable only the destination service, then check readiness, owner login, profile identities, reference resolution, managed downloads and scheduling receipts. Never run two copies as independent writable authorities. To reverse a migration stop and fence the destination before reactivating the source. Reconcile newer destination work explicitly; the application provides no multi-host merge.

## Update an existing Primary Instance

Use synthetic or nonessential data during beta. Read the selected channel's release notes first. R2 opens registry version 9 and migrates version 8 to 9 at startup. The profile schema stays at 26. This update preserves the existing installation and HTTPS settings. An older image needs the matching pre-update backup. Future beta release notes must identify incompatible versions, affected data, available migration and any deliberate reset before replacement.

1. **Back up.** Record the running image and actual mounts, then stop the writer. For Quadlet use `podman inspect --format '{{.Image}} {{json .Mounts}}' portfolio-primary` and `systemctl --user stop portfolio-primary.service`. For Compose work from the original project directory, run `docker compose images`, inspect the mounts of `docker compose ps -q portfolio`, then `docker compose stop`. For a directly managed container record its image, configuration and recreation command and run `podman stop NAME` or `docker stop NAME`. Save the previous verified image archive or an engine image save, and its immutable identity. Copy the **entire stopped** data directory or local volume, the deployment files (including environment files, service drop-ins and service configuration) and the separately protected TLS directory. Use the stopped-copy procedure below. Keep other writers stopped through replacement.
2. **Acquire the image.** Verify the complete bundle for the intended release. In that same Bash shell, repeat the installation-input and package-check blocks above for this release to set UNPACK and extract and verify the new archive. Keep this shell open when you change back to your existing Compose project directory. If you open a new shell, repeat verification and those blocks before loading. Keep PORTFOLIO_PULL_POLICY=never for this route. Use the immutable image identity and keep the existing deployment configuration.
3. **Recreate.** In an existing Quadlet change **only the effective Image= setting** to the verified image. Keep existing Exec, TLS mounts, data path and service drop-ins. From the existing Compose directory change **only the image selection** in .env or the existing image override, preserving its project name. The commands are below. A plain Podman or Docker deployment can keep the stopped old container under a different name (disable its restart policy first), then rerun its recorded equivalent create/run definition using the new image and **the same** storage, mappings, ports, TLS, limits and restart policy. Keep named volumes. Initialization and setup credentials belong to first installation.
4. **Verify.** Check `systemctl --user is-active portfolio-primary.service` or `docker compose ps`. Run `curl --fail --show-error --silent "$CANONICAL_ORIGIN/readyz" --output /dev/null --write-out '%{http_code}\n'` and require 204. Use the already trusted CA for HTTPS. Sign in with the existing password, open a known profile and Project and download a known managed file. Check its expected bytes. Check Connectivity and the HTTP redirect on an HTTPS installation. A restart asks for fresh sign-in. An onboarding prompt, wrong profile or unexpected transport requires stopping and checking the mounted installation before proceeding.
5. **Check logs.** Use `podman logs --since 10m portfolio-primary` and `journalctl --user -u portfolio-primary.service --since '10 minutes ago'`, or `docker compose logs --since 10m portfolio`. For direct Docker use `docker logs --since 10m NAME`. Look for PI-REV-01-R2, existing installation, registry schema (8 → 9 on first upgrade, 9 → 9 on restart), active profile schema, scheduler readiness and expected transport. Confirm that the service stays up.

**Quadlet** after backup and image verification, retaining the installed unit and its overrides:

```sh
systemctl --user daemon-reload
systemctl --user start portfolio-primary.service
systemctl --user is-active portfolio-primary.service
journalctl --user -u portfolio-primary.service -n 30 --no-pager
```

**Docker Compose** after backup, using the existing project's stable compose.yaml and .env:

```sh
# Use the verified local image and PORTFOLIO_PULL_POLICY=never in .env.
docker compose up -d
docker compose ps
docker compose logs --since 10m portfolio
```

For offline Compose, use `docker load -i "$UNPACK/portfolio-primary.oci.tar"` in step 2, set the verified local reference and `PORTFOLIO_PULL_POLICY=never`, then start with `docker compose up -d`. Offline mode prevents a registry fallback. Service restarts use the created container. Portfolio performs no scheduled pulls.

### Stopped backup, rollback and troubleshooting

Record the effective deployment location and custom drop-ins. For Quadlet inspect `systemctl --user cat portfolio-primary.service` and its SourcePath. For Compose retain compose.yaml, every override, the original project name, .env and any external environment files. Protect these files. Check the backing mount with `findmnt -T "$PORTFOLIO_DATA"`; for a volume obtain its actual host mountpoint from the runtime. Confirm the intended mount is present and that all writers are stopped. Keep backup destinations outside the installation. Use a new mode-0700 destination on storage that preserves ownership, modes, ACLs and xattrs. An example for a stopped data tree follows. Run with backup authority for its mapped ownership. Repeat separately for the deployment files and protected TLS directory, including host.json, the chain, key and any active replacement pair. The backup contains sensitive cleartext, a password verifier, installation metadata, profiles, authored content and receipts.

```sh
(
  set -eu
  umask 077
  mkdir -- "$NEW_BACKUP"
  mkdir -- "$NEW_BACKUP/data"
  rsync -aHAX --numeric-ids -- "$PORTFOLIO_DATA/" "$NEW_BACKUP/data/"
  changes=$(rsync -aHAXnci --numeric-ids --delete -- "$PORTFOLIO_DATA/" "$NEW_BACKUP/data/")
  test -z "$changes"
)
```

The final comparison is a dry run. Investigate any error or difference before changing the deployment. Protect TLS backups separately with restricted permissions. Native profile export covers one profile. The stopped installation copy also preserves the registry, installation identity, verifier, receipts and application configuration.

For rollback stop the replacement and fence it against restart. Preserve the post-update data separately. Restore the pre-update data and protected TLS/configuration into fresh destinations, verify the copies, ownership, mount and SELinux labels, then select the matching previous image and service definition. Start one writer and repeat the readiness and content checks. Rolling back to that snapshot excludes writes made after it. An older image must not open a registry migrated beyond the version it supports.

If startup fails, read the first failing service or container log line. Check the exact storage source, permissions for the mapped user, free space and SELinux labels with `findmnt -T`, `df -h`, `df -i` and `ls -Zd`. For a lock error stop the competing writer. For an unsupported schema or failed migration retain the stopped backup and check the intended image version. For a bind error check the configured address and `ss -ltn`. For a TLS error recheck the existing protected mount, filename, canonical origin, validity and key permissions with the stopped-host HTTPS procedure above. Repair the cause before retrying.

### Recover input after a browser restart

Open the same browser profile at the same origin, sign in and choose your previous work by profile, Project, last activity and browser label. An active tab retains its work. The chooser updates automatically when it becomes available. Starting fresh opens an independent working environment. Another device can return to available saved navigation. Unsaved input stays in the browser profile that stored it. Resume or discard that input explicitly and compare with current authoritative content when its revision changes. For an uncertain Apply, check the saved result before retrying. A custom device name helps distinguish otherwise similar sign-ins.

The browser retains successfully saved input for up to 30 days with a 512 KiB item and 2 MiB aggregate application budget. Full browser storage, denied access, clearing site data, private browsing, sudden termination and browser eviction can prevent recovery. Draft text is local plaintext accessible to the browser profile. Use device and browser-profile protections.

On an enforcing host, “expected initialized registry missing or empty” can also indicate that the service cannot inspect the registry. Check the actual source with container inspect, verify the expected mount and compare its SELinux categories with the service process label. The supplied Compose example uses a private short bind; Compose 5.8.0 omitted the private label when tested with long bind syntax. Stop competing containers before any relabel.

For a Docker Engine service started directly with docker run, use the Compose-equivalent private data bind, read-only root and `--tmpfs /tmp:rw,nosuid,nodev,noexec,size=128m`. The writable bounded temporary mount stages managed-file uploads. When inspecting a running installation, avoid attaching its private :Z bind to another container, which can change its SELinux categories.

### Resource controls and certificate recovery

The sample Quadlet requests a two-CPU quota, 1 GiB memory limit, PID limit 128, soft/hard nofile limit 1024 and 128 MiB /tmp. Compose requests a 128 MiB /tmp and leaves CPU, total memory, PID and nofile ceilings to the engine and operator. Application admission limits still apply. Inspect the effective cgroup and runtime configuration on the tested host, including rootless delegation. Record competing workload, filesystem and storage configuration with measurements. These templates establish neither a common performance envelope nor a supported minimum.

For certificate replacement, compare the SHA-256 leaf fingerprint in Connectivity with the intended certificate with `openssl x509 -in chain.pem -noout -fingerprint -sha256` (ignore letter case and colon separators). A directory-sync warning means new handshakes use the validated replacement, while survival of a host crash is uncertain. Correct the storage failure, refresh status and explicitly submit the same validated pair with fresh authentication to confirm a durable save. Reconnect and compare fingerprints after restart. If TLS is inaccessible use the stopped-host certificate recovery procedure above. Keep the configured HTTPS origin and enforcement.

To check effective resource limits, inspect the running container using podman inspect or docker inspect and record the effective CPU quota/period, memory limit, PIDs and ulimits together with the guest resources. Operators can override the Quadlet container settings or add Compose service cpus, mem_limit, pids_limit and ulimits as appropriate to their host. Recheck the effective cgroups after recreation before comparing measurements.
