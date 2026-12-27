#!/usr/bin/env bash
# Builds the pushed go-port branch, sends it to the server and switches to it.
# If the new version does not answer, the previous one is put back.
#   ./deploy.sh              the current go-port
#   ./deploy.sh rollback     the version before this one
set -euo pipefail
die() { echo "STOP: $*" >&2; exit 1; }
cd "$(dirname "$0")/../.."
[ -f deploy/contabo/server.conf ] || die "create deploy/contabo/server.conf with SERVER=<ip address>"
SERVER=$(sed -n 's/^SERVER=//p' deploy/contabo/server.conf | tr -d ' "')
[[ "$SERVER" =~ ^[A-Za-z0-9.:-]+$ ]] || die "SERVER in server.conf is not an address"
KEY=${CRIBBY_SSH_KEY:-$HOME/.ssh/swiftride_contabo}
[ -f "$KEY" ] || die "no SSH key at $KEY"
SSH=(ssh -i "$KEY" -o IdentitiesOnly=yes -o ConnectTimeout=15 "deploy@$SERVER")

if [ "${1:-}" = rollback ]; then
  REL=$("${SSH[@]}" 'cat /opt/cribby/previous 2>/dev/null') || die "there is no earlier version"
else
  [ "$(git branch --show-current)" = go-port ] || die "only go-port is deployed"
  git diff --quiet HEAD || die "there are uncommitted changes"
  git fetch -q origin go-port
  [ "$(git rev-parse HEAD)" = "$(git rev-parse origin/go-port)" ] || die "go-port is not the same as on GitHub: push or pull first"
  REL=$(git rev-parse --short=12 HEAD)
  echo "Testing and building $REL"
  go vet ./... && env -u TEST_DATABASE_URL go test ./... >/dev/null || die "tests failed: run go test ./..."
  out=$(mktemp -d); trap 'rm -rf "$out"' EXIT
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$out/api" ./cmd/server
  echo "Sending"
  # Uploaded under another name first: a broken upload is never started.
  "${SSH[@]}" "set -e; cd /opt/cribby/releases; mkdir -p $REL; cat > $REL/api.part; echo '$(shasum -a 256 "$out/api" | cut -d' ' -f1)  $REL/api.part' | sha256sum -c --quiet; chmod 755 $REL/api.part; mv -f $REL/api.part $REL/api" < "$out/api"
fi

"${SSH[@]}" bash -s -- "$REL" <<'R'
set -euo pipefail
cd /opt/cribby
[ -x "releases/$1/api" ] || { echo "version $1 is not on the server" >&2; exit 1; }
old=$(readlink current 2>/dev/null | sed 's#.*releases/##' || true)
use() { ln -sfn "releases/$1" current.new && mv -Tf current.new current && sudo systemctl restart cribby-api </dev/null; }
# /health/ready also asks the database.
works() {
  for _ in $(seq 1 30); do
    sleep 1
    curl -fsS -m 10 -o /dev/null http://127.0.0.1:8081/health/ready 2>/dev/null && return 0
  done
  return 1
}
use "$1"
if ! works; then
  echo "Version $1 does not answer. Look at: journalctl -u cribby-api" >&2
  if [ -n "$old" ] && [ "$old" != "$1" ]; then
    use "$old"
    works && echo "Went back to $old." >&2 || echo "$old does not answer either." >&2
  fi
  exit 1
fi
[ -z "$old" ] || [ "$old" = "$1" ] || echo "$old" > previous
# Keep the five newest, and never remove the two in use.
ls -1t releases | tail -n +6 | while read -r r; do
  [ "$r" = "$1" ] || [ "$r" = "$(cat previous 2>/dev/null)" ] || rm -rf "releases/${r:?}"
done
echo "Running: $1"
R
