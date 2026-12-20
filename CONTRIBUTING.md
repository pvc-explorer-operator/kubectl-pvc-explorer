# Contributing to kubectl-pvc-explorer

Thank you for taking the time to contribute! Every bug report, feature idea, and code improvement makes this project better for everyone.

## Table of contents

- [Code of Conduct](#code-of-conduct)
- [Getting started](#getting-started)
- [Collaborator access and least privilege](#collaborator-access-and-least-privilege)
- [How to report a bug](#how-to-report-a-bug)
- [How to suggest a feature](#how-to-suggest-a-feature)
- [How to submit a pull request](#how-to-submit-a-pull-request)
- [CI approval](#ci-approval)
- [Branch protection](#branch-protection)
- [CI and metadata safety](#ci-and-metadata-safety)
- [Integration tests](#integration-tests)
- [FUSE tests in CI](#fuse-tests-in-ci)
- [Dependency scanning](#dependency-scanning)
- [Secret scanning](#secret-scanning)
- [Development setup](#development-setup)
- [Commit style](#commit-style)

---

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md). By participating you agree to abide by its terms. Please report unacceptable behaviour to the maintainers via a private GitHub message.

---

## Getting started

Not sure where to start? Look for issues labelled **`good first issue`** — these are intentionally scoped to be approachable without deep knowledge of the codebase.

Maintainer roles, responsibilities, and sensitive-access scope are documented in [MAINTAINERS.md](MAINTAINERS.md).

For larger changes, **open an issue first** to discuss the idea before writing code. This avoids wasted effort if the direction doesn't fit the project's scope.

## Collaborator access and least privilege

This project applies least-privilege access by default.

- New people contribute through pull requests from forks or branches without repository admin permissions.
- Collaborator access is granted by maintainers based on project need and scope of responsibility.
- The default collaborator posture is the lowest practical privilege required to do the work.
- Maintainer and sensitive-access roles are documented in [MAINTAINERS.md](MAINTAINERS.md).
- Branch protections and required checks enforce reviewed changes through pull requests on protected branches.

Maintainer-level or sensitive access (for example repository admin settings, secrets, or release controls) is only granted to trusted maintainers and must be reflected in [MAINTAINERS.md](MAINTAINERS.md).

---

## How to report a bug

Use the **Bug report** issue template. Please include:

- What you did
- What you expected to happen
- What actually happened
- Your Kubernetes version, controller version, and how you deployed (kind / in-cluster)

Security vulnerabilities should **not** be reported as public issues — see [SECURITY.md](SECURITY.md).

---

## How to suggest a feature

Use the **Feature request** issue template. Explain the problem you're trying to solve, not just the solution you have in mind. That helps us understand whether it fits the project's scope and discuss alternatives.

---

## How to submit a pull request

1. Fork the repo and create a branch from `main`.
2. Make your changes. If you're fixing a bug, add a test that would have caught it.
3. Run the full test suite locally: `make test`
4. Run the linter: `make lint-fix`
5. Open a pull request against `main`. Fill in the PR template.

> **Note:** CI runs lint, test, integration, Trivy dependency vulnerability
> scanning, Gitleaks secret scanning, and DCO checks on pull requests, but every
> run waits for approval from a required reviewer. See
> [CI approval](#ci-approval) and [Branch protection](#branch-protection).
> See [OPENSSF_BASELINE_ISSUE_DRAFTS.md](OPENSSF_BASELINE_ISSUE_DRAFTS.md)
> for planned improvements.

A maintainer will review within a reasonable time. If you haven't heard back in a week, feel free to ping the thread.

---

## CI approval

All CI and release pipelines are gated by the `ci-approval` GitHub environment.
A run starts only after an admin or maintainer with reviewer access approves the
pending deployment:

1. Open or update a pull request.
2. In the **Actions** tab, open the pending `CI` run and select **Review
   deployments**.
3. Approve the `ci-approval` deployment. The DCO, lint, test, integration,
   Trivy dependency scan, and Gitleaks secret scan jobs then start
   automatically.

Tagged releases use the same approval gate before goreleaser runs. If a run is
cancelled or a new commit is pushed, a new approval is required.

---

## Branch protection

The `main` branch is protected by an active repository ruleset named
`Protect main`:

- Direct pushes to `main` are blocked; every change must go through a pull
  request.
- At least one approving pull request review is required.
- Stale review approvals are dismissed when new commits are pushed, and all
  review conversations must be resolved before merging.
- Force pushes and branch deletion are blocked.
- Repository admins can bypass the ruleset only when merging a pull request, so
  direct pushes remain blocked even for administrators.

Code review auto-assignment is configured in `.github/CODEOWNERS`, which maps
repository paths to the maintainers listed in [MAINTAINERS.md](MAINTAINERS.md).
Pull requests automatically request review from the matching code owners.
When adding or changing maintainers, update both `MAINTAINERS.md` and
`.github/CODEOWNERS`.

Repository admins manage the ruleset under **Settings → Rules → Rulesets** or
through the REST API (`GET /repos/{owner}/{repo}/rulesets`). Update this section
when ruleset settings change.

---

## CI and metadata safety

The following policy applies to all CI and release workflows.

Workflow inputs are treated as untrusted unless proven otherwise. In particular, branch names, tag names, pull request metadata, and event payload fields must be validated before they are used in shell commands, filenames, API paths, or release operations.

Project policy for CI scripts:

- Validate untrusted metadata using an allowlist before use.
- Quote shell variables and avoid direct interpolation of unchecked event values.
- Fail fast when metadata does not match the expected format.

The release workflow enforces this by validating tag names against an allowlist pattern before creating releases and publishing release assets.

---

## Integration tests

Integration tests use controller-runtime's `envtest` (a real kube-apiserver and
etcd, no kubelet/agent pods). Install the test binaries once:

```bash
go install sigs.k8s.io/controller-runtime/tools/setup-envtest@latest
export KUBEBUILDER_ASSETS="$(setup-envtest use -p path)"
```

Then run:

```bash
make test-integration
```

The workflow test exercises `wake`, `cp`, `ls`, and `sleep` end-to-end against
the API server, using an in-memory agent stub for file endpoints. If envtest
assets are not available the test is skipped with instructions.

## FUSE tests in CI

Standard GitHub Actions runners (including `ubuntu-latest`) do not provide a FUSE
kernel module or `/dev/fuse`, so mounting a real FUSE filesystem is not possible
in the normal test workflow. FUSE behavior is therefore covered in CI without a
kernel mount:

- `internal/pvcfs` tests use the in-memory `fakeAgent` and `fileAgent` interface
  to test reads, writes, read-only enforcement, error mapping, caching, and the
  go-fuse handlers.
- `internal/commands` tests cover mount flag parsing, FUSE detection for macOS
  and Linux paths, mountpoint validation, and PID lock/stale mount handling.
- `TestKernelMountSmoke` in `internal/pvcfs/kernel_mount_test.go` performs a real
  mount only when the host exposes FUSE. On CI runners without FUSE support it
  is skipped with an explanatory message rather than failing.

## Dependency scanning

CI runs Trivy (`aquasecurity/trivy-action`) on every pull request and push to
`main`, after the `ci-approval` gate. The filesystem scan checks Go module
dependencies for known vulnerabilities and fails the `trivy` check when any
CRITICAL or HIGH severity vulnerability is found. Run the same scan locally
with:

```bash
trivy fs --scanners vuln --severity CRITICAL,HIGH --exit-code 1 .
```

## Secret scanning

CI runs Gitleaks on every pull request and push to `main`, after the
`ci-approval` gate. The scan uses the repository's `.gitleaks.toml` config and
scans Git history, failing the `gitleaks` check when a suspected secret is
detected. Run the same scan locally with:

```bash
gitleaks git --config .gitleaks.toml --redact --verbose --no-banner .
```

## Development setup

**Prerequisites:** Go 1.26+, [kind](https://kind.sigs.k8s.io/).

```bash
# Clone the PVC Explorer operator (required — provides the CRDs and controller)
git clone https://github.com/pvc-explorer-operator/pvc-explorer.git

# Clone this repo side by side
git clone https://github.com/pvc-explorer-operator/kubectl-pvc-explorer.git

# Spin up the full dev environment (Kind cluster + PVC Explorer controller + demo PVCs)
cd pvc-explorer
./kind/setup.sh

# Build and install the plugin
cd ../kubectl-pvc-explorer
make install

# Verify
kubectl pvc list
```

---

## Developer Certificate of Origin

By contributing to this project, you certify that:

1. You created the code you're submitting, or you have the right to contribute it.
2. You understand this project and its code will be used under the Apache 2.0 License.
3. You understand your contributions are made under the same license.

We enforce the Developer Certificate of Origin (DCO) on all commits. Sign each commit with:

```bash
git commit -s -m "Your commit message"
```

The `-s` flag adds a `Signed-off-by` line to your commit message. This indicates your agreement with the DCO.

The `dco` job in the `CI` GitHub Actions workflow verifies that every commit in a
pull request has a `Signed-off-by` trailer matching the commit author or
committer. Pull requests with unsigned commits fail the `dco` check. To fix
existing commits, run `git rebase --signoff <base-branch>` and force-push the
branch.

---

## Commit style

We use [Conventional Commits](https://www.conventionalcommits.org/):

```text
feat: add idle timeout override per PVCExplorer
fix: handle RWO PVC on multi-node consumers correctly
docs: clarify mount policy matrix
chore: bump controller-runtime to v0.24
```

This keeps the auto-generated release notes readable.
