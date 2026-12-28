{{- define "stackstate.migrationController.fullname" -}}
{{ include "suse-observability.resourcePrefix" . }}-migration-controller
{{- end -}}

{{- define "stackstate.migrationController.clusterrole.fullname" -}}
{{ include "suse-observability.clusterResourcePrefix" . }}-migration-controller
{{- end -}}

{{/*
Templates that may render a desired-spec ConfigMap, as (subchart path) pairs.
A path without a subchart belongs to this chart.
*/}}
{{- define "stackstate.migrationController.templates" -}}
- {chart: clickhouse, file: statefulset.yaml}
- {chart: elasticsearch, file: statefulset.yaml}
- {chart: hbase, file: hdfs-dn-statefulset.yaml}
- {chart: hbase, file: hdfs-nn-statefulset.yaml}
- {chart: hbase, file: hdfs-snn-statefulset.yaml}
- {chart: hbase, file: stackgraph-statefulset.yaml}
- {chart: hbase, file: tephra-statefulset.yaml}
- {chart: kafka, file: statefulset.yaml}
- {chart: victoria-metrics-0, file: server-statefulset.yaml}
- {chart: victoria-metrics-1, file: server-statefulset.yaml}
- {chart: zookeeper, file: statefulset.yaml}
- {file: ai-assistant/statefulset-ai-assistant.yaml}
- {file: vmagent/statefulset-vmagent.yaml}
- {file: workload-observer/statefulset-workload-observer.yaml}
{{- end -}}

{{/*
Renders every template that can produce a desired-spec ConfigMap. The checksum
of this output restarts the controller whenever a desired spec changes.
*/}}
{{- define "stackstate.migrationController.desiredSpecs" -}}
{{- $root := . -}}
{{- range (include "stackstate.migrationController.templates" . | fromYamlArray) -}}
{{- $ctx := $root -}}
{{- $base := printf "%s/templates" $root.Chart.Name -}}
{{- if .chart -}}
{{- $sub := index $root.Subcharts .chart -}}
{{- if $sub -}}
{{- $base = printf "%s/charts/%s/templates" $root.Chart.Name .chart -}}
{{- $ctx = merge (dict "Template" (dict "BasePath" $base "Name" (printf "%s/%s" $base .file))) $sub -}}
{{- else -}}
{{- $ctx = dict -}}
{{- end -}}
{{- end -}}
{{- if $ctx }}
---
{{ include (printf "%s/%s" $base .file) $ctx }}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Names of the StatefulSets with a desired-spec ConfigMap in this render.
*/}}
{{- define "stackstate.migrationController.statefulsetNames" -}}
{{- $names := list -}}
{{- range (regexSplit "(?m)^---\\s*$" (include "stackstate.migrationController.desiredSpecs" .) -1) -}}
{{- $cm := fromYaml . -}}
{{- if eq (dig "metadata" "labels" "migration-controller.observability.suse.com/desired-spec" "" $cm) "true" -}}
{{- $names = append $names (fromYaml (get $cm.data "statefulset.yaml")).metadata.name -}}
{{- end -}}
{{- end -}}
{{- toYaml ($names | sortAlpha) -}}
{{- end -}}
