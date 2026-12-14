#!/usr/bin/env bash
# Creates the AI task token key Secret when it does not exist. An existing Secret is never changed,
# so the keys stay stable across upgrades and the Secret survives uninstall.
set -euo pipefail

: "${SECRET_NAME:?SECRET_NAME must be set}"
: "${NAMESPACE:?NAMESPACE must be set}"

workdir=$(mktemp -d)
trap 'rm -rf "$workdir"' EXIT
umask 077

repair="Repair the Secret, or delete it so that the next helm upgrade creates new keys, then restart the server or api and ai-assistant pods. See https://documentation.suse.com/cloudnative/suse-observability/latest/en/advanced/ai-assistant-signing-keys.html#ai-assistant-replace-keys"

# The Secret holds the private key: keep it in a variable and never print it.
# A missing Secret gives empty output; any other kubectl error fails the script through set -e.
secret=$(kubectl get secret "$SECRET_NAME" -n "$NAMESPACE" --ignore-not-found -o json)
if [[ -n "$secret" ]]; then
  echo "Secret $SECRET_NAME exists, verifying its keys"
  for key in private-key.pem jwks.json active-kid; do
    if ! jq -e --arg key "$key" '(.data[$key] // "") | length > 0' <<<"$secret" >/dev/null 2>&1; then
      echo "Secret $SECRET_NAME does not contain key $key or it is empty. $repair" >&2
      exit 1
    fi
  done
  if ! jq -e '(.data["active-kid"] | @base64d) as $kid | .data["jwks.json"] | @base64d | fromjson | any(.keys[]? | objects | .kid; . == $kid)' \
    <<<"$secret" >/dev/null 2>&1; then
    echo "Secret $SECRET_NAME: active-kid is not the kid of a key in jwks.json, or jwks.json is not valid JSON. $repair" >&2
    exit 1
  fi
  if ! jq -e '.data["jwks.json"] | @base64d | fromjson | .keys | arrays | all(objects and .kty == "EC" and .crv == "P-384" and .alg == "ES384")' \
    <<<"$secret" >/dev/null 2>&1; then
    echo "Secret $SECRET_NAME: jwks.json has a key that is not an EC P-384 key with alg ES384. $repair" >&2
    exit 1
  fi
  exit 0
fi

b64url() {
  base64 -w0 | tr '+/' '-_' | tr -d '='
}

openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-384 -out "$workdir/private-key.pem"
# The DER SubjectPublicKeyInfo of a P-384 key ends with the 96 bytes X || Y of the uncompressed point.
openssl pkey -in "$workdir/private-key.pem" -pubout -outform DER > "$workdir/public.der"
size=$(stat -c %s "$workdir/public.der")
if [[ "$size" -ne 120 ]]; then
  echo "Unexpected public key size: $size bytes" >&2
  exit 1
fi
x=$(tail -c 96 "$workdir/public.der" | head -c 48 | b64url)
y=$(tail -c 48 "$workdir/public.der" | b64url)
# RFC 7638 JWK thumbprint: SHA-256 over the required members in lexicographic order, no whitespace.
kid=$(printf '{"crv":"P-384","kty":"EC","x":"%s","y":"%s"}' "$x" "$y" | openssl dgst -sha256 -binary | b64url)

jq -cn --arg x "$x" --arg y "$y" --arg kid "$kid" \
  '{keys: [{kty: "EC", crv: "P-384", x: $x, y: $y, kid: $kid, alg: "ES384", use: "sig"}]}' > "$workdir/jwks.json"
printf '%s' "$kid" > "$workdir/active-kid"

# No app.kubernetes.io/instance label: Argo CD label tracking would then prune the Secret.
kubectl create secret generic "$SECRET_NAME" -n "$NAMESPACE" --dry-run=client -o json \
  --from-file=private-key.pem="$workdir/private-key.pem" \
  --from-file=jwks.json="$workdir/jwks.json" \
  --from-file=active-kid="$workdir/active-kid" \
  | jq '.metadata.labels = {"app.kubernetes.io/component": "ai-task-token", "app.kubernetes.io/part-of": "suse-observability"}' \
  > "$workdir/secret.json"

if ! output=$(kubectl create -f "$workdir/secret.json" 2>&1); then
  if [[ "$output" == *AlreadyExists* ]]; then
    echo "Secret $SECRET_NAME was created by another run"
    exit 0
  fi
  echo "$output" >&2
  exit 1
fi
echo "Created Secret $SECRET_NAME with key id $kid"
