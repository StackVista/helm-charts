#!/usr/bin/env bash
set -o pipefail

# shellcheck disable=SC2034
GREEN='\033[0;32m'
RED='\033[0;31m'
NO_COLOR='\033[0m'

dir="$( cd "$( dirname "${BASH_SOURCE[0]}" )" >/dev/null 2>&1 && pwd )"

function usage() {
  cat <<EOF >&2
Get the list of Docker images used by the SUSE Observability chart

Usage:
  $0 [-f suse-observability-X.Y.Z.tgz]

Arguments:
    -f : TGZ archive with the SUSE Observability chart (optional)
    -h : Show this help text
EOF
}

helm_chart_archive=$(realpath "$dir/..")

# Parse options
while getopts ":f:h" opt; do
  case ${opt} in
    f)
      helm_chart_archive=${OPTARG}

      # Check if the archive exists
      if [ ! -f "${helm_chart_archive}" ]; then
        echo -e "${RED}Helm chart archive not found${NO_COLOR}: ${helm_chart_archive}" >&2
        exit 1
      fi
      ;;
    h)
      usage
      exit 0
      ;;
    :)
      echo -e "${RED}Option -${OPTARG} requires an argument.${NO_COLOR}" >&2
      usage
      exit 1
      ;;
    *)
      echo -e "${RED}Unimplemented option: -${OPTARG}${NO_COLOR}" >&2
      usage
      exit 1
      ;;
  esac
done

helm_release=release

images=()
function listImages() {
  tmp_file=$(mktemp)
  chart_values=$(helm show values "$helm_chart_archive")
  # Global mode defaults some images to another registry; list the chart's own registry instead.
  registry=$(sed -n 's/^  imageRegistry: *"\{0,1\}\([^"]*\)"\{0,1\} *$/\1/p' <<< "$chart_values" | head -n 1)
  # Charts released before global mode need the stackstate.* keys; newer charts reject them.
  legacy_values=""
  if ! grep -q '^  suseObservability:' <<< "$chart_values"; then
    legacy_values="stackstate.baseUrl=http://dummy.stackstate.io,stackstate.authentication.adminPassword=dummy,stackstate.license.key=dummy,"
  fi
  helm_values_base="global.imageRegistry=${registry:-quay.io},stackstate.components.replicationChecker.enabled=true,ai.assistant.enabled=true,anomaly-detection.enabled=true,global.backup.enabled=true,backup.storage.backend.pvc.enabled=true,s3proxy.credentials.accessKey=ABCDEFGH,s3proxy.credentials.secretKey=ABCDEFGHABCDEFGH,global.suseObservability.baseUrl=http://dummy.stackstate.io,stackstate.admin.authentication.password=dummy,global.suseObservability.adminPassword=dummy,global.suseObservability.license=dummy,${legacy_values}global.receiverApiKey=dummy,stackstate.k8sAuthorization.enabled=true"
  # hbase in Distributed mode
  helm_values="$helm_values_base,global.suseObservability.sizing.profile=150-ha"
  helm template "$helm_release" "$helm_chart_archive" --set "$helm_values" | grep image: | sed -E 's/^.*image: ['\''"]?([^'\''"]*)['\''"]?.*$/\1/' > "$tmp_file"
  while IFS='' read -r line; do images+=("$line"); done < "$tmp_file"

  # hbase in Mono mode
  helm_values="$helm_values_base,global.suseObservability.sizing.profile=10-nonha,hbase.deployment.mode=Mono"
  helm template "$helm_release" "$helm_chart_archive" --set "$helm_values" | grep image: | sed -E 's/^.*image: ['\''"]?([^'\''"]*)['\''"]?.*$/\1/' > "$tmp_file"
  while IFS='' read -r line; do images+=("$line"); done < "$tmp_file"

  # Remove duplicates
  IFS=" " read -r -a images <<< "$(echo "${images[@]}" | tr ' ' '\n' | sort -u | tr '\n' ' ')"
  rm -f "$tmp_file"
}

listImages
for image in "${images[@]}"
do
  echo "$image"
done
