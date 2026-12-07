# suse-observability-values

Deprecated and no longer supported. Use global.suseObservability.sizing.profile in the suse-observability chart.

Current chart version is `2.0.0`

## No longer supported

This chart is no longer supported. Rendering it fails with a migration message.

Configure the `suse-observability` chart directly with `global.suseObservability`, including `global.suseObservability.sizing.profile`. Follow the [migration guide](https://documentation.suse.com/cloudnative/suse-observability/latest/en/setup/upgrade-stackstate/migrate-to-global-mode.html) and carry over the license, base URL, admin password and receiver API key from your previously generated values.
