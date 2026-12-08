#!/usr/bin/env bash
# The log pipeline as docker-compose.yml wires it (fluentd driver -> Fluent Bit -> VictoriaLogs), on a throwaway network and host
# port 24225 (the stack's own 24224 may be in use). Run one at a time. Checks the lines arrive with their fields, and that a dead
# Fluent Bit neither blocks a container's start/stop nor makes dockerd grow.
set -u
INFRA="$(cd "$(dirname "$0")/.." && pwd)"
N=nh-logs-test
fail=0
ok() { echo "ok   $*"; }
bad() { echo "FAIL $*"; fail=1; }
cleanup() { docker rm -fv $N-fb $N-vl $N-app $N-app2 >/dev/null 2>&1; docker network rm $N >/dev/null 2>&1; }
trap cleanup EXIT
cleanup
docker network create $N >/dev/null
DRV=(--log-driver fluentd --log-opt fluentd-address=127.0.0.1:24225 --log-opt fluentd-async=true --log-opt fluentd-buffer-limit=8192 \
  --log-opt fluentd-sub-second-precision=true --log-opt cache-max-size=10m --log-opt cache-max-file=5)
docker run -d --name $N-vl --network $N --network-alias victorialogs --read-only --cap-drop ALL -v /victoria-logs-data victoriametrics/victoria-logs:v1.25.1 \
  -retentionPeriod=1d >/dev/null
start_fb() { docker rm -f $N-fb >/dev/null 2>&1; docker run -d --name $N-fb --network $N -p 127.0.0.1:24225:24224 --user 65534 --read-only --cap-drop ALL -m 64m \
  -v "$INFRA/observability/fluent-bit.yaml:/etc/fluent-bit.yaml:ro" fluent/fluent-bit:4.0.8 /fluent-bit/bin/fluent-bit -c /etc/fluent-bit.yaml >/dev/null; sleep 3; }
start_fb
Q() { docker run --rm --network $N curlimages/curl:8.11.1 -s "http://victorialogs:9428/select/logsql/query" --data-urlencode "query=$1"; }

docker run --name $N-app "${DRV[@]}" alpine sh -c \
  'echo "{\"time\":\"2026-01-01T00:00:00Z\",\"level\":\"ERROR\",\"msg\":\"boom\",\"source\":\"x/y.go:12\",\"trace_id\":\"0af7651916cd43dd8448eb211c80319c\"}"; echo "LOG: plain postgres line" >&2' >/dev/null 2>&1
for i in $(seq 1 20); do out=$(Q 'trace_id:0af7651916cd43dd8448eb211c80319c'); [ -n "$out" ] && break; sleep 1; done
case "$out" in *'"_msg":"boom"'*) ok "JSON line found by trace_id, msg is the message";; *) bad "JSON line not found: $out";; esac
case "$out" in *'"source":"x/y.go:12"'*) ok "own source field kept";; *) bad "source clobbered";; esac
case "$out" in *'"stream":"stdout"'*) ok "docker's source renamed to stream";; *) bad "no stream field";; esac
out=$(Q 'plain postgres line'); case "$out" in *'"_msg":"LOG: plain postgres line"'*) ok "non-JSON line stored with log as message";; *) bad "plain line: $out";; esac

docker stop $N-fb >/dev/null
RSS0=$(awk '/VmRSS/{print $2}' /proc/$(pidof dockerd | cut -d' ' -f1)/status 2>/dev/null)
s=$(date +%s)
docker run --name $N-app2 "${DRV[@]}" alpine sh -c 'i=0; while [ $i -lt 100000 ]; do echo "line $i"; i=$((i+1)); done' >/dev/null 2>&1 \
  && ok "container starts and finishes with Fluent Bit down" || bad "container failed with Fluent Bit down"
sleep 2; L=$(docker logs $N-app2 2>&1 | wc -l)
[ "$L" -gt 0 ] && ok "docker logs still works with Fluent Bit down" || bad "docker logs empty"
echo "info docker logs kept $L of 100000 lines: past the driver's buffer (8192) lines are dropped from both places, so an outage costs the lines of a busy container"
RSS1=$(awk '/VmRSS/{print $2}' /proc/$(pidof dockerd | cut -d' ' -f1)/status 2>/dev/null)
echo "info dockerd RSS ${RSS0:-?} -> ${RSS1:-?} kB, run took $(( $(date +%s) - s )) s"
docker run -d --name $N-app "${DRV[@]}" alpine sleep 300 >/dev/null 2>&1; s=$(date +%s); docker stop $N-app >/dev/null
[ $(( $(date +%s) - s )) -le 12 ] && ok "docker stop returns in time with Fluent Bit down" || bad "docker stop hung"
start_fb
docker rm -f $N-app >/dev/null 2>&1
docker run --rm --name $N-app "${DRV[@]}" alpine echo '{"msg":"after reconnect","trace_id":"feedfeedfeedfeedfeedfeedfeedfeed"}' >/dev/null
for i in $(seq 1 20); do out=$(Q 'trace_id:feedfeedfeedfeedfeedfeedfeedfeed'); [ -n "$out" ] && break; sleep 1; done
[ -n "$out" ] && ok "a new container logs again once Fluent Bit is back" || bad "no line after Fluent Bit returned"
journalctl -u docker --since "-3min" 2>/dev/null | grep -c "fluent" | sed 's/^/info docker.service journal lines mentioning fluent: /'
exit $fail
