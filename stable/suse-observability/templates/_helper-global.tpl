{{/*
=============================================================================
SUSE Observability Global Configuration Helpers
These helpers process the global.suseObservability section for simplified configuration.
=============================================================================
*/}}

{{/*
Check if global.suseObservability mode is enabled.

Usage:
{{ if include "suse-observability.global.enabled" . }}
*/}}
{{- define "suse-observability.global.enabled" -}}
{{- include "suse-observability.sizing-profile.enabled" . -}}
{{- end -}}

{{/*
Get the effective license key.
Prefers global.suseObservability.license if enabled, falls back to stackstate.license.key.

Usage:
{{ include "suse-observability.global.license" . }}
*/}}
{{- define "suse-observability.global.license" -}}
{{- if and (include "suse-observability.global.enabled" .) .Values.global.suseObservability.license -}}
{{ .Values.global.suseObservability.license }}
{{- else if .Values.stackstate.license.key -}}
{{ .Values.stackstate.license.key }}
{{- end -}}
{{- end -}}

{{/*
Get the effective base URL.
Prefers global.suseObservability.baseUrl if enabled, falls back to stackstate.baseUrl.

Usage:
{{ include "suse-observability.global.baseUrl" . }}
*/}}
{{- define "suse-observability.global.baseUrl" -}}
{{- if and (include "suse-observability.global.enabled" .) .Values.global.suseObservability.baseUrl -}}
{{ .Values.global.suseObservability.baseUrl }}
{{- else if .Values.stackstate.baseUrl -}}
{{ .Values.stackstate.baseUrl }}
{{- end -}}
{{- end -}}

{{/*
Get the effective HBase deployment mode.
An explicit hbase.deployment.mode wins; otherwise the sizing profile decides (Mono for non-HA, Distributed for HA).

Usage:
{{ include "suse-observability.hbase.deploymentMode" . }}
*/}}
{{- define "suse-observability.hbase.deploymentMode" -}}
{{- .Values.hbase.deployment.mode | default (include "common.sizing.hbase.deployment.mode" . | trim) | default "Distributed" -}}
{{- end -}}

{{/*
Get the effective admin password.
Prefers global.suseObservability.adminPassword if enabled, falls back to stackstate.authentication.adminPassword.

Usage:
{{ include "suse-observability.global.adminPassword" . }}
*/}}
{{- define "suse-observability.global.adminPassword" -}}
{{- if and (include "suse-observability.global.enabled" .) .Values.global.suseObservability.adminPassword -}}
{{ .Values.global.suseObservability.adminPassword }}
{{- end -}}
{{- end -}}

{{/*
Get the effective admin password (bcrypt hash).
Only returns a value in global mode when adminPasswordBcrypt is set.

Usage:
{{ include "suse-observability.global.adminPasswordBcrypt" . }}
*/}}
{{- define "suse-observability.global.adminPasswordBcrypt" -}}
{{- if and (include "suse-observability.global.enabled" .) .Values.global.suseObservability.adminPasswordBcrypt -}}
{{ .Values.global.suseObservability.adminPasswordBcrypt }}
{{- end -}}
{{- end -}}

{{/*
Get the effective image registry.
Prefers global.imageRegistry if explicitly set.
When global mode is enabled and no explicit registry is set, defaults to registry.rancher.com.

Usage:
{{ include "suse-observability.global.imageRegistry" . }}
*/}}
{{- define "suse-observability.global.imageRegistry" -}}
{{- if .Values.global.imageRegistry -}}
{{ .Values.global.imageRegistry }}
{{- else if include "suse-observability.global.enabled" . -}}
registry.rancher.com
{{- end -}}
{{- end -}}

{{/*
Get the effective receiver API key.
Prefers global.suseObservability.receiverApiKey if enabled, falls back to:
  1. stackstate.apiKey.key (set by the retired suse-observability-values chart)
  2. global.receiverApiKey (deprecated)
  3. stackstate.receiver.apiKey

Usage:
{{ include "suse-observability.global.receiverApiKey" . }}
*/}}
{{- define "suse-observability.global.receiverApiKey" -}}
{{- if and (include "suse-observability.global.enabled" .) .Values.global.suseObservability.receiverApiKey -}}
{{ .Values.global.suseObservability.receiverApiKey }}
{{- else if .Values.stackstate.apiKey.key -}}
{{ .Values.stackstate.apiKey.key }}
{{- else if .Values.global.receiverApiKey -}}
{{ .Values.global.receiverApiKey }}
{{- else if .Values.stackstate.receiver.apiKey -}}
{{ .Values.stackstate.receiver.apiKey }}
{{- end -}}
{{- end -}}

{{/*
Check if pull secret should be created from global.suseObservability.

Usage:
{{ if include "suse-observability.global.hasPullSecret" . }}
*/}}
{{- define "suse-observability.global.hasPullSecret" -}}
{{- if and (include "suse-observability.global.enabled" .) .Values.global.suseObservability.pullSecret.username .Values.global.suseObservability.pullSecret.password -}}
true
{{- end -}}
{{- end -}}

