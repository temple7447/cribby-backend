# Cribby API on the Contabo server

`api.cribby.space` runs as the service `cribby-api` (port 8081) behind Caddy.
The server is shared with SwiftRide GO; its first setup lives in that repo.

| Task | Command (from this folder) |
|---|---|
| Put the pushed `go-port` live | `./deploy.sh` |
| Go back one version | `./deploy.sh rollback` |

Pushing to GitHub alone changes nothing on the server.

`server.conf` (not in Git) holds `SERVER=<ip address>`. Settings are in
`/etc/cribby/api.env` on the server (root only); after changing them run
`systemctl restart cribby-api` there.

`setup.sh` is run once on the server as root:
`./setup.sh api.cribby.space api-new.cribby.space`.

`BACKGROUND_JOBS=off` stops the timed emails, for a second copy that shares the
live database. Leave it unset on the live server.
