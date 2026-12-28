#!/bin/bash

# Pushes the chart at <chart_dir> to chartmuseum, skipping when its Chart.yaml version
# is already published so the publish workflow can be re-run after a partial failure.
# Expects CHARTMUSEUM_URL, CHARTMUSEUM_USERNAME and CHARTMUSEUM_PASSWORD.

set -euo pipefail

dir="$( cd "$( dirname "${BASH_SOURCE[0]}" )" >/dev/null 2>&1 && pwd )"
# shellcheck disable=SC1091
source "$dir/util.sh"

chart_dir=${1:?"Usage: $0 <chart_dir>"}
chart_name=$(yq -r '.name' "$chart_dir/Chart.yaml")
version=$(yq -r '.version' "$chart_dir/Chart.yaml")

if INDEX_USERNAME="$CHARTMUSEUM_USERNAME" INDEX_PASSWORD="$CHARTMUSEUM_PASSWORD" \
    chart_version_published "$CHARTMUSEUM_URL" "$chart_name" "$version"; then
  echo "${chart_name} ${version} is already published to chartmuseum, skipping push"
  exit 0
fi

helm cm-push \
  --username "$CHARTMUSEUM_USERNAME" \
  --password "$CHARTMUSEUM_PASSWORD" \
  "$chart_dir" "$CHARTMUSEUM_URL"
