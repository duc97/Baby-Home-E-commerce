#!/usr/bin/env bash
# DEV ONLY: a self-signed certificate for the EXTERNAL Kafka listener (docker-compose.kafka-external.yml), made with keytool in a
# throwaway container. Writes to DIR (default infra/kafka/tls, gitignored):
#   keystore.p12    the broker's certificate and key (readable by the broker's uid)
#   truststore.p12  the certificate alone: what a client trusts
#   passphrase      one random passphrase for both, 0600; export it as KAFKA_TLS_KEY_PASS for Compose
# Production uses a certificate for the real hostname, rendered by Vault; this script never makes one.
set -eu
INFRA="$(cd "$(dirname "$0")/.." && pwd)"
DIR="${1:-$INFRA/kafka/tls}"
mkdir -p "$DIR"
[ -e "$DIR/keystore.p12" ] && { echo "$DIR/keystore.p12 exists; remove it to make a new one" >&2; exit 1; }
(umask 077; openssl rand -hex 24 >"$DIR/passphrase")
IMG=apache/kafka:3.9.1
run() { docker run --rm --user "$(id -u)" -v "$DIR:/out" "$IMG" "$@"; }
run keytool -genkeypair -alias kafka -keyalg RSA -keysize 2048 -validity 30 -dname CN=localhost -ext SAN=dns:localhost,ip:127.0.0.1 \
  -storetype PKCS12 -keystore /out/keystore.p12 -storepass:file /out/passphrase -keypass:file /out/passphrase
run keytool -exportcert -rfc -alias kafka -keystore /out/keystore.p12 -storepass:file /out/passphrase -file /out/cert.pem
run keytool -importcert -noprompt -alias kafka -file /out/cert.pem -storetype PKCS12 -keystore /out/truststore.p12 -storepass:file /out/passphrase
rm -f "$DIR/cert.pem"
chmod 644 "$DIR/keystore.p12" "$DIR/truststore.p12"
echo "made $DIR (valid 30 days); export KAFKA_TLS_KEY_PASS=\$(cat $DIR/passphrase)"