{{/*
Get the effective server.split value based on sizing profile.
An explicit stackstate.features.server.split wins.
Otherwise, determine from profile: non-HA profiles (trial, 10-nonha, etc.) = false, HA profiles (150-ha, etc.) = true

Usage:
{{ include "suse-observability.global.serverSplit" . }}
*/}}
{{- define "suse-observability.global.serverSplit" -}}
{{- $explicit := dig "stackstate" "features" "server" "split" nil .Values.AsMap -}}
{{- if not (kindIs "invalid" $explicit) -}}
{{- $explicit -}}
{{- else -}}
{{- include "common.sizing.stackstate.server.split" . | trim | default "true" -}}
{{- end -}}
{{- end -}}

{{/*
Get the effective victoria-metrics-1.enabled value based on sizing profile.
When global sizing is enabled, use sizing profile logic.
Otherwise, use explicitly set victoria-metrics-1.enabled value.

Usage:
{{ include "suse-observability.global.victoriaMetrics1Enabled" . }}
*/}}
{{- define "suse-observability.global.victoriaMetrics1Enabled" -}}
{{- if include "suse-observability.global.enabled" . -}}
  {{- include "common.sizing.victoria-metrics-1.enabled" . -}}
{{- else if hasKey .Values "victoria-metrics-1" -}}
  {{- if hasKey (index .Values "victoria-metrics-1") "enabled" -}}
    {{- index .Values "victoria-metrics-1" "enabled" -}}
  {{- end -}}
{{- end -}}
{{- end -}}

{{/*
Get the effective receiver.split.enabled value based on sizing profile.
An explicit stackstate.components.receiver.split.enabled wins.
Otherwise, determine from profile: non-HA profiles = false, HA profiles = true

Usage:
{{ include "suse-observability.global.receiverSplitEnabled" . }}
*/}}
{{- define "suse-observability.global.receiverSplitEnabled" -}}
{{- $explicit := dig "stackstate" "components" "receiver" "split" "enabled" nil .Values.AsMap -}}
{{- if not (kindIs "invalid" $explicit) -}}
{{- $explicit -}}
{{- else -}}
{{- include "common.sizing.stackstate.receiver.split.enabled" . | trim | default "false" -}}
{{- end -}}
{{- end -}}

{{/*
Get the effective receiver.retention value based on sizing profile.
When global sizing is enabled, use sizing profile logic.
Otherwise, use explicitly set stackstate.components.receiver.retention value.

Usage:
{{ include "suse-observability.global.receiverRetention" . }}
*/}}
{{- define "suse-observability.global.receiverRetention" -}}
{{- if include "suse-observability.global.enabled" . -}}
  {{- $retention := include "common.sizing.stackstate.receiver.retention" . | trim -}}
  {{- if $retention -}}
    {{- $retention -}}
  {{- else -}}
    {{- .Values.stackstate.components.receiver.retention -}}
  {{- end -}}
{{- else -}}
  {{- .Values.stackstate.components.receiver.retention -}}
{{- end -}}
{{- end -}}

{{/*
Validate required fields when global.suseObservability mode is enabled.
Call this early in the chart rendering to fail fast.

Usage:
{{ include "suse-observability.global.validate" . }}
*/}}
{{- define "suse-observability.global.validate" -}}
{{- /* Validate global.suseObservability configuration when auto-detected */ -}}
{{- if include "suse-observability.global.enabled" . -}}
  {{- if not .Values.stackstate.license.fromExternalSecret -}}
  {{- $license := .Values.global.suseObservability.license | required "global.suseObservability.license is required when using global.suseObservability configuration (unless stackstate.license.fromExternalSecret is set)" -}}
  {{- end -}}
  {{- $baseUrl := .Values.global.suseObservability.baseUrl | required "global.suseObservability.baseUrl is required when using global.suseObservability configuration" -}}
  {{- include "stackstate.values.validateUrl" (dict "value" $baseUrl "errorMessage" "Please provide your SUSE Observability base URL in 'global.suseObservability.baseUrl'") -}}

  {{- /* Validate sizing profile using library chart validation */ -}}
  {{- include "common.sizing.profiles.validate" . -}}
{{- end -}}
{{- end -}}

{{/*
Resolve the affinity of an application workload. Per field (nodeAffinity, podAffinity,
podAntiAffinity) the first set layer wins: typeAffinity, componentAffinity, allAffinity,
then global.suseObservability.affinity. An explicit empty map clears the field.

Usage:
{{ include "suse-observability.global.affinity" (dict "componentAffinity" .Values.stackstate.components.api.affinity "allAffinity" .Values.stackstate.components.all.affinity "context" .) }}
*/}}
{{- define "suse-observability.global.affinity" -}}
{{- $generated := include "common.scheduling.globalAffinity" (dict "context" .context "application" true) | fromYaml -}}
{{- include "common.scheduling.affinity" (dict "layers" (list .typeAffinity .componentAffinity .allAffinity) "generated" $generated) -}}
{{- end -}}

