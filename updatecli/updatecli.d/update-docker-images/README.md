# Docker Image Update Pipeline

Single pipeline so updatecli owns one checkout while updating all image tags. Each target uses its own `sourceid`; there is no artificial target-to-target dependency chain.

After quoted-tag normalization, the agent chart target compares values, chart
metadata and CRDs with the configured target branch, ignoring its own previous
version bump. Any input change produces exactly one patch above the target
branch's chart version, even when Updatecli reuses an existing working branch.
With no input changes, the base version is retained and any stale bump is removed.
README generation still runs through helm-docs.

Run the resolver and chart-version regression tests from the repository root:

```bash
go test ./updatecli/updatecli.d/update-docker-images/...
```

The chart-version tests use Git, Python 3 and helm-docs in disposable repositories;
they execute the manifest's normalization and version targets without registry
lookups, remote pushes or workflow dispatches.
