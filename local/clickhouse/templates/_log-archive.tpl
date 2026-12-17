{{- define "clickhouse.logArchiveReaderMode" -}}
{{- if and (.global.features).experimentalOtelLogs (.global.features).experimentalOtelLogArchive (.global.logArchive).enabled -}}
{{- $reader := .logArchiveReader -}}
{{- if $reader.fromExternalSecret -}}secret
{{- else if $reader.roleArn -}}role
{{- else if eq $reader.useEnvironmentCredentials true -}}pod
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "clickhouse.logArchive.collection" -}}
{{- $mode := include "clickhouse.logArchiveReaderMode" .Values -}}
{{- if $mode -}}
{{- with .Values.global.logArchive -}}
{{- $endpoint := urlParse (default (printf "https://s3.%s.amazonaws.com" .region) .endpoint) -}}
{{- $host := $endpoint.host -}}
{{- $path := trimSuffix "/" $endpoint.path -}}
{{- if $path }}{{ fail "log archive queries require a root S3 endpoint without a path" }}{{ end -}}
{{- if or .endpoint (contains "." .bucket) -}}
  {{- $path = printf "/%s" .bucket -}}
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
      {{- if eq $mode "secret" }}
      <access_key_id from_env="LOG_ARCHIVE_ACCESS_KEY_ID" overridable="false"/>
      <secret_access_key from_env="LOG_ARCHIVE_SECRET_ACCESS_KEY" hide_in_preprocessed="true" overridable="false"/>
      {{- else if eq $mode "role" }}
      <role_arn overridable="false">{{ $.Values.logArchiveReader.roleArn | html }}</role_arn>
      {{- else }}
      <use_environment_credentials overridable="false">1</use_environment_credentials>
      {{- end }}
    </log_archive_v1>
  </named_collections>
</clickhouse>
{{- end -}}
{{- end -}}
{{- end -}}