{{/*
Resolve the tolerations of a workload: the first layer that is a list wins, falling back to
global.suseObservability.tolerations. An explicit empty list clears the value.

Usage:
{{ include "suse-observability.tolerations" (dict "layers" (list .Values.stackstate.components.api.tolerations .Values.stackstate.components.all.tolerations) "context" .) }}
*/}}
{{- define "suse-observability.tolerations" -}}
{{- include "common.scheduling.tolerations" . -}}
{{- end -}}

{{/*
Get the effective Kafka replicaCount.
Prefers sizing template if global.suseObservability is enabled, falls back to values.yaml.

Usage:
{{ include "suse-observability.global.kafkaReplicaCount" . }}
*/}}
{{- define "suse-observability.global.kafkaReplicaCount" -}}
{{- if include "suse-observability.global.enabled" . -}}
  {{- $replicas := include "common.sizing.kafka.replicaCount" . | trim -}}
  {{- if $replicas -}}
    {{- $replicas -}}
  {{- else -}}
    {{- .Values.kafka.replicaCount -}}
  {{- end -}}
{{- else -}}
  {{- .Values.kafka.replicaCount -}}
{{- end -}}
{{- end -}}

{{/*
Get the effective sync tmpToPVC volumeSize: an explicit value wins, then the sizing profile, then 2Gi.

Usage:
{{ include "suse-observability.global.syncTmpToPVCVolumeSize" . }}
*/}}
{{- define "suse-observability.global.syncTmpToPVCVolumeSize" -}}
{{- dig "volumeSize" "" (.Values.stackstate.components.sync.tmpToPVC | default dict) | default (include "common.sizing.stackstate.sync.tmpToPVC.volumeSize" . | trim) | default "2Gi" -}}
{{- end -}}

{{/*
=============================================================================
INFRASTRUCTURE AFFINITY HELPERS
These helpers provide affinity configuration for infrastructure components
(kafka, clickhouse, zookeeper, elasticsearch, hbase, victoria-metrics).
=============================================================================
*/}}

{{/*
Get the global nodeAffinity configuration for infrastructure components.
Returns the nodeAffinity from global.suseObservability.affinity.nodeAffinity if configured.

Usage:
{{ include "suse-observability.global.infra.nodeAffinity" . }}
*/}}
{{- define "suse-observability.global.infra.nodeAffinity" -}}
{{- if include "suse-observability.global.enabled" . -}}
  {{- if and .Values.global.suseObservability.affinity .Values.global.suseObservability.affinity.nodeAffinity -}}
{{- toYaml .Values.global.suseObservability.affinity.nodeAffinity -}}
  {{- end -}}
{{- end -}}
{{- end -}}

{{/*
Get the podAntiAffinity topologyKey for infrastructure components.
Returns the custom topologyKey from global.suseObservability.affinity.podAntiAffinity.topologyKey
or defaults to "kubernetes.io/hostname".

Usage:
{{ include "suse-observability.global.infra.podAntiAffinity.topologyKey" . }}
*/}}
{{- define "suse-observability.global.infra.podAntiAffinity.topologyKey" -}}
{{- $default := "kubernetes.io/hostname" -}}
{{- if include "suse-observability.global.enabled" . -}}
  {{- if and .Values.global.suseObservability.affinity .Values.global.suseObservability.affinity.podAntiAffinity .Values.global.suseObservability.affinity.podAntiAffinity.topologyKey -}}
{{- .Values.global.suseObservability.affinity.podAntiAffinity.topologyKey -}}
  {{- else -}}
{{- $default -}}
  {{- end -}}
{{- else -}}
{{- $default -}}
{{- end -}}
{{- end -}}

{{/*
Check if hard (required) pod anti-affinity should be used for infrastructure components.
Returns "true" if requiredDuringSchedulingIgnoredDuringExecution is enabled (default),
"false" if soft anti-affinity should be used.

Usage:
{{ if eq (include "suse-observability.global.infra.podAntiAffinity.required" .) "true" }}
*/}}
{{- define "suse-observability.global.infra.podAntiAffinity.required" -}}
{{- $default := true -}}
{{- if include "suse-observability.global.enabled" . -}}
  {{- if and .Values.global.suseObservability.affinity .Values.global.suseObservability.affinity.podAntiAffinity -}}
    {{- if hasKey .Values.global.suseObservability.affinity.podAntiAffinity "requiredDuringSchedulingIgnoredDuringExecution" -}}
      {{- if .Values.global.suseObservability.affinity.podAntiAffinity.requiredDuringSchedulingIgnoredDuringExecution -}}
true
      {{- else -}}
false
      {{- end -}}
    {{- else -}}
{{- $default -}}
    {{- end -}}
  {{- else -}}
{{- $default -}}
  {{- end -}}
{{- else -}}
{{- $default -}}
{{- end -}}
{{- end -}}
