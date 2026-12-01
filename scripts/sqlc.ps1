# Runs sqlc in Docker with a pinned version, so everyone generates identical code.
# Native Windows builds of sqlc need a C compiler; Docker avoids that.
#
# Usage, from the repo root:
#   ./scripts/sqlc.ps1 version
#   ./scripts/sqlc.ps1 generate
#
# To upgrade: change $version, run generate, and commit both together.

$version = "1.31.1"

docker run --rm -v "${PWD}:/src" -w /src "sqlc/sqlc:$version" @args
exit $LASTEXITCODE
