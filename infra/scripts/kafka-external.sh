#!/usr/bin/env bash
# Gives the AI side's account its place on the EXTERNAL Kafka listener (docs/backend-plan.html §5.8, B8.9). Run from infra/ with the same
# COMPOSE_FILE as the broker; it runs the Kafka tools inside the broker's container, on the internal listener.
#   printf '%s' "$PASSPHRASE" | scripts/kafka-external.sh ai
# The account's password comes on stdin, never as an argument of this script. (Kafka's own tool takes it as an argument inside the
# container for a moment: it is visible there, not on the host's command line or in Compose's.) Run it again to change the password or
# the quota: every step is idempotent. NEVER run it on production before the data processing contract is signed (backend-plan.html §13).
#
# What the account may do, and nothing else:
#   READ the six topics the AI side is given (not commerce-events.dlq: server events tracking could not translate, with real user ids)
#   READ groups whose name starts with "ai-" (consuming needs it, and so does committing offsets)
#   a consumer byte rate (KAFKA_AI_BYTE_RATE, default 10 MB/s), so re-reading 7 days cannot starve the broker
set -eu
USER_NAME="${1:?usage: kafka-external.sh <account> < password}"
case "$USER_NAME" in ai | ai-*) ;; *) echo "the account must be 'ai' or start with 'ai-'" >&2; exit 2 ;; esac
[[ "$USER_NAME" =~ ^[a-z][a-z0-9-]{1,30}$ ]] || { echo "bad account name" >&2; exit 2; }
RATE="${KAFKA_AI_BYTE_RATE:-10485760}"
[[ "$RATE" =~ ^[0-9]+$ ]] || { echo "KAFKA_AI_BYTE_RATE must be a number" >&2; exit 2; }
TOPICS="user-behavior.v1 commerce-events.v1 user-privacy.v1 user-consent.v1 user-profile.v1 catalog-items.v1" # §9; keep in step with go-common/kafka

cd "$(dirname "$0")/.."
docker compose exec -T -e ACCOUNT="$USER_NAME" -e RATE="$RATE" -e TOPICS="$TOPICS" kafka bash -c '
set -eu
read -r PASS || [ -n "$PASS" ] # the last line may have no newline
[ "${#PASS}" -ge 24 ] || { echo "the password must be at least 24 characters" >&2; exit 2; }
B=/opt/kafka/bin
BS="--bootstrap-server localhost:9092"
# One call each: the tool refuses a credential and a quota in the same one.
$B/kafka-configs.sh $BS --alter --entity-type users --entity-name "$ACCOUNT" --add-config "SCRAM-SHA-512=[password=$PASS]" >/dev/null
$B/kafka-configs.sh $BS --alter --entity-type users --entity-name "$ACCOUNT" --add-config "consumer_byte_rate=$RATE" >/dev/null
for t in $TOPICS; do
  $B/kafka-acls.sh $BS --add --allow-principal "User:$ACCOUNT" --operation Read --topic "$t" >/dev/null
done
$B/kafka-acls.sh $BS --add --allow-principal "User:$ACCOUNT" --operation Read --group ai- --resource-pattern-type prefixed >/dev/null
echo "account $ACCOUNT ready: READ on the six topics, READ on groups ai-*, consumer byte rate $RATE"
'
