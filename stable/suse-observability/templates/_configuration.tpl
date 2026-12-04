{{/* Overrides of the configuration interfaces defined by bundled subcharts. */}}

{{/*
The platform owns the bundled RBAC agent's ConfigMap connection, evaluated in the
subchart's context. Use this installation's router and release name, ignoring the
subchart's url and clusterName settings. Explicit global url/clusterName.fromSecret
settings take precedence in the consuming templates.
*/}}
{{- define "kubernetes-rbac-agent.connection" -}}
url:
  value: {{ include "stackstate.rbacAgent.url" . | quote }}
clusterName:
  value: {{ .Release.Name | quote }}
{{- end -}}

{{/*
The platform owns backup connections; storage backends and external credentials
are configured through the platform's S3Proxy settings. These helpers are
evaluated in the respective subchart contexts.
*/}}
{{- define "victoria-metrics.backup.connection" -}}
endpoint: {{ printf "http://%s" (include "stackstate.s3proxy.endpoint" .) | quote }}
secretName: {{ include "stackstate.s3proxy.secretName" . | quote }}
{{- end -}}

{{- define "clickhouse.backup.connection" -}}
endpoint: {{ include "stackstate.s3proxy.endpoint" . | quote }}
secretName: {{ include "stackstate.s3proxy.secretName" . | quote }}
{{- end -}}

{{- define "stackstate.logArchive.collection" -}}
{{- $archive := (index .Values "opentelemetry-collector").logArchive -}}
{{- $reader := .Values.clickhouse.logArchiveReader -}}
{{- if and $reader.credentialsSecret $reader.roleArn }}{{ fail "set only one of clickhouse.logArchiveReader.credentialsSecret and roleArn" }}{{ end -}}
{{- with $archive -}}
{{- $endpoint := urlParse (default (printf "https://s3.%s.amazonaws.com" .region) .endpoint) -}}
{{- $host := $endpoint.host -}}
{{- $path := trimSuffix "/" $endpoint.path -}}
{{- if $path }}{{ fail "cold log queries require a root S3 endpoint without a path" }}{{ end -}}
{{- if and .endpoint (not .forcePathStyle) (not (regexMatch "^s3[.-]" $host)) }}{{ fail "set logArchive.forcePathStyle=true for cold queries on this S3-compatible endpoint" }}{{ end -}}
{{- if or .forcePathStyle (and (eq $endpoint.scheme "https") (contains "." .bucket)) -}}
  {{- $path = printf "%s/%s" $path .bucket -}}
{{- else -}}
  {{- $host = printf "%s.%s" .bucket $host -}}
{{- end -}}
{{- $url := printf "%s://%s%s/%s/" $endpoint.scheme $host $path .prefix | html -}}
<clickhouse>
  <s3>
    <log_archive_v1>
      <endpoint>{{ $url }}</endpoint>
      <region>{{ .region | html }}</region>
    </log_archive_v1>
  </s3>
  <named_collections>
    <log_archive_v1>
      <url overridable="false">{{ $url }}</url>
      {{- if $reader.credentialsSecret }}
      <access_key_id from_env="LOG_ARCHIVE_ACCESS_KEY_ID" overridable="false"/>
      <secret_access_key from_env="LOG_ARCHIVE_SECRET_ACCESS_KEY" hide_in_preprocessed="true" overridable="false"/>
      {{- else if $reader.roleArn }}
      <role_arn overridable="false">{{ $reader.roleArn | html }}</role_arn>
      {{- else }}
      <use_environment_credentials overridable="false">1</use_environment_credentials>
      {{- end }}
    </log_archive_v1>
  </named_collections>
</clickhouse>
{{- end -}}
{{- end -}}

{{/* Bundled anomaly detection always targets this installation's router. */}}
{{- define "anomaly-detection.stackstate.instance" -}}
{{- include "stackstate.router.endpoint" . -}}
{{- end -}}
