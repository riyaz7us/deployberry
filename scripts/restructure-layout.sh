#!/bin/bash
# Moves the Go workspace (four modules joined by go.work) to a single module:
#
#   shared/<pkg>              -> internal/shared/<pkg>
#   containerapps/            -> internal/containerapps/
#   deployberry/core/<pkg>    -> internal/core/<pkg>   (core/utils/sysinfo -> internal/core/sysinfo)
#   deployberry/*.go          -> cmd/deployberry/
#   ui/go.mod                 -> removed; package ui is part of the module
#
# Only files move and import paths change, so that the same script can be run on every branch
# (master and legacy/native) and later changes merge between them. Run it from a clean tree at the
# repository root, then review and commit the result. Folders that do not exist are skipped.
set -euo pipefail

MODULE="github.com/riyaz7us/deployberry"
cd "$(dirname "${BASH_SOURCE[0]}")/.."

if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
    echo "Error: commit or stash your changes first." >&2
    exit 1
fi
if [ ! -f go.work ]; then
    echo "Error: go.work is missing; the layout has already been converted." >&2
    exit 1
fi

move() {
    # Skip paths without tracked files, such as empty folders left from deleted packages
    [ -n "$(git ls-files -- "$1")" ] || return 0
    mkdir -p "$(dirname "$2")"
    git mv "$1" "$2"
}

# 1. Collect the third-party requirements of every module, keeping the highest version of each.
requirements=$(
    for f in */go.mod; do
        sed -n '/^require (/,/^)/{/^require (/d;/^)/d;p}; s/^require \([^(].*\)$/\1/p' "$f"
    done | sed 's#//.*##' | awk 'NF == 2 && $1 ~ /\./ {print $1, $2}' | sort -k1,1 -k2,2V |
        awk '{v[$1] = $2} END {for (m in v) print m "@" v[m]}' | sort
)
go_version=$(sed -n 's/^go //p' go.work)
toolchain=$(sed -n 's/^toolchain //p' go.work)

# 2. Move the packages.
for dir in shared/*/; do
    move "${dir%/}" "internal/shared/$(basename "$dir")"
done
move containerapps internal/containerapps
move deployberry/core/utils/sysinfo internal/core/sysinfo
for dir in deployberry/core/*/; do
    move "${dir%/}" "internal/core/$(basename "$dir")"
done
mkdir -p cmd/deployberry
for f in deployberry/*.go; do
    move "$f" "cmd/deployberry/$(basename "$f")"
done

# 3. Remove the per-module files, and the build outputs that were committed in deployberry/.
for f in go.work go.work.sum shared/go.mod shared/go.sum internal/containerapps/go.mod \
    internal/containerapps/go.sum deployberry/go.mod deployberry/go.sum ui/go.mod ui/go.sum \
    deployberry/.gitignore deployberry/deployberry.exe deployberry/gin-bin; do
    if git ls-files --error-unmatch "$f" >/dev/null 2>&1; then git rm -q -f --cached "$f"; rm -f "$f"; fi
done
if ! grep -qx 'gin-bin\*' .gitignore; then
    [ -n "$(tail -c1 .gitignore)" ] && echo >>.gitignore
    printf '%s\n' '*.exe' 'gin-bin*' >>.gitignore
fi

# 4. Rewrite import paths (only quoted paths at the start of an import line).
files=$(git ls-files '*.go')
sed -i -E \
    -e "s#^(\s*(import\s+)?([A-Za-z_.]+\s+)?)\"shared/#\1\"$MODULE/internal/shared/#" \
    -e "s#^(\s*(import\s+)?([A-Za-z_.]+\s+)?)\"containerapps(/[^\"]*)?\"#\1\"$MODULE/internal/containerapps\4\"#" \
    -e "s#^(\s*(import\s+)?([A-Za-z_.]+\s+)?)\"deployberry/core/utils/sysinfo\"#\1\"$MODULE/internal/core/sysinfo\"#" \
    -e "s#^(\s*(import\s+)?([A-Za-z_.]+\s+)?)\"deployberry/core/#\1\"$MODULE/internal/core/#" \
    -e "s#^(\s*(import\s+)?([A-Za-z_.]+\s+)?)\"ui\"#\1\"$MODULE/ui\"#" \
    $files

# 5. Development data was found relative to deployberry/; commands now run from the repository root.
sed -i 's#filepath.Abs("../.dev")#filepath.Abs(".dev")#; s#baseDir = "../.dev"#baseDir = ".dev"#' \
    internal/shared/globals/globals.go

# 6. Build and run from the repository root.
sed -i -E \
    -e 's#cd deployberry && (.*) -o \.\./bin/([^ ]+) \.$#\1 -o bin/\2 ./cmd/deployberry#' \
    -e 's#cd deployberry && \$\(GO_RUN\) (.*)\.$#$(GO_RUN) \1./cmd/deployberry#' \
    Makefile

# 7. Create the single module with the collected versions.
go mod init "$MODULE" >/dev/null 2>&1
go mod edit -go="$go_version"
[ -n "$toolchain" ] && go mod edit -toolchain="$toolchain"
for r in $requirements; do
    go mod edit -require="$r"
done
GOFLAGS=-mod=mod GOOS=linux go mod tidy
gofmt -e -l $(git ls-files "*.go") >/dev/null # fails on a syntax error
git add -A go.mod go.sum cmd internal ui Makefile .gitignore

echo "Layout converted. Build with: GOOS=linux go build ./cmd/deployberry"
