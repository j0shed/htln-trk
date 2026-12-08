# htln-trk v1 API build note, 2026-12-08

First feature build on top of the vendored Magnetron base (0.1.0).
Local code only, not deployed, not pushed to GitHub.

## What was built

1. Aggregator core (`internal/core/record.go`): normalized server
   record, dedupe by (protocol, host, port) with best entry winning
   (online, then user count present, then description) and sources
   merged, case-insensitive search filter, directory sort (online,
   users, name).
2. Hotline adapter (`internal/adapter/hotline/`): TRTP liveness probe
   (hello plus guest login, 10 second timeout, any well-formed reply
   proves the server is alive) and the BigRedH JSON client
   (servers.json plus live.json, converted to normalized records).
3. Liveness loop (`internal/registry/`): new registrations are
   probed on a 1 minute interval until they answer or hit 3
   failures, then on the hourly interval like every other server. 3
   consecutive failures delists (kept in the record, not advertised).
   HTRK listings and the HTTP API only list verified and online
   servers. New DB fields: Online, Verified, Failures, LastProbe on
   registered and federated servers; Status, LatencyMs, LastFetch,
   LastSuccess, LastError, ListHash, ConsecutiveFailures on trackers.
   Registration refresh now preserves first seen and liveness state
   (the Magnetron code reset both on every heartbeat).
4. BigRedH poller (`internal/registry/`): polls every 15 minutes,
   upserts federated servers under tracker.bigredh.com, preserves
   local liveness state on update, records tracker health. BigRedH
   is a source, not a dependency.
5. v3 HTTP API (`internal/api/v3.go`): GET /api/v1/servers (q,
   protocol, online, page, limit; default 100 per page, max 1000),
   GET /api/v1/servers/{addr}, GET /api/v1/servers/{addr}/info
   (empty in v1), GET /api/v1/trackers, GET /api/v1/tracker/info,
   GET /api/v1/tracker/stats, GET /api/v1/health, plus the
   /api/trackers back-compat alias in the old proxy shape. Envelope
   is {data, error}. The old Magnetron REST shapes are superseded
   and their routes are no longer registered: their subtree patterns
   conflict with the v3 wildcard routes in Go's mux (found by the
   smoke test, which panicked before the fix).
6. Config: Liveness section (ProbeTimeout 10s, RecheckInterval 1h,
   UnverifiedInterval 1m, MaxFailures 3) and BigRedH section
   (Enabled, ServersURL, LiveURL, PollInterval 15m), with
   ApplyDefaults for configs generated before these sections
   existed.

## What was tested

- go build ./... clean, go vet ./... clean, go test ./... all pass
  (core, adapter/hotline, api, db, proto/client, proto/server,
  registry).
- Probe verified against a fake TRTP server in tests, and once
  against the live Mobius server at 129.146.246.38:5500 (online in
  0.28s, temporary test removed after the check).
- HTRK listing test: the real TCP listing server lists a verified
  server and hides an unverified one.
- API tests: list, search, protocol filter, online filter, paging,
  single server, info, trackers, tracker info, stats, health, and
  the legacy alias, with unverified, dead, and duplicate entries
  excluded by dedupe.
- Live smoke test (local binary, test ports, 30 seconds): BigRedH
  poll fetched 119 servers in 2219ms; /api/v1/servers returned 68
  listed (67 federated online plus 1 deduped static entry);
  /api/v1/trackers showed BigRedH answering with 119 servers and
  67 online; /api/trackers returned the old proxy shape with 68
  servers; health ok, version 0.1.0.

## Known limits in this build

- UDP registration could not be tested from the sandbox (outbound
  UDP is blocked there), so the registration-to-probe-to-listing
  path was verified in pieces, not end to end over UDP. The UDP
  receipt code is unchanged Magnetron code; the probe, the listing
  filter, and the API were each verified live.
- The DB is the Magnetron in-memory SQLite
  (file::memory:?cache=shared), so all state is lost on restart.
  The spec wants a SQLite file owned by the service; that is
  remaining work.
- Ban list: stats reports bans 0. The ban list config and
  enforcement are not built yet.
- No HTRK v2 auth, no v3 TLV, no HTFD, no KDX/Carracho/GameSpy/BBS
  adapters, no HTML search page, no web client Directory update.
  All out of scope for this step, per the spec.
- The .github/workflows/docker-image.yml file and the 6
  binary/non-UTF-8 Hotline protocol reference docs are still local
  only and not on GitHub, same as before this build.

## Local commits

- 0359906 htln-trk: aggregator core record, dedupe, and search filter
- a833055 htln-trk: Hotline adapter liveness probe and BigRedH JSON source
- 935c226 htln-trk: liveness probing loop and BigRedH JSON poller
- 4429877 htln-trk: v3-shaped HTTP API plus /api/trackers back-compat alias

Not pushed to GitHub. Joshua approves the push.

## What remains for v1

- Push the local commits to https://github.com/j0shed/htln-trk
  (after Joshua's go).
- HTML search page at htln.fyi, reading the new API.
- Web client Directory update to consume the v3 API shape.
- Firewall: TCP 5498 and UDP 5499 open in the Oracle security
  list (needs Joshua's go under the Oracle ask-first rule).
- Deploy to the Oracle box and retire the tracker proxy, after the
  service is verified live (listing answers, registrations
  accepted, API returns the same servers).
- Ban list config and enforcement.
- SQLite file store instead of in-memory, so state survives a restart.
- Direct HTRK tracker polling of the four classic trackers (Phase A
  of the tracker tracker), as a second source beside BigRedH.
