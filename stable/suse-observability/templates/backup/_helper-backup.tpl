{{- /*
  Backup naming constants — internal conventions, not user-configurable.
*/ -}}
{{- define "stackstate.backup.elasticsearch.indices" -}}sts*{{- end -}}
{{- define "stackstate.backup.elasticsearch.snapshotRepositoryName" -}}sts-backup{{- end -}}
{{- define "stackstate.backup.elasticsearch.snapshotPolicyName" -}}auto-sts-backup{{- end -}}
{{- define "stackstate.backup.elasticsearch.snapshotNameTemplate" -}}<sts-backup-{now{yyyyMMdd-HHmm}}>{{- end -}}
{{- define "stackstate.backup.stackGraph.backupNameTemplate" -}}sts-backup-$(date +%Y%m%d-%H%M).graph{{- end -}}
{{- define "stackstate.backup.stackGraph.backupNameParseRegexp" -}}sts-backup-([0-9]*-[0-9]*).graph{{- end -}}
{{- define "stackstate.backup.stackGraph.backupDatetimeParseFormat" -}}%Y%m%d-%H%M{{- end -}}
{{- define "stackstate.backup.configuration.backupNameTemplate" -}}sts-backup-$(date +%Y%m%d-%H%M).sty{{- end -}}
{{- define "stackstate.backup.configuration.backupNameParseRegexp" -}}sts-backup-([0-9]*-[0-9]*).sty{{- end -}}
{{- define "stackstate.backup.configuration.backupDatetimeParseFormat" -}}%Y%m%d-%H%M{{- end -}}

{{- /*
  Adding a trailing slash to a value if it is not empty.
*/ -}}
{{- define "ensureTrailingSlashIfNotEmpty" -}}
  {{- if . -}}
    {{- printf "%s/" (. | trimSuffix "/") -}}
  {{- else -}}
    {{- "" -}}
  {{- end -}}
{{- end -}}

{{- /*
  Removing trailing slashes if any from the string.
*/ -}}
{{- define "trimTrailingSlashes" -}}
{{- . | trimSuffix "/" -}}
{{- end -}}

{{- /*
  Stackpacks backup directory, this is used as a sub-directory inside the stackgraph and settings backup buckets.
*/ -}}
{{- define "stackstate.stackpacks.backup.dir" -}}
stackpacks/
{{- end -}}

{{- /*
  Per-component backup effective-enabled helpers. Each returns "true" when the
  component's backup should render, otherwise an empty string.

  Settings/configuration backup is independent of global.backup.enabled: it writes a
  local snapshot via s3proxy and only uploads remotely when global.backup.enabled is
  set (that remote gate lives at runtime in BACKUP_CONFIGURATION_UPLOAD_REMOTE).

  All other components are remote-only and gate on global.backup.enabled AND their own flag.
*/ -}}
{{- define "stackstate.backup.stackGraph.enabled" -}}
{{- if and .Values.global.backup.enabled .Values.backup.stackGraph.enabled -}}true{{- end -}}
{{- end -}}
{{- define "stackstate.backup.elasticsearch.enabled" -}}
{{- if and .Values.global.backup.enabled .Values.backup.elasticsearch.enabled -}}true{{- end -}}
{{- end -}}
{{- define "stackstate.backup.configuration.enabled" -}}
{{- if .Values.backup.configuration.enabled -}}true{{- end -}}
{{- end -}}
{{- define "stackstate.backup.clickhouse.enabled" -}}
{{- if and .Values.global.backup.enabled .Values.clickhouse.backup.enabled -}}true{{- end -}}
{{- end -}}
{{- define "stackstate.backup.vm0.enabled" -}}
{{- if and .Values.global.backup.enabled (index .Values "victoria-metrics-0" "backup" "enabled") -}}true{{- end -}}
{{- end -}}
{{- define "stackstate.backup.vm1.enabled" -}}
{{- $vm1Enabled := eq (include "victoria-metrics-1.effectivelyEnabled" .) "true" -}}
{{- if and .Values.global.backup.enabled $vm1Enabled (index .Values "victoria-metrics-1" "backup" "enabled") -}}true{{- end -}}
{{- end -}}
{{- /*
  s3proxy renders if and only if at least one backup component is enabled.
*/ -}}
{{- define "stackstate.backup.anyEnabled" -}}
{{- if or
    (eq (include "stackstate.backup.configuration.enabled" .) "true")
    (eq (include "stackstate.backup.stackGraph.enabled" .) "true")
    (eq (include "stackstate.backup.elasticsearch.enabled" .) "true")
    (eq (include "stackstate.backup.clickhouse.enabled" .) "true")
    (eq (include "stackstate.backup.vm0.enabled" .) "true")
    (eq (include "stackstate.backup.vm1.enabled" .) "true")
-}}true{{- end -}}
{{- end -}}

