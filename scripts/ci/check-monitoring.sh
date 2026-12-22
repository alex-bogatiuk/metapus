#!/usr/bin/env bash
# Checks deployments/monitoring with the programs that load it: the syntax of
# every file, the unit tests of the Prometheus rules and the Loki rule on real
# log lines. Needs Docker, curl and jq. The images are the ones the stand runs.
set -euo pipefail
cd "$(dirname "$0")/../.."
dir="$PWD/deployments/monitoring"
compose=single-tenant-deployment/docker-compose.monitoring.yml
image() { sed -n "s#^ *image: \\($1:.*\\)#\\1#p" "$compose"; }

docker run --rm --entrypoint promtool -v "$dir:/w:ro" -w /w "$(image prom/prometheus)" test rules prometheus-rules.test.yml
docker run --rm --entrypoint promtool -v "$dir/prometheus.yml:/w/prometheus.yml:ro" \
  -v "$dir/prometheus-rules.yml:/etc/prometheus/rules/metapus.yml:ro" "$(image prom/prometheus)" check config /w/prometheus.yml
docker run --rm --entrypoint amtool -v "$dir:/w:ro" "$(image prom/alertmanager)" check-config /w/alertmanager.yml
docker run --rm -v "$dir:/w:ro" "$(image otel/opentelemetry-collector-contrib)" validate --config=/w/otel-collector.yml

# promtool has no counterpart for Loki: the server loads the rule, and its own
# expression is asked about a worker's record and a line that is not JSON.
loki=$(docker run -d --rm -p 127.0.0.1::3100 -v "$dir/loki.yml:/etc/loki/loki.yml:ro" \
  -v "$dir/loki-rules.yml:/etc/loki/rules/fake/metapus.yml:ro" "$(image grafana/loki)" -config.file=/etc/loki/loki.yml)
trap 'docker rm -f "$loki" >/dev/null' EXIT
url="http://$(docker port "$loki" 3100/tcp | head -1)"
curl -sf --retry 60 --retry-delay 1 --retry-all-errors -o /dev/null "$url/ready"
now=$(date +%s)
jq -n --arg at "${now}000000000" '{streams: [
  {stream: {service_name: "metapus-app"}, values: [
    [$at, "{\"level\":\"error\",\"msg\":\"background task panicked\",\"component\":\"tenant-manager\",\"tenant_id\":\"t1\"}"],
    [$at, "{\"level\":\"error\",\"msg\":\"operation failed\",\"tenant_id\":\"t2\"}"]]},
  {stream: {service_name: "metapus-worker"}, values: [[$at, "ERROR background task panicked"]]}
]}' | curl -sf -H 'Content-Type: application/json' --data-binary @- "$url/loki/api/v1/push"
expr=$(curl -sf "$url/prometheus/api/v1/rules" | jq -er '.data.groups[].rules[] | select(.name == "BackgroundTaskPanicked").query')
got=$(curl -sfG "$url/loki/api/v1/query" --data-urlencode "query=$expr" --data-urlencode "time=$((now + 5))" |
  jq -c '[.data.result[] | .metric + {count: .value[1]}] | sort_by(.service_name)')
want='[{"component":"tenant-manager","count":"1","service_name":"metapus-app","tenant_id":"t1"},{"count":"1","service_name":"metapus-worker"}]'
if [ "$(jq -cS . <<<"$got")" != "$want" ]; then
  echo "BackgroundTaskPanicked found $got, want $want" >&2
  exit 1
fi
echo "monitoring configuration is valid"
