{{/*
ELASTICSEARCH SIZING TEMPLATES
=============================================================================
*/}}

{{/*
Get elasticsearch storage size based on sizing profile
Usage: {{ include "common.sizing.elasticsearch.storage" . }}
*/}}
{{- define "common.sizing.elasticsearch.storage" -}}
{{- $profile := "" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
{{- $profile = .Values.global.suseObservability.sizing.profile -}}
{{- end -}}
{{- if eq $profile "trial" }}20Gi
{{- else if eq $profile "10-nonha" }}50Gi
{{- else if eq $profile "20-nonha" }}50Gi
{{- else if eq $profile "50-nonha" }}50Gi
{{- else if eq $profile "100-nonha" }}100Gi
{{- else if eq $profile "150-ha" }}200Gi
{{- else }}250Gi
{{- end }}
{{- end }}

{{/*
Get elasticsearch resources based on sizing profile
Usage: {{ include "common.sizing.elasticsearch.resources" . }}
*/}}
{{- define "common.sizing.elasticsearch.resources" -}}
{{- $profile := "" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
{{- $profile = .Values.global.suseObservability.sizing.profile -}}
{{- end -}}
{{- if or (eq $profile "trial") (eq $profile "10-nonha") }}
requests:
  cpu: 500m
  memory: 2500Mi
limits:
  cpu: 1000m
  memory: 2500Mi
{{- else if eq $profile "20-nonha" }}
requests:
  cpu: 500m
  memory: 3000Mi
limits:
  cpu: 1000m
  memory: 3000Mi
{{- else if eq $profile "50-nonha" }}
requests:
  cpu: 1000m
  memory: 4Gi
limits:
  cpu: 2000m
  memory: 4Gi
{{- else if eq $profile "100-nonha" }}
requests:
  cpu: 1000m
  memory: 5Gi
limits:
  cpu: 2000m
  memory: 5Gi
{{- else if eq $profile "4000-ha" }}
requests:
  cpu: "4"
  memory: 5Gi
limits:
  cpu: "6"
  memory: 5Gi
{{- else }}
requests:
  cpu: "1000m"
  memory: "5Gi"
  ephemeral-storage: "1Mi"
limits:
  cpu: "2000m"
  memory: "5Gi"
  ephemeral-storage: "1Gi"
{{- end }}
{{- end }}

{{/*
Get elasticsearch replicas based on sizing profile
Usage: {{ include "common.sizing.elasticsearch.replicas" . }}
*/}}
{{- define "common.sizing.elasticsearch.replicas" -}}
{{- $profile := "" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
{{- $profile = .Values.global.suseObservability.sizing.profile -}}
{{- end -}}
{{- if or (eq $profile "trial") (eq $profile "10-nonha") (eq $profile "20-nonha") (eq $profile "50-nonha") (eq $profile "100-nonha") }}1
{{- else }}3
{{- end }}
{{- end }}

{{/*
Get Elasticsearch anti-affinity strategy
Usage: {{ include "common.sizing.elasticsearch.antiAffinityConfig" . }}
*/}}
{{- define "common.sizing.elasticsearch.antiAffinityConfig" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
{{- $profile := .Values.global.suseObservability.sizing.profile -}}
{{- if or (eq $profile "150-ha") (eq $profile "250-ha") (eq $profile "500-ha") -}}
hard
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Get Elasticsearch anti-affinity topology key
Usage: {{ include "common.sizing.elasticsearch.antiAffinityTopologyKeyConfig" . }}
*/}}
{{- define "common.sizing.elasticsearch.antiAffinityTopologyKeyConfig" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
{{- $profile := .Values.global.suseObservability.sizing.profile -}}
{{- if or (eq $profile "150-ha") (eq $profile "250-ha") (eq $profile "500-ha") -}}
kubernetes.io/hostname
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Get Elasticsearch esJavaOpts derived from the evaluated resources.
Xms must equal Xmx: the Elasticsearch heap bootstrap check rejects anything else.
Usage: {{ include "common.sizing.elasticsearch.esJavaOpts" (dict "resources" $evaluatedResources "context" .) }}
*/}}
{{- define "common.sizing.elasticsearch.esJavaOpts" -}}
{{- $resources := .resources | default dict -}}
{{- $memory := dig "requests" "memory" (dig "limits" "memory" "" $resources) $resources -}}
{{- $heapMi := include "common.sizing.jvm.heapMi" (dict "memory" $memory "javaHeapMemoryFraction" "60" "name" "elasticsearch.resources.requests.memory" "override" "elasticsearch.esJavaOpts") -}}
{{- printf "-Xmx%sm -Xms%sm -Des.allow_insecure_settings=true" $heapMi $heapMi -}}
{{- end -}}

{{/*
Get prometheus-elasticsearch-exporter resources based on sizing profile
Usage: {{ include "common.sizing.elasticsearch.prometheus-exporter.resources" . }}
*/}}
{{- define "common.sizing.elasticsearch.prometheus-exporter.resources" -}}
{{- $profile := "" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
{{- $profile = .Values.global.suseObservability.sizing.profile -}}
{{- end -}}
{{- if or (eq $profile "trial") (eq $profile "10-nonha") (eq $profile "20-nonha") (eq $profile "50-nonha") }}
requests:
  cpu: "50m"
  memory: "50Mi"
  ephemeral-storage: "1Mi"
limits:
  cpu: "50m"
  memory: "50Mi"
  ephemeral-storage: "1Gi"
{{- else }}
requests:
  cpu: "100m"
  memory: "100Mi"
  ephemeral-storage: "1Mi"
limits:
  cpu: "100m"
  memory: "100Mi"
  ephemeral-storage: "1Gi"
{{- end }}
{{- end }}
