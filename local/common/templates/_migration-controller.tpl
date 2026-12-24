{{/*
Renders a listed StatefulSet: its desired-spec ConfigMap when it has
volumeClaimTemplates, the manifest itself otherwise.
{{ include "common.migrationController.statefulset" (include "x.statefulset.manifest" .) }}
*/}}
{{- define "common.migrationController.statefulset" -}}
{{- if and (trim .) (dig "spec" "volumeClaimTemplates" list (fromYaml .)) -}}
{{- include "common.migrationController.desiredSpec" . -}}
{{- else -}}
{{- . -}}
{{- end -}}
{{- end -}}

{{/*
The StatefulSet as the controller reads it: normalised YAML.
*/}}
{{- define "common.migrationController.spec" -}}
{{- $sts := fromYaml . -}}
{{- if hasKey $sts "Error" -}}
{{- fail (printf "migration controller: cannot parse a StatefulSet manifest: %s" $sts.Error) -}}
{{- end -}}
{{- if eq (dig "spec" "persistentVolumeClaimRetentionPolicy" "whenDeleted" "Retain" $sts) "Delete" -}}
{{- fail (printf "StatefulSet %s sets persistentVolumeClaimRetentionPolicy.whenDeleted to Delete; with the migration controller, removing its desired-spec ConfigMap would delete its volumes" $sts.metadata.name) -}}
{{- end -}}
{{- toYaml $sts -}}
{{- end -}}

{{- define "common.migrationController.desiredSpec" -}}
{{- $spec := include "common.migrationController.spec" . -}}
{{- $sts := fromYaml $spec -}}
apiVersion: v1
kind: ConfigMap
metadata:
  name: {{ printf "%s-desired-spec" $sts.metadata.name }}
  labels:
    {{- with $sts.metadata.labels }}
    {{- toYaml . | nindent 4 }}
    {{- end }}
    migration-controller.observability.suse.com/desired-spec: "true"
data:
  statefulset.yaml: |
    {{- $spec | nindent 4 }}
{{- end -}}
