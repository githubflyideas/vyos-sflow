#!/usr/bin/env bash
# The release version has one source of truth: the VERSION file at the
# repository root. The binary embeds it (version.go), CI, Docker, the
# packaging scripts and the tests read it, and the places that cannot
# read it at run time -- the localized READMEs, the VyOS guide, the
# website posts and the demo recording -- carry a static copy.
#
#   scripts/version.sh check        fail if any static copy, the newest
#                                   CHANGELOG heading or a reintroduced
#                                   literal disagrees with VERSION
#   scripts/version.sh bump X.Y.Z   set VERSION and sync every static
#                                   copy to it
#   scripts/version.sh bump         sync every static copy to the
#                                   VERSION file as it already stands
#                                   (after editing that one file)
#
# bump never rewrites CHANGELOG history: when the newest heading is
# not the new version it prepends a fresh section with a TODO line,
# and check keeps failing until real release notes replace that line,
# so a placeholder can never ship. Historical version mentions are
# not static copies and are left alone: CHANGELOG sections below the
# newest, and the screenshot archive under docs/images/.
set -euo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"

fail() { printf 'version.sh: %s\n' "$*" >&2; exit 1; }
semver='[0-9]+\.[0-9]+\.[0-9]+'

read_version() {
    [[ -f VERSION ]] || fail 'VERSION file is missing'
    local v
    v=$(tr -d '[:space:]' < VERSION)
    [[ $v =~ ^$semver$ ]] || fail "VERSION is not X.Y.Z: $v"
    printf '%s' "$v"
}

