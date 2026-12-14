{{/*
Elasticsearch Sizing Integration
This file provides wrappers for sizing-based configuration overrides.
*/}}

{{/*
Get Elasticsearch esJavaOpts, derived from the evaluated resources unless set explicitly.
Explicit options keep es.allow_insecure_settings, which backup-init needs to register the snapshot repository.
Usage: {{ include "elasticsearch.esJavaOpts" (dict "resources" $evaluatedResources "context" .) }}
*/}}
{{- define "elasticsearch.esJavaOpts" -}}
{{- if .context.Values.esJavaOpts -}}
{{- $opts := .context.Values.esJavaOpts | toString -}}
{{- if contains "es.allow_insecure_settings" $opts -}}
{{- $opts -}}
{{- else -}}
{{- printf "%s -Des.allow_insecure_settings=true" $opts -}}
{{- end -}}
{{- else -}}
{{- include "common.sizing.elasticsearch.esJavaOpts" . -}}
{{- end -}}
{{- end -}}
