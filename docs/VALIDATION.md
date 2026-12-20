# Compatibility and validation

## Supported environment

- Linux amd64 (x86_64).
- Direct executable use requires a writable data directory; systemd is optional.
- Managed installation requires Bash, systemd, administrator access and standard Linux file/account utilities.
- sFlow v5 input, with embedded DuckDB/Parquet storage and rolling 48-hour history.

## Release checks

The release pipeline in this repository checks Go code and race-sensitive packages, frontend regressions, archive validation and installer protections, and runs one packaged quick-start smoke test (checksum, extraction, first login and real UDP ingestion) against the built archive. Every change is scanned with govulncheck. The wider black-box acceptance suite — Chromium first-login and layout checks, upgrade from earlier releases, the packaged installer on a disposable systemd host and inside a native VyOS live-ISO guest — lives in the vyos-sflow-verify repository and runs against published releases. Release artifacts include SHA256SUMS, its Sigstore signature and a CycloneDX software bill of materials; see [SECURITY.md](../SECURITY.md).

The native guest test checks installation, genuine hsflowd samples and history preservation across service restart. It does not establish disk-installed OS reboot or image-upgrade recovery.

## Operational limits

- Recovery after VyOS image upgrades is not supported. Back up before OS changes.
- Hardware forwarding throughput and VPP have not been validated.
- ARM64 is not a supported platform — releases ship for Linux amd64 only.
- UDP can lose packets. Traffic totals are sample-derived estimates, not exact interface counters.
- Memory limits are safeguards, not measured throughput guarantees. Leave resources for routing and monitor disk use.
- Maintain independent backups; full recovery from every disk-full/storage-failure scenario is not guaranteed.

## Development checks

Linux development uses Go 1.27.5, CGO, a C/C++ compiler and Node.js 22. VM acceptance additionally needs QEMU, p7zip and Expect and runs from the vyos-sflow-verify repository.

```sh
go test ./...
go vet ./...
go build -trimpath -ldflags "-X main.commit=$(git rev-parse HEAD)" -o vyos-sflow ./cmd/vyos-sflow
./vyos-sflow version
bash packaging/test-install.sh
node tests/release-contract.cjs
```

The version number comes from the `VERSION` file at the repository root, embedded by `version.go` — the single source of truth that CI, Docker and the packaging scripts also read, and that `scripts/version.sh check` holds every static copy (localized READMEs, website posts, demo recording) to; `scripts/version.sh bump X.Y.Z` sets it and syncs those copies. The commit is only known when passed with `-ldflags "-X main.commit=..."`, otherwise `version` prints `(unknown)`. `./vyos-sflow version` should print the VERSION file's version and the checked-out commit, for example `vyos-sflow X.Y.Z (<commit>)`. Release binaries are additionally linked statically; the exact command is the "Build static Linux release candidate" step in `.github/workflows/ci.yml`. Release archives store files with owner and group `0`/`root`.

See [VM acceptance](VYOS-VM-TEST.md). Run installation tests only on disposable hosts.