# Static copies: files that must name the current version in text and
# are synced by bump. Everything else either reads VERSION or must
# not carry the version at all.
static_files() {
    printf '%s\n' README.md README.*.md docs/VYOS.md \
        site/posts/*/vyos-sflow-first-look.md scripts/demo/data.json
}

# Files that read VERSION instead of carrying a copy; check holds
# them to that, so a literal cannot creep back in unnoticed.
dynamic_files() {
    printf '%s\n' version.go cmd/vyos-sflow/startup.go \
        cmd/vyos-sflow/startup_test.go scripts/demo/recorder/main.go \
        scripts/build-self-installer.sh packaging/install.sh \
        packaging/setup.sh Dockerfile .github/workflows/ci.yml \
        .github/workflows/docker.yml \
        .github/workflows/readme-screenshots.yml
}

repo_files() {
    if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
        git ls-files -c -o --exclude-standard
    else
        find . -type f -not -path './.git/*' | sed 's|^\./||'
    fi
}

check() {
    local v bad=0 f m found
    v=$(read_version)

    # Every version-shaped reference to this product, anywhere in the
    # tree, names the current version. This is what catches a static
    # copy bump missed, and a literal reintroduced into dynamic code.
    while IFS= read -r f; do
        case $f in
            CHANGELOG.md|docs/images/*|scripts/version.sh) continue ;;
        esac
        [[ -f $f ]] || continue
        found=$(grep -I -E -o \
            "vyos-sflow[-: ]v?$semver|releases/download/v$semver" \
            -- "$f" 2>/dev/null || true)
        [[ -n $found ]] || continue
        while IFS= read -r m; do
            if [[ ${m##*v} != "$v" && ${m##*[-: ]} != "$v" ]]; then
                printf 'version.sh: %s: %s is not VERSION %s\n' "$f" "$m" "$v" >&2
                bad=1
            fi
        done <<< "$found"
    done < <(repo_files)

    # The demo recording's recorded status version is a static copy.
    if ! grep -q "\"version\":\"$v\"" scripts/demo/data.json; then
        printf 'version.sh: scripts/demo/data.json: recorded version is not %s\n' "$v" >&2
        bad=1
    fi

    # Static copies still carry the version at all: a deleted or
    # gutted download block is a miss too.
    while IFS= read -r f; do
        if ! grep -q -F "$v" -- "$f"; then
            printf 'version.sh: %s: does not mention VERSION %s\n' "$f" "$v" >&2
            bad=1
        fi
    done < <(static_files)

    # Dynamic files read VERSION and carry no version literal of
    # their own. Other tools' versions (Go, Playwright) do not match
    # these shapes and are not this check's business.
    while IFS= read -r f; do
        if ! grep -qE 'VERSION|vyossflow\.Version' -- "$f"; then
            printf 'version.sh: %s: does not read VERSION\n' "$f" >&2
            bad=1
        fi
        if grep -I -E -q "(^|[^A-Za-z_])(version|VERSION)[[:space:]]*=[[:space:]]*\"?$semver" -- "$f"; then
            printf 'version.sh: %s: carries a version literal; read VERSION instead\n' "$f" >&2
            bad=1
        fi
    done < <(dynamic_files)

    # The systemd unit cannot read VERSION; it carries no version.
    if grep -E -q "$semver" packaging/vyos-sflow.service; then
        printf 'version.sh: packaging/vyos-sflow.service: carries a version; it cannot read VERSION, so it must carry none\n' >&2
        bad=1
    fi

    # The newest CHANGELOG section is this version, with real notes.
    local top
    top=$(sed -n 's/^## \([0-9][0-9.]*\)[[:space:]]*$/\1/p' CHANGELOG.md | head -1)
    if [[ $top != "$v" ]]; then
        printf 'version.sh: CHANGELOG.md: newest section is %s, VERSION is %s\n' "$top" "$v" >&2
        bad=1
    elif awk -v h="## $v" '$0==h{on=1;next} /^## /{if(on)exit} on' CHANGELOG.md |
            grep -q 'TODO: write release notes'; then
        printf 'version.sh: CHANGELOG.md: %s still has placeholder release notes\n' "$v" >&2
        bad=1
    fi

    ((bad == 0)) || fail "version copies disagree with VERSION $v (run: scripts/version.sh bump)"
    printf 'version.sh: all version copies agree with VERSION %s\n' "$v"
}

bump() {
    local v f tmp top
    if (($#)); then
        [[ $1 =~ ^$semver$ ]] || fail "not an X.Y.Z version: $1"
        printf '%s\n' "$1" > VERSION
    fi
    v=$(read_version)

    # Sync the static copies by shape, not by the old value, so this
    # also repairs a copy that was missed or mistyped earlier.
    while IFS= read -r f; do
        tmp=$(mktemp)
        sed -E \
            -e "s/vyos-sflow-$semver-linux-amd64/vyos-sflow-$v-linux-amd64/g" \
            -e "s#releases/download/v$semver/#releases/download/v$v/#g" \
            -e "s/vyos-sflow:$semver/vyos-sflow:$v/g" \
            -e "s/\"version\":\"$semver\"/\"version\":\"$v\"/g" \
            -- "$f" > "$tmp"
        cat "$tmp" > "$f"
        rm -f "$tmp"
    done < <(static_files)

    top=$(sed -n 's/^## \([0-9][0-9.]*\)[[:space:]]*$/\1/p' CHANGELOG.md | head -1)
    if [[ $top != "$v" ]]; then
        tmp=$(mktemp)
        {
            printf '# Changelog\n\n## %s\n\n- TODO: write release notes for %s.\n\n' "$v" "$v"
            tail -n +2 CHANGELOG.md | sed -e '1{/^$/d;}'
        } > "$tmp"
        cat "$tmp" > CHANGELOG.md
        rm -f "$tmp"
        printf 'version.sh: CHANGELOG.md: new %s section prepended; write its release notes\n' "$v"
    fi
    printf 'version.sh: static copies synced to VERSION %s; now run: scripts/version.sh check\n' "$v"
}

case ${1-} in
    check) (($# == 1)) || fail 'usage: version.sh check'; check ;;
    bump) (($# <= 2)) || fail 'usage: version.sh bump [X.Y.Z]'; bump "${@:2}" ;;
    *) fail 'usage: version.sh check | bump [X.Y.Z]' ;;
esac
