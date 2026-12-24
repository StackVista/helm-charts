#!/usr/bin/env bash
# Usage: open_updatecli_pr.sh <source-branch> <target-branch> <title>
# Opens or reuses a PR for the branch pair. Requires curl, jq, and GH_TOKEN
# from the publisher App with Pull requests write access.
# GITHUB_REPOSITORY defaults to StackVista/helm-charts-internal.
#
# Optional auto-merge for master requires the Required chart CI rule and:
#   AUTOMERGE_TOKEN  Separate approval App token with Contents and Pull requests write.
#   AUTOMERGE_BOT    Approval App login, including [bot].
#   HEAD_SHA         Signed PR head created by Updatecli.
#   GITHUB_OUTPUT    Receives auto_merge_pr=<number> for the approval job.
set -euo pipefail

source_branch="${1:?source branch required}"
target_branch="${2:?target branch required}"
title="${3:?PR title required}"

repo="${GITHUB_REPOSITORY:-StackVista/helm-charts-internal}"
owner="${repo%%/*}"
api="https://api.github.com/repos/${repo}/pulls"

gh_headers=(
  -H @-
  -H "Accept: application/vnd.github+json"
  -H "X-GitHub-Api-Version: 2022-11-28"
)

automerge_request() {
  curl -fsS "${gh_headers[@]}" "$@" <<< "Authorization: Bearer ${AUTOMERGE_TOKEN}"
}

enable_auto_merge() {
  if [ "$target_branch" != "master" ] || [ -z "${AUTOMERGE_TOKEN:-}" ]; then
    return
  fi

  local number sha api_repo
  number=$(jq -er '.number | numbers' <<< "$1")
  sha="${HEAD_SHA:?signed PR head required}"
  api_repo="${api%/pulls}"
  local rules pr commit enabled_by mutation result
  rules=$(automerge_request "$api_repo/rules/branches/master")
  if ! jq -e 'any(.[]; .type == "required_status_checks" and
      any(.parameters.required_status_checks[]?;
        .context == "Required chart CI" and .integration_id == 15368))' <<< "$rules" >/dev/null; then
    echo "::notice::Enable the Required chart CI ruleset to use automatic merging."
    return
  fi

  pr=$(automerge_request "$api/$number")
  if ! jq -e --arg repo "$repo" --arg branch "$source_branch" --arg sha "$sha" '
      .state == "open" and .draft == false and .base.ref == "master" and .user.id == 288873545 and
      .head.repo.full_name == $repo and .head.ref == $branch and .head.sha == $sha and .commits == 1
    ' <<< "$pr" >/dev/null; then
    echo "::notice::The image PR no longer matches the signed commit from this run."
    return
  fi

  commit=$(automerge_request "$api_repo/commits/$sha")
  if ! jq -e '
      [
        "stable/suse-observability/values.yaml",
        "stable/suse-observability/README.md",
        "stable/suse-observability-agent/values.yaml",
        "stable/suse-observability-agent/README.md",
        "stable/suse-observability-agent/Chart.yaml",
        "stable/suse-observability-agent/files/crds/collectiondeclarations.observability.suse.com.yaml"
      ] as $allowed |
      .author.id == 288873545 and .committer.login == "web-flow" and .commit.verification.verified == true and
      (.files | length > 0 and all(.[]; .filename as $file | .status == "modified" and ($allowed | index($file) != null)))
    ' <<< "$commit" >/dev/null; then
    echo "::notice::Review this image upgrade manually."
    return
  fi

  enabled_by=$(jq -r '.auto_merge.enabled_by.login // empty' <<< "$pr")
  if [ -z "$enabled_by" ]; then
    mutation=$(jq -n --arg id "$(jq -er '.node_id' <<< "$pr")" --arg sha "$sha" '{
      query: "mutation($id: ID!, $sha: GitObjectID!) {
        enablePullRequestAutoMerge(input: {pullRequestId: $id, expectedHeadOid: $sha, mergeMethod: MERGE}) {
          pullRequest { number }
        }
      }",
      variables: {id: $id, sha: $sha}
    }')
    result=$(automerge_request -H 'Content-Type: application/json' \
      --data "$mutation" https://api.github.com/graphql)
    if ! jq -e --argjson number "$number" '(.errors | length) == 0 and
        .data.enablePullRequestAutoMerge.pullRequest.number == $number' <<< "$result" >/dev/null; then
      echo "ERROR: failed to enable auto-merge for PR #${number}: $(jq -c '.errors // []' <<< "$result")" >&2
      return 1
    fi
  elif [ "$enabled_by" != "${AUTOMERGE_BOT:?auto-merge App bot required}" ]; then
    echo "::notice::Auto-merge was enabled by a different actor. Review this image upgrade manually."
    return
  fi

  printf 'auto_merge_pr=%s\n' "$number" >> "${GITHUB_OUTPUT:?workflow output path required}"
}

# Idempotency check. `head` must be qualified as `owner:branch` for cross-repo
# safety; for same-repo PRs the qualified form still works.
existing=$(curl -fsS -G "${gh_headers[@]}" \
  --data-urlencode "state=open" \
  --data-urlencode "head=${owner}:${source_branch}" \
  --data-urlencode "base=${target_branch}" \
  "$api" <<< "Authorization: Bearer ${GH_TOKEN}" \
  | jq -c '.[0] // empty')

if [ -n "$existing" ]; then
  url=$(jq -r '.html_url' <<< "$existing")
  echo "PR already exists for ${source_branch} -> ${target_branch}: ${url}"
  enable_auto_merge "$existing"
  exit 0
fi

payload=$(jq -n \
  --arg title  "$title" \
  --arg head   "$source_branch" \
  --arg base   "$target_branch" \
  --arg body   "Automated PR opened by updatecli." \
  '{title: $title, head: $head, base: $base, body: $body}')

response=$(curl -sS -w "\n%{http_code}" -X POST "${gh_headers[@]}" \
  -H "Content-Type: application/json" \
  --data "$payload" \
  "$api" <<< "Authorization: Bearer ${GH_TOKEN}")

http_code=$(printf '%s\n' "$response" | tail -n1)
body=$(printf '%s\n' "$response" | sed '$d')

if [ "$http_code" = "201" ]; then
  url=$(echo "$body" | jq -r '.html_url')
  echo "Created PR: ${url}"
  enable_auto_merge "$body"
else
  echo "ERROR: failed to create PR (HTTP ${http_code}): ${body}" >&2
  exit 1
fi
