# Capacity — measured, not guessed (B11.4 input)

Filled in from `infra/scripts/loadtest.sh` runs (B11.1 `mix`, B11.2 `flashsale`); nothing below is measured yet. B11.4 turns it into "how much per 100k MAU, what fills first, when one machine is not enough". Method and the harness: `infra/README.md` "Load tests", `docs/backend-steps.md` B11.1.

**Read the numbers with these limits**: k6 runs on the same host as the stack (pinned to `LOADTEST_CPUSET`, its own CPU is not measured; the services have CPU quotas, not cpusets, so they share those cores); loopback latency is optimistic; no CDN in front (so the backend sees every page); the catalog is the dev seed. The final B11.4 numbers should come from k6 on another machine.

## Runs

One row per run. `knee` = the first read stage (1x = 200 pages/s ≈ 360 backend requests/s (1.8 per page), the §0 evening peak) that failed its SLO (failures < 0.5%, read p99 < 300 ms, no dropped iterations), or "none up to 4x".

| date | git | scenario | host (cores/RAM) | k6 cores | knee | orders p99 | first saturated component and how it showed (throttled_s, pool waits, Postgres wait events) | SLO verdict |
|---|---|---|---|---|---|---|---|---|
| | | | | | | | | |

## Per container (CPU-seconds, throttled seconds, peak RAM) of the run at the knee and at 1x

| container | cpu_s @1x | cpu_s @knee | throttled_s | peak MiB | note |
|---|---|---|---|---|---|
| | | | | | |

## Postgres at the knee

Top statements by total time (from `pg_stat_statements`), wait events sampled every 5 s, connections used against the pools (8 per service, 14 per database, 100 in all).

## Flash sale (B11.2)

Sale id, units sold vs quota, per-shopper limit result, losers' p99, any `UNAVAILABLE` (a 2 s `lock_timeout`), the catalog inventory row as a second hot spot, what `PASS`/`FAIL` the 13 checks printed.
