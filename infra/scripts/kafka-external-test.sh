#!/usr/bin/env bash
# B8.9 on a throwaway broker (Compose project nh-kafka-ext, its own volume; the dev stack, project `infra`, is not touched): the EXTERNAL
# listener of docker-compose.kafka-external.yml with the account of scripts/kafka-external.sh, used from outside the container the way the
# AI side would. Needs Docker; takes a few minutes (Kafka's JVMs start slowly). Host port 19093 must be free.
# What it cannot show: the firewall allowlist, the 7-day re-read under load, the lag dashboard (docs/backend-steps.html B8.9, "Chưa làm").
set -u
INFRA="$(cd "$(dirname "$0")/.." && pwd)"
cd "$INFRA"
fail=0
ok() { echo "ok   $*"; }
bad() { echo "FAIL $*"; fail=1; }
TLS="$INFRA/kafka/tls"
MADE_TLS=0
WORK="$(mktemp -d)"
IMG=apache/kafka:3.9.1
export KAFKA_TLS_KEY_PASS=""
# The same variables serve scripts/kafka-external.sh, which runs plain `docker compose`.
export COMPOSE_PROJECT_NAME=nh-kafka-ext COMPOSE_FILE=docker-compose.yml:docker-compose.dev.yml:docker-compose.kafka-external.yml COMPOSE_PROFILES=kafka
DC() { docker compose "$@"; }
cleanup() { DC down -v >/dev/null 2>&1; rm -rf "$WORK"; [ "$MADE_TLS" = 1 ] && rm -rf "$TLS"; }
trap cleanup EXIT

if [ ! -e "$TLS/keystore.p12" ]; then scripts/kafka-tls.sh >/dev/null && MADE_TLS=1 || { echo "no certificate"; exit 1; }; fi
KAFKA_TLS_KEY_PASS="$(cat "$TLS/passphrase")"
export KAFKA_TLS_KEY_PASS
AI_PASS="$(openssl rand -hex 16)"
DC up -d --no-deps --wait kafka >/dev/null 2>&1 || { echo "broker did not start"; DC logs kafka 2>&1 | tail -20; exit 1; }
ok "broker up with the EXTERNAL listener and the authorizer"

# Seed through the internal listener (the way tracking writes): one record in each topic, the dead-letter topic too.
TOPICS="user-behavior.v1 commerce-events.v1 user-privacy.v1 user-consent.v1 user-profile.v1 catalog-items.v1"
for t in $TOPICS commerce-events.dlq; do
  DC exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --create --topic "$t" --partitions 1 >/dev/null 2>&1
  printf 'k:seed-%s\n' "$t" | DC exec -T kafka /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server localhost:9092 --topic "$t" \
    --property parse.key=true --property key.separator=: >/dev/null 2>&1
done
if printf '%s' "$AI_PASS" | scripts/kafka-external.sh ai >/dev/null; then ok "account provisioned"; else bad "kafka-external.sh failed"; fi
printf '%s' "short" | scripts/kafka-external.sh ai >/dev/null 2>&1 && bad "a short password was accepted" || ok "a short password is refused"

