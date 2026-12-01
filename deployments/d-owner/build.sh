#!/bin/sh
# Builds the D_owner site for one security domain and prints a SHA-256
# manifest. The output is byte-for-byte reproducible: anyone can rebuild it
# from the repository and compare the manifest with what is served.
#   deployments/d-owner/build.sh metapus-security.example out/
set -eu
domain=$1
out=$2
case "$domain" in *[!a-z0-9.-]*|"") echo "domain must be a lowercase DNS name" >&2; exit 2;; esac
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$out/site"
for f in "$here"/site/*.html "$here"/site/*.js "$here"/site/*.css; do
  case "$f" in *.test.mjs) continue;; esac
  sed "s/__RP_ID__/$domain/g" "$f" > "$out/site/$(basename "$f")"
done
sed "s/__RP_ID__/$domain/g" "$here/nginx.conf" > "$out/nginx.conf"
(cd "$out" && find . -type f | LC_ALL=C sort | xargs shasum -a 256)
