# kubectl-pvc

A kubectl plugin for browsing and managing PVC contents via the [PVC Explorer operator](https://github.com/pvc-explorer-operator/pvc-explorer).

Uses your kubeconfig for authentication — no extra login required.

## Prerequisites

- Go 1.26+
- kubectl with a valid kubeconfig pointing to a cluster with PVC Explorer installed
- On macOS: [macFUSE](https://github.com/macfuse/macfuse/wiki/Getting-Started) or [FUSE-T](https://www.fuse-t.org/) (only for `mount`)

## Installation

### Krew

```bash
kubectl krew install pvc
```

The Krew plugin manifest is generated from `.goreleaser.yaml` and submitted to
[krew-index](https://github.com/kubernetes-sigs/krew-index).

### Homebrew

```bash
brew install pvc-explorer-operator/tap/kubectl-pvc
```

The cask is published to [pvc-explorer-operator/homebrew-tap](https://github.com/pvc-explorer-operator/homebrew-tap) by GoReleaser on each release.

### Docker

Multi-architecture images for Linux (`amd64` and `arm64`) are published to
[GitHub Container Registry](https://github.com/pvc-explorer-operator/kubectl-pvc-explorer/pkgs/container/kubectl-pvc-explorer)
on each release:

```bash
docker run --rm \
  -v "$HOME/.kube/config:/kube/config:ro" \
  ghcr.io/pvc-explorer-operator/kubectl-pvc-explorer:latest \
  list -n my-namespace --kubeconfig /kube/config
```

Mount local directories when transferring files with `cp`. The container runs
as a non-root user and includes CA certificates for HTTPS connections.

### Linux packages (DEB / RPM)

`.deb` and `.rpm` packages for Linux (`amd64` and `arm64`) are built by
GoReleaser and attached to each [GitHub release](https://github.com/pvc-explorer-operator/kubectl-pvc-explorer/releases).
Download the package for your architecture and install it:

```bash
# Debian / Ubuntu
sudo apt install ./kubectl-pvc-explorer_<version>_linux_amd64.deb

# Fedora / RHEL
sudo dnf install ./kubectl-pvc-explorer_<version>_linux_amd64.rpm
```

The package installs `kubectl-pvc` into `/usr/bin`, so `kubectl pvc` is
available immediately.

### Manual (from source)

```bash
make install
```

Verify:

```bash
kubectl plugin list
kubectl pvc --version
```

## Local Development

The project includes a Kind-based local environment in the [pvc-explorer](https://github.com/pvc-explorer-operator/pvc-explorer) repo.

```bash
# Clone both repos side by side
git clone https://github.com/pvc-explorer-operator/pvc-explorer.git
git clone https://github.com/pvc-explorer-operator/kubectl-pvc-explorer.git

# Spin up the full dev environment (Kind cluster + PVC Explorer controller + demo PVCs)
cd pvc-explorer
./kind/setup.sh

# Build and test the plugin
cd ../kubectl-pvc-explorer
make install
kubectl pvc list
```

The setup script creates a Kind cluster, builds the controller, installs CRDs, and provisions demo PVCs across `demo` and `demo-staging` namespaces.

## Quick Start

Wake an explorer, browse files, upload, mount, then clean up:

```bash
# Wake the agent (scale from 0 to 1)
kubectl pvc wake staging-uploads -n demo-staging

# List files at the root (expected: empty — fresh PVC)
kubectl pvc ls staging-uploads -n demo-staging /

# Create some local test files
echo "hello world" > /tmp/files/test.md
echo "# readme" > /tmp/files/README.md

# Upload local files to the PVC
kubectl pvc cp /tmp/files/*.md staging-uploads -n demo-staging

# Mount via FUSE and browse (macFUSE only, experimental)
kubectl pvc mount staging-uploads /tmp/mount-pvc -n demo-staging
# In another terminal:
ls /tmp/mount-pvc
cat /tmp/mount-pvc/test.md
cat /tmp/mount-pvc/README.md

# Sleep the agent (scale back to 0)
kubectl pvc sleep staging-uploads -n demo-staging
```

## Usage

### Global flags

```bash
# Use a specific kubeconfig file and context
kubectl pvc list -n my-namespace --kubeconfig /path/to/kubeconfig --context staging

# Apply a 30s deadline to Kubernetes API and agent requests
kubectl pvc list -n my-namespace --timeout 30s

# Retry transient API failures up to 5 attempts (default 3)
kubectl pvc list -n my-namespace --retries 5

# Enable debug logging (request URLs, response statuses, and timing)
kubectl pvc list --verbose
kubectl pvc list --debug

# Disable the startup check for newer plugin releases
kubectl pvc list --no-update-check

# Load defaults from a specific config file
kubectl pvc list --config /path/to/config.yaml
```

`--timeout` defaults to `0` (no timeout). `--retries` defaults to 3 attempts
(exponential backoff on transient network, throttling, and server errors).
These flags are available on every command.

`--verbose` and `--debug` are equivalent and enable debug logging to stderr.
Debug logs include the agent request URL, HTTP response status, attempt number,
and duration; Kubernetes API retries are logged too. The same can be enabled
persistently with `verbose: true` in the config file.

The plugin checks GitHub for a newer release at startup (at most once every
24 hours via a local cache) and prints a notice to stderr when one is
available. Disable it with `--no-update-check` or `updateCheck: false` in the
config file.

### Config file

Persistent defaults can be stored in `~/.kubectl-pvc.yaml` (or the path from
`--config` / `$PVC_EXPLORER_CONFIG`):

```yaml
namespace: demo
kubeconfig: /path/to/kubeconfig
context: staging
timeout: 30s
retries: 3
verbose: true
updateCheck: true
```

Config file path precedence: `--config` > `$PVC_EXPLORER_CONFIG` > `~/.kubectl-pvc.yaml`.
Namespace precedence: `--namespace` flag > `$PVC_EXPLORER_NAMESPACE` > config > `default`.
Kubeconfig precedence: `--kubeconfig` flag > config > `$KUBECONFIG` > default.

### List all PVCExplorers

```bash
kubectl pvc list
kubectl pvc list -n my-namespace
kubectl pvc list -A
kubectl pvc list --all-namespaces

# Structured / detailed output
kubectl pvc list -o wide
kubectl pvc list -o json
kubectl pvc list -o yaml
```

### List PVCExplorerScopes

PVCExplorerScope resources are cluster-scoped, so no `--namespace` flag is
needed:

```bash
kubectl pvc scope list
kubectl pvc scope list -o wide
kubectl pvc scope list -o json
kubectl pvc scope list -o yaml

# Show scope spec, defaults, and status
kubectl pvc scope info prod
# Include explorers owned by the scope
kubectl pvc scope info prod --explorers

# List explorers owned by a scope
kubectl pvc scope ls prod
kubectl pvc scope ls prod -o wide
kubectl pvc scope ls prod -o json
```

### Create a PVCExplorer

```bash
# Create an explorer for an existing PVC
kubectl pvc create my-explorer --pvc my-pvc -n my-namespace

# Preview the generated resource without creating it
kubectl pvc create my-explorer --pvc my-pvc --dry-run -o yaml
```

Supported flags: `--pvc` (required), `--mode`, `--image`, `--port`, `--sub-path`,
`--force-rw`, `--idle-timeout`, `--startup-timeout`, and `--label key=value` (repeatable).

### Wake / Sleep agents

```bash
# Scale from 0 to 1 (create the agent pod)
kubectl pvc wake my-pvc -n my-namespace

# Wait up to 2 minutes for readiness
kubectl pvc wake my-pvc -n my-namespace --wait 2m

# Scale back to 0
kubectl pvc sleep my-pvc -n my-namespace
```

### Restart an agent

```bash
# Delete the running agent pod; the controller recreates it
kubectl pvc restart my-pvc -n my-namespace
```

The explorer must be awake (`Running`). Use `wake` first if it is scaled to zero.

### Inspect an explorer

```bash
# Show agent configuration
kubectl pvc info my-pvc -n my-namespace
kubectl pvc describe my-pvc -n my-namespace

# Structured output
kubectl pvc info my-pvc -n my-namespace -o json
kubectl pvc info my-pvc -n my-namespace -o yaml
```

### Agent logs

```bash
# Show agent pod logs
kubectl pvc logs my-pvc -n my-namespace

# Follow logs
kubectl pvc logs my-pvc -n my-namespace -f

# Last 100 lines with timestamps
kubectl pvc logs my-pvc -n my-namespace --tail 100 --timestamps
```

### Kubernetes events

```bash
# Show events for the PVCExplorer and its agent pods
kubectl pvc events my-pvc -n my-namespace
```

Events are shown oldest first with last-seen age, type, reason, object, and message.

### Delete an explorer

```bash
# Prompts for confirmation before deleting
kubectl pvc delete my-pvc -n my-namespace

# Skip the confirmation prompt
kubectl pvc delete my-pvc -n my-namespace --yes
```

The controller garbage-collects the explorer's agent deployment, pods, service,
and token secret.

### Browse files

```bash
# List root directory
kubectl pvc ls my-pvc -n my-namespace

# List specific path
kubectl pvc ls my-pvc -n my-namespace /data/logs

# Recursively list all files and directories
kubectl pvc ls -R my-pvc -n my-namespace /data
kubectl pvc ls --recursive my-pvc -n my-namespace /data

# Long format: permissions, owner, group, size, mtime
kubectl pvc ls -l my-pvc -n my-namespace /data/logs
kubectl pvc ls -la my-pvc -n my-namespace /data/logs

# Human-readable sizes (KB, MB, GB), optionally with long format
kubectl pvc ls -h my-pvc -n my-namespace /data/logs
kubectl pvc ls -lh my-pvc -n my-namespace /data/logs

# Sort by name (default), size, or modification time
kubectl pvc ls --sort=size my-pvc -n my-namespace /data/logs
kubectl pvc ls -l --sort=time my-pvc -n my-namespace /data/logs

# Structured / detailed output
kubectl pvc ls my-pvc -n my-namespace /data/logs -o wide
kubectl pvc ls my-pvc -n my-namespace /data/logs -o json
kubectl pvc ls my-pvc -n my-namespace /data/logs -o yaml

# Display file contents (one or multiple files concatenated in order)
kubectl pvc cat my-pvc -n my-namespace /data/config.yaml
kubectl pvc cat my-pvc -n my-namespace /data/header.txt /data/body.txt
# Missing/unreadable files report errors without blocking remaining files

# Display the first or last 10 lines of a file
kubectl pvc head my-pvc -n my-namespace /data/logs/app.log
kubectl pvc tail my-pvc -n my-namespace /data/logs/app.log

# Custom line count
kubectl pvc tail my-pvc -n my-namespace /data/logs/app.log -n 50
```

### Watch a file

```bash
# Print the last 10 lines, then follow new content (Ctrl+C to stop)
kubectl pvc watch my-pvc -n my-namespace /data/logs/app.log

# Only follow new content as it is appended
kubectl pvc watch my-pvc -n my-namespace /data/logs/app.log -n 0

# Adjust the polling interval (default 1s); follow is an alias for watch
kubectl pvc follow my-pvc -n my-namespace /data/logs/app.log --interval 500ms
```

Files are polled, so new content appears after the polling interval. If the
file is truncated or replaced, watching continues from the new contents.

### Delete files

```bash
# Delete a file (prompts for confirmation)
kubectl pvc rm my-pvc -n my-namespace /data/old.log

# Skip the confirmation prompt
kubectl pvc rm my-pvc -n my-namespace /data/old.log --yes
```

Directories are deleted recursively.

### Rename / move files

```bash
kubectl pvc mv my-pvc -n my-namespace /data/old.log /data/archive/old.log
```

### Disk usage

```bash
# Human-readable usage (df is an alias for space)
kubectl pvc space my-pvc -n my-namespace
kubectl pvc df my-pvc -n my-namespace

# Structured output (bytes)
kubectl pvc space my-pvc -n my-namespace -o json
kubectl pvc space my-pvc -n my-namespace -o yaml
```

### Create directories

```bash
# Missing parent directories are created automatically
kubectl pvc mkdir my-pvc -n my-namespace /data/new/dir
```

### Change permissions / ownership

```bash
# Set permissions (octal mode)
kubectl pvc chmod my-pvc -n my-namespace /data/script.sh 755

# Change owner only (group unchanged)
kubectl pvc chown my-pvc -n my-namespace /data/file 1000

# Change owner and group
kubectl pvc chown my-pvc -n my-namespace /data/file 1000:2000
```

Ownership uses numeric UID/GID values.

### Copy files

Download from PVC:

```bash
kubectl pvc cp my-pvc:/remote/path/file.txt ./local-file.txt
```

Upload to PVC:

```bash
kubectl pvc cp ./local-file.txt my-pvc:/remote/dir/

# Upload multiple files, bare name = root
kubectl pvc cp config/samples/* my-pvc -n demo
```

Copy directories recursively (preserving directory structure):

```bash
# Upload a local directory into /data/logs
kubectl pvc cp -r ./logs my-pvc:/data/

# Download a remote directory
kubectl pvc cp -r my-pvc:/data/logs ./logs
```

Copy directly between explorers without writing a local file:

```bash
# Destination ending in / (or an existing remote directory) keeps the source name
kubectl pvc cp production-data:/data/file.txt backup-data:/backup/

# Otherwise the destination is treated as the target file path
kubectl pvc cp production-data:/data/file.txt backup-data:/backup/renamed.txt
```

Transfers larger than 1 MiB show a progress bar with bytes transferred, speed,
and ETA on stderr when stdout is a terminal. The bar is not shown when stdout is
redirected or piped.

Remote source globs are expanded by listing directories on the agent:

```bash
# Download all matching files into an existing local directory
kubectl pvc cp my-pvc:/data/logs/*.log ./logs/

# Match a single character or character class, and nested path segments
kubectl pvc cp my-pvc:/data/logs/app?.log ./logs/
kubectl pvc cp my-pvc:/data/logs/app[0-9].log ./logs/
kubectl pvc cp my-pvc:/data/*/app.log ./logs/

# Glob between explorers (destination must be a directory or end with /)
kubectl pvc cp production-data:/data/logs/*.log backup-data:/backup/
```

Verify transfer integrity with SHA256 checksums:

```bash
kubectl pvc cp --checksum ./local-file.txt my-pvc:/data/local-file.txt
kubectl pvc cp --checksum my-pvc:/data/file.txt ./local-file.txt
```

With `--checksum`, the source SHA256 is computed before the transfer and the
destination SHA256 is computed after it. A mismatch prints a warning and causes
the command to exit non-zero. For recursive directory copies, each file is
verified.

Multiple sources (including remote glob expansions) are transferred in parallel.
The default concurrency level is 4; configure it with `--concurrency` / `-j`:

```bash
# Copy multiple sources with up to 8 parallel transfers
kubectl pvc cp --concurrency 8 ./logs/*.log my-pvc:/data/

# Sequential transfers
kubectl pvc cp --concurrency 1 production-data:/data/*.log backup-data:/backup/
```

Concurrent progress bars are rendered together as a block on stderr. Progress
is still disabled when stdout is redirected or piped.

### Execute commands in the agent pod

```bash
kubectl pvc exec my-pvc -n my-namespace -- bash
kubectl pvc exec my-pvc -n my-namespace -- ls -la /data

# Non-interactive (no TTY), suitable for scripts
kubectl pvc exec my-pvc -n my-namespace --command "ls -la /data"
```

### Mount via FUSE (experimental)

```bash
# Requires macFUSE (macOS) or libfuse (Linux)
kubectl pvc mount my-pvc /mnt/pvc -n my-namespace

# Force a read-write mount even if the explorer is currently read-only
# (not supported for ReadOnlyMany PVCs)
kubectl pvc mount my-pvc /mnt/pvc -n my-namespace --readwrite

# Cache directory listings and file contents (default 30s; 0 disables)
kubectl pvc mount my-pvc /mnt/pvc -n my-namespace --cache-ttl 1m
ls /mnt/pvc
cat /mnt/pvc/file.txt
# Press Ctrl+C to unmount (also cleaned up on SIGTERM/SIGHUP/panic; stale mounts left by a crash are reclaimed on the next mount)

# Multiple mounts can run concurrently at isolated mount points
kubectl pvc mount pvc-a /mnt/pvc-a -n my-namespace &
kubectl pvc mount pvc-b /mnt/pvc-b -n my-namespace &
```

> **Experimental**: the mount command may change in future releases.
>
> **Testing note:** standard CI runners do not provide FUSE kernel support. CI
> exercises the FUSE filesystem through mocked-agent unit tests and automatically
> skips the optional real-mount smoke test when FUSE is unavailable.

## How Auth Works

The plugin authenticates via your existing kubeconfig — no separate login needed.
When accessing an agent pod, it reads the bearer token from the `*-agent-token` Secret
automatically.

## Environment Variables

| Variable | Description |
|---|---|
| `$PVC_EXPLORER_NAMESPACE` | Default namespace (falls back to `default`) |
| `$PVC_EXPLORER_CONFIG` | Path to config file (defaults to `~/.kubectl-pvc.yaml`) |
| `$KUBECONFIG` | Path to kubeconfig (uses default if unset) |

## Release Process

Coming soon. Releases will be published via GitHub Actions with goreleaser when tagged.