# Client files: private, and readable by the container because it runs as this user.
cfg() { # name protocol user pass
  cat >"$WORK/$1.properties" <<EOF
security.protocol=$2
sasl.mechanism=SCRAM-SHA-512
sasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required username="$3" password="$4";
ssl.truststore.type=PKCS12
ssl.truststore.location=/tls/truststore.p12
ssl.truststore.password=$KAFKA_TLS_KEY_PASS
EOF
}
chmod 700 "$WORK"
cfg ai SASL_SSL ai "$AI_PASS"
cfg wrong SASL_SSL ai "not-the-password"
cfg plain SASL_PLAINTEXT ai "$AI_PASS"
printf 'security.protocol=PLAINTEXT\n' >"$WORK/anon.properties"
chmod 600 "$WORK"/*.properties
CLIENT() { timeout 90 docker run ${STDIN:+-i} --rm --network host --user "$(id -u)" -v "$WORK:/cfg:ro" -v "$TLS:/tls:ro" "$IMG" "$@" 2>&1; }
EXT=localhost:19093
consume() { # topic group config
  CLIENT /opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server $EXT --topic "$1" --group "$2" --from-beginning --max-messages 1 --timeout-ms 20000 \
    --consumer.config "/cfg/$3.properties"
}

for t in $TOPICS; do
  out=$(consume "$t" ai-test ai)
  case "$out" in *"seed-$t"*) ok "reads $t";; *) bad "cannot read $t: $(echo "$out" | tail -2)";; esac
done
out=$(consume commerce-events.dlq ai-test ai)
case "$out" in *"seed-commerce-events.dlq"*) bad "READ THE DEAD-LETTER TOPIC";; *"not authorized"* | *"Not authorized"*) ok "the dead-letter topic is refused";; *) bad "dead-letter topic: unexpected answer: $(echo "$out" | tail -2)";; esac
out=$(consume user-consent.v1 other-test ai)
case "$out" in *"seed-user-consent.v1"*) bad "a group without the ai- prefix was accepted";; *"not authorized"* | *"Not authorized"*) ok "a group without the ai- prefix is refused";; *) bad "other group: unexpected answer: $(echo "$out" | tail -2)";; esac
out=$(echo "x" | STDIN=1 CLIENT /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server $EXT --topic commerce-events.v1 --producer.config /cfg/ai.properties)
end=$(DC exec -T kafka /opt/kafka/bin/kafka-get-offsets.sh --bootstrap-server localhost:9092 --topic commerce-events.v1 2>&1)
case "$out" in *"uthoriz"* | *"not authorized"*) [ "${end##*:}" = 1 ] && ok "writing is refused, and nothing was written" || bad "write refused but the topic changed: $end";; *) bad "write: unexpected answer: $(echo "$out" | grep -iE "author|error" | head -3)";; esac
out=$(CLIENT /opt/kafka/bin/kafka-topics.sh --bootstrap-server $EXT --command-config /cfg/ai.properties --create --topic stray.v1)
case "$out" in *"Authorization"* | *"not authorized"* | *"Not authorized"*) ok "creating a topic is refused";; *) bad "create topic: unexpected answer: $(echo "$out" | tail -2)";; esac
out=$(CLIENT /opt/kafka/bin/kafka-topics.sh --bootstrap-server $EXT --command-config /cfg/ai.properties --delete --topic user-consent.v1)
case "$out" in *"Authorization"* | *"not authorized"* | *"Not authorized"*) ok "deleting a topic is refused";; *) bad "delete topic: unexpected answer: $(echo "$out" | tail -2)";; esac
DC exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --list 2>&1 | grep -q '^stray.v1$' && bad "a topic was created from outside" || ok "no stray topic exists"

out=$(consume user-consent.v1 ai-test wrong)
case "$out" in *"seed-user-consent.v1"*) bad "a wrong password was accepted";; *"uthentication"*) ok "a wrong password is refused";; *) bad "wrong password: unexpected answer: $(echo "$out" | tail -2)";; esac
for c in plain anon; do
  out=$(consume user-consent.v1 ai-test $c)
  case "$out" in *"seed-user-consent.v1"*) bad "a $c connection read a topic";; *) ok "a $c connection (no TLS) reads nothing";; esac
done
if (exec 3<>/dev/tcp/127.0.0.1/19092) 2>/dev/null; then bad "a plaintext port is published on the host"; else ok "no plaintext port is published on the host"; fi

q=$(DC exec -T kafka /opt/kafka/bin/kafka-configs.sh --bootstrap-server localhost:9092 --describe --entity-type users --entity-name ai 2>&1)
case "$q" in *"consumer_byte_rate=1.048576E7"*) ok "the quota is set on the account";; *) bad "no quota: $q";; esac
echo "info the quota THROTTLES (it never refuses): enforcement under a 7 day re-read is not measured here"
exit $fail