{{- define "stackstate.backup.envvars" -}}
- name: BACKUP_STACKPACKS_SERVICE_URL
  value: http://{{ include "stackstate.backup.stackpacks.service.fullname" . }}:7090
- name: BACKUP_ELASTICSEARCH_BUCKET_NAME
  value: {{ .Values.backup.elasticsearch.bucketName | quote }}
- name: BACKUP_ELASTICSEARCH_S3_PREFIX
  value: {{ include "trimTrailingSlashes" .Values.backup.elasticsearch.s3Prefix | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_ENABLED
  value: {{ .Values.backup.elasticsearch.enabled | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_SCHEDULED
  value: {{ .Values.backup.elasticsearch.scheduled.schedule | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_INDICES
  value: {{ include "stackstate.backup.elasticsearch.indices" . | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_SNAPSHOT_REPOSITORY_NAME
  value: {{ include "stackstate.backup.elasticsearch.snapshotRepositoryName" . | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_SNAPSHOT_POLICY_NAME
  value: {{ include "stackstate.backup.elasticsearch.snapshotPolicyName" . | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_SNAPSHOT_NAME_TEMPLATE
  value: {{ include "stackstate.backup.elasticsearch.snapshotNameTemplate" . | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_SNAPSHOT_RETENTION_EXPIRE_AFTER
  value: {{ .Values.backup.elasticsearch.scheduled.snapshotRetentionExpireAfter | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_SNAPSHOT_RETENTION_MIN_COUNT
  value: {{ .Values.backup.elasticsearch.scheduled.snapshotRetentionMinCount | quote }}
- name: BACKUP_ELASTICSEARCH_SCHEDULED_SNAPSHOT_RETENTION_MAX_COUNT
  value: {{ .Values.backup.elasticsearch.scheduled.snapshotRetentionMaxCount | quote }}
- name: BACKUP_STACKGRAPH_BUCKET_NAME
  value: {{ .Values.backup.stackGraph.bucketName | quote }}
- name: BACKUP_STACKGRAPH_S3_PREFIX
  value: {{ include "ensureTrailingSlashIfNotEmpty" .Values.backup.stackGraph.s3Prefix }}
- name: BACKUP_STACKGRAPH_SCHEDULED_BACKUP_NAME_TEMPLATE
  value: {{ include "stackstate.backup.stackGraph.backupNameTemplate" . | quote }}
- name: BACKUP_STACKGRAPH_SCHEDULED_BACKUP_NAME_PARSE_REGEXP
  value: {{ include "stackstate.backup.stackGraph.backupNameParseRegexp" . | quote }}
- name: BACKUP_STACKGRAPH_SCHEDULED_BACKUP_DATETIME_PARSE_FORMAT
  value: {{ include "stackstate.backup.stackGraph.backupDatetimeParseFormat" . | quote }}
- name: BACKUP_STACKGRAPH_SCHEDULED_BACKUP_RETENTION_TIME_DELTA
  value: {{ .Values.backup.stackGraph.scheduled.backupRetentionTimeDelta | quote }}
- name: BACKUP_CONFIGURATION_UPLOAD_REMOTE
  value: {{ .Values.global.backup.enabled | toString | lower | quote }}
- name: BACKUP_CONFIGURATION_BUCKET_NAME
  value: {{ .Values.backup.configuration.bucketName | quote }}
- name: BACKUP_CONFIGURATION_S3_PREFIX
  value: {{ include "ensureTrailingSlashIfNotEmpty" .Values.backup.configuration.s3Prefix }}
- name: BACKUP_CONFIGURATION_SCHEDULED_ENABLED
  value: {{ .Values.backup.configuration.enabled | quote }}
- name: BACKUP_CONFIGURATION_SCHEDULED_BACKUP_NAME_TEMPLATE
  value: {{ include "stackstate.backup.configuration.backupNameTemplate" . | quote }}
- name: BACKUP_CONFIGURATION_SCHEDULED_BACKUP_NAME_PARSE_REGEXP
  value: {{ include "stackstate.backup.configuration.backupNameParseRegexp" . | quote }}
- name: BACKUP_CONFIGURATION_SCHEDULED_BACKUP_DATETIME_PARSE_FORMAT
  value: {{ include "stackstate.backup.configuration.backupDatetimeParseFormat" . | quote }}
- name: BACKUP_CONFIGURATION_SCHEDULED_BACKUP_RETENTION_TIME_DELTA
  value: {{ .Values.backup.configuration.scheduled.backupRetentionTimeDelta | quote }}
- name: BACKUP_CONFIGURATION_MAX_LOCAL_FILES
  value: {{ .Values.backup.configuration.maxLocalFiles | quote }}
- name: BACKUP_CONFIGURATION_TIMEOUT_SECONDS
  value: {{ .Values.backup.configuration.timeoutSeconds | int | quote }}
- name: BACKUP_STACKPACKS_DIR
  value: {{ include "stackstate.stackpacks.backup.dir" . | quote }}
- name: STACKSTATE_ROUTER_ENDPOINT
  value: {{ include "stackstate.router.endpoint" . | quote }}
- name: ELASTICSEARCH_ENDPOINT
  value: {{ include "stackstate.es.endpoint" . | quote }}
- name: BACKUP_VICTORIA_METRICS_0_ENABLED
  value: {{ index .Values "victoria-metrics-0" "backup" "enabled" | quote }}
- name: BACKUP_VICTORIA_METRICS_0_BUCKET_NAME
  value: {{ index .Values "victoria-metrics-0" "backup" "bucketName" | quote }}
- name: BACKUP_VICTORIA_METRICS_0_S3_PREFIX
  value: {{ include "trimTrailingSlashes" (index .Values "victoria-metrics-0" "backup" "s3Prefix") }}
- name: BACKUP_VICTORIA_METRICS_1_ENABLED
  {{- $vm1Enabled := eq (include "victoria-metrics-1.effectivelyEnabled" .) "true" -}}
  {{- $backupEnabled := and $vm1Enabled (index .Values "victoria-metrics-1" "backup" "enabled") }}
  value: {{ $backupEnabled | quote }}
- name: BACKUP_VICTORIA_METRICS_1_BUCKET_NAME
  value: {{ index .Values "victoria-metrics-1" "backup" "bucketName" | quote }}
- name: BACKUP_VICTORIA_METRICS_1_S3_PREFIX
  value: {{ include "trimTrailingSlashes" (index .Values  "victoria-metrics-1" "backup" "s3Prefix") }}
- name: BACKUP_CLICKHOUSE_BUCKET_NAME
  value: {{ .Values.clickhouse.backup.bucketName | quote }}
- name: BACKUP_CLICKHOUSE_S3_PREFIX
  value: {{ include "ensureTrailingSlashIfNotEmpty" .Values.clickhouse.backup.s3Prefix }}
- name: S3_ENDPOINT
  value: {{ include "stackstate.s3proxy.endpoint" . | quote }}
- name: S3_BUCKET_SETTINGS
  value: {{ include "stackstate.s3proxy.localSettingsBucketName" . | quote }}
{{- include "stackstate.env.platform_version" . }}
{{- end -}}

{{- define "stackstate.backup.volumeMounts" -}}
- name: backup-log
  mountPath: /opt/docker/etc_log
- name: backup-restore-scripts
  mountPath: /backup-restore-scripts
- name: s3proxy-keys
  mountPath: /aws-keys
- name: config-volume
  mountPath: /opt/docker/etc/application_stackstate.conf
  subPath: application_stackstate.conf
{{- end -}}

{{- define "stackstate.backup.volumes" -}}
- name: backup-log
  configMap:
    name: {{ include "stackstate.backup.log.configmap.fullname" . }}
- name: backup-restore-scripts
  configMap:
    name: {{ include "stackstate.backup.restore.scripts.configmap.fullname" . }}
    defaultMode: 0755
- name: s3proxy-keys
  secret:
    secretName: {{ include "stackstate.s3proxy.secretName" . }}
- name: config-volume
  configMap:
    name: {{ include "stackstate.backup.configuration.configmap.fullname" . }}
{{- end -}}

{{- define "stackstate.backup.elasticsearch.restore.scaleDownLabels" -}}
observability.suse.com/scalable-during-es-restore: "true"
{{- end -}}

{{- /*
  Convert backup.elasticsearch.restore.scaleDownLabels to comma-separated list of key=value pairs.
*/ -}}
{{- define "stackstate.backup.elasticsearch.restore.scaleDownLabelsCommaSeparated" -}}
observability.suse.com/scalable-during-es-restore=true
{{- end -}}

{{- /*
  The labels of the Deployments that should be scaled down during Stackgraph restoring from the backup
*/ -}}
{{- define "stackstate.backup.stackgraph.restore.scaleDownLabelsCommaSeparated" -}}
stackstate.com/connects-to-stackgraph=true
{{- end -}}

{{- /*
  The labels of the Deployments that should be scaled down during Settings restoring from the backup. The same as for Stackgraph
*/ -}}
{{- define "stackstate.backup.configuration.restore.scaleDownLabelsCommaSeparated" -}}
{{ include "stackstate.backup.stackgraph.restore.scaleDownLabelsCommaSeparated" . }}
{{- end -}}

{{- /*
  The labels of the Statefulsets that should be scaled down during VictoriaMetrics restoring from the backup
*/ -}}
{{- define "stackstate.backup.victoriametrics.restore.scaleDownLabelsCommaSeparated" -}}
observability.suse.com/scalable-during-vm-restore=true
{{- end -}}

{{- /*
  The labels of the Statefulsets that should be scaled down during VictoriaMetrics restoring from the backup
*/ -}}
{{- define "stackstate.backup.clickhouse.restore.scaleDownLabelsCommaSeparated" -}}
observability.suse.com/scalable-during-clickhouse-restore=true
{{- end -}}

{{- /*
  Merge nodeSelector from stackstate.components.all and the selected backup settings.
  BackupSettings selects a stackstate.components key, defaulting to "backup".
  Settings jobs pass "configurationBackup". Component values take precedence over all.
  The same BackupSettings selection applies to affinity, tolerations, labels and annotations.

  Usage:
  {{- include "stackstate.backup.nodeSelector" . | nindent 8 }}
*/ -}}
{{- define "stackstate.backup.nodeSelector" -}}
{{- $allNodeSelector := .Values.stackstate.components.all.nodeSelector | default dict -}}
{{- $backupNodeSelector := (index .Values.stackstate.components (.BackupSettings | default "backup")).nodeSelector | default dict -}}
{{- $merged := mergeOverwrite (deepCopy $allNodeSelector) $backupNodeSelector -}}
{{- if $merged -}}
nodeSelector:
  {{- toYaml $merged | nindent 2 }}
{{- end -}}
{{- end -}}

{{- /*
  Resolve affinity per field: the selected backup settings, else stackstate.components.all, else global.

  Usage:
  {{- include "stackstate.backup.affinity" . | nindent 8 }}
*/ -}}
{{- define "stackstate.backup.affinity" -}}
{{- $affinity := include "suse-observability.global.affinity" (dict "componentAffinity" (index .Values.stackstate.components (.BackupSettings | default "backup")).affinity "allAffinity" .Values.stackstate.components.all.affinity "context" .) -}}
  {{- if $affinity -}}
affinity:
  {{- $affinity | nindent 2 }}
  {{- end }}
{{- end -}}

{{- /*
  Resolve tolerations: the selected backup settings, else stackstate.components.all, else global.

  Usage:
  {{- include "stackstate.backup.tolerations" . | nindent 8 }}
*/ -}}
{{- define "stackstate.backup.tolerations" -}}
{{- with include "suse-observability.tolerations" (dict "layers" (list (index .Values.stackstate.components (.BackupSettings | default "backup")).tolerations .Values.stackstate.components.all.tolerations) "context" .) -}}
tolerations:
  {{- . | nindent 2 }}
{{- end -}}
{{- end -}}

{{- /*
  Generate pod labels for backup components.
  Includes app.kubernetes.io/component label, global labels, and custom podLabels.
  Pod labels from the selected backup settings take precedence over global labels,
  including explicit empty strings.
  BackupComponent optionally overrides the component label for StackGraph v2.

  Usage:
  {{- include "stackstate.backup.podLabels" . | nindent 8 }}
*/ -}}
{{- define "stackstate.backup.podLabels" -}}
{{- $globalLabels := include "suse-observability.labels.global" . | fromYaml | default dict -}}
{{- $backupPodLabels := (index .Values.stackstate.components (.BackupSettings | default "backup")).podLabels | default dict -}}
{{- $merged := mergeOverwrite (deepCopy $globalLabels) $backupPodLabels -}}
{{- $merged = merge (dict "app.kubernetes.io/component" (.BackupComponent | default "backup")) $merged -}}
labels:
  {{- toYaml $merged | nindent 2 }}
{{- end -}}

{{- /*
  Merge pod annotations without duplicate keys or modifying the input values.
  Annotations from the selected backup settings take precedence over all components,
  including explicit empty strings.
*/ -}}
{{- define "stackstate.backup.podAnnotations" -}}
{{- $all := .Values.stackstate.components.all.podAnnotations | default dict -}}
{{- $backup := (index .Values.stackstate.components (.BackupSettings | default "backup")).podAnnotations | default dict -}}
{{- $merged := mergeOverwrite (deepCopy $all) $backup -}}
{{- if $merged }}
annotations:
  {{- toYaml $merged | nindent 2 }}
{{- end -}}
{{- end -}}

{{- /*
  Embedded manual backup jobs inherit common.container security defaults.
  Manual-job overrides take precedence, including false and zero, without changing
  common settings used by scheduled backup jobs and other workloads.
*/ -}}
{{- define "stackstate.backup.containerSecurityContext" -}}
{{- $container := include "common.container" . | fromYaml -}}
{{- $overrides := (.Values.backup.manualJobs | default dict).containerSecurityContext | default dict -}}
{{- with mergeOverwrite (deepCopy ($container.securityContext | default dict)) $overrides }}
securityContext:
  {{- toYaml . | nindent 2 }}
{{- end -}}
{{- end -}}

{{/* Without this the JVM defaults to a quarter of the container memory for heap. */}}
{{- define "stackstate.backup.configuration.javaOpts" -}}
{{- $resources := .Values.stackstate.components.configurationBackup.resources | default dict -}}
{{- $limits := $resources.limits | default dict -}}
{{- $requests := $resources.requests | default dict -}}
{{- if $limits.memory -}}
- name: JAVA_OPTS
  value: {{ include "stackstate.jvm.heapParams" (dict "MemoryLimit" $limits.memory "MemoryRequest" ($requests.memory | default "") "BaseMemoryConsumption" "250Mi" "JavaHeapMemoryFraction" "75") | quote }}
{{- end -}}
{{- end -}}
