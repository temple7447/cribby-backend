#!/usr/bin/env bash
# Run once on the server, as root, from this folder. Safe to run again.
#   ./setup.sh api.cribby.space [more addresses]
# Caddy gets a certificate only for an address whose DNS points at the server.
set -euo pipefail
cd "$(dirname "$0")"
[ $# -ge 1 ] || { echo "give at least one address" >&2; exit 1; }
hosts=
for h in "$@"; do
  [[ "$h" =~ ^[a-z0-9-]+(\.[a-z0-9-]+)+$ ]] || { echo "not an address: $h" >&2; exit 1; }
  hosts+="${hosts:+, }$h"
done
id cribby >/dev/null 2>&1 || useradd --system --home-dir /opt/cribby --shell /usr/sbin/nologin cribby
install -d -m 755 /etc/caddy/sites
# The deploy user (made by the server's first setup) puts new versions here and
# may restart this one service, nothing else.
install -d -m 755 -o deploy -g deploy /opt/cribby /opt/cribby/releases
chown -R -h deploy:deploy /opt/cribby
rule=$(mktemp)
echo 'deploy ALL=(root) NOPASSWD: /usr/bin/systemctl restart cribby-api' > "$rule"
visudo -cqf "$rule"
install -m 440 "$rule" /etc/sudoers.d/cribby-deploy
rm -f "$rule"
install -d -m 700 /etc/cribby
install -m 644 cribby-api.service /etc/systemd/system/cribby-api.service
systemctl daemon-reload
systemctl enable -q cribby-api
cat > /etc/caddy/sites/cribby.caddy <<C
$hosts {
	encode zstd gzip
	reverse_proxy 127.0.0.1:8081 {
		# The API trusts this header; only Cloudflare may set it, and it is
		# not in front here.
		header_up -CF-Connecting-IP
		lb_try_duration 10s
	}
}
C
grep -qxF 'import /etc/caddy/sites/*.caddy' /etc/caddy/Caddyfile || printf '\nimport /etc/caddy/sites/*.caddy\n' >> /etc/caddy/Caddyfile
caddy validate --adapter caddyfile --config /etc/caddy/Caddyfile >/dev/null
systemctl reload caddy
echo "answering to: $hosts"
