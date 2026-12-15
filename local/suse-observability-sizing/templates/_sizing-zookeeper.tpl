{{/*
ZOOKEEPER TEMPLATES
=============================================================================
*/}}

{{/*
Get zookeeper resources based on sizing profile
Usage: {{ include "common.sizing.zookeeper.resources" . }}
*/}}
{{- define "common.sizing.zookeeper.resources" -}}
{{- $profile := "" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
{{- $profile = .Values.global.suseObservability.sizing.profile -}}
{{- end -}}
{{- if or (eq $profile "trial") (eq $profile "10-nonha") (eq $profile "20-nonha") (eq $profile "50-nonha") (eq $profile "100-nonha") }}
requests:
  cpu: 100m
  memory: "640Mi"
  ephemeral-storage: "1Mi"
limits:
  cpu: 250m
  memory: "640Mi"
  ephemeral-storage: "1Gi"
{{- else if or (eq $profile "150-ha") (eq $profile "250-ha") (eq $profile "500-ha") }}
requests:
  cpu: 200m
  memory: "640Mi"
  ephemeral-storage: "1Mi"
limits:
  cpu: 500m
  memory: "640Mi"
  ephemeral-storage: "1Gi"
{{- else if eq $profile "4000-ha" }}
requests:
  cpu: 1000m
  memory: 820Mi
  ephemeral-storage: "1Mi"
limits:
  cpu: 1500m
  memory: 820Mi
  ephemeral-storage: "1Gi"
{{- else }}
requests:
  cpu: "100m"
  memory: "640Mi"
  ephemeral-storage: "1Mi"
limits:
  cpu: "250m"
  memory: "640Mi"
  ephemeral-storage: "1Gi"
{{- end }}
{{- end }}

{{/*
Get zookeeper persistence size based on sizing profile
Usage: {{ include "common.sizing.zookeeper.persistence.size" . }}
*/}}
{{- define "common.sizing.zookeeper.persistence.size" -}}
{{- $profile := "" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
{{- $profile = .Values.global.suseObservability.sizing.profile -}}
{{- end -}}
{{- if eq $profile "trial" -}}
2Gi
{{- else -}}
8Gi
{{- end -}}
{{- end }}

{{/*
Get zookeeper replicaCount based on sizing profile
Usage: {{ include "common.sizing.zookeeper.replicaCount" . }}
Returns: 1 for non-HA profiles, 3 for HA profiles, empty if no profile set
*/}}
{{- define "common.sizing.zookeeper.replicaCount" -}}
{{- $profileMap := dict "trial" "1" "10-nonha" "1" "20-nonha" "1" "50-nonha" "1" "100-nonha" "1" "150-ha" "3" "250-ha" "3" "500-ha" "3" "4000-ha" "3" -}}
{{- include "common.sizing.profileLookup" (dict "profileMap" $profileMap "context" .) -}}
{{- end }}

{{/*
Get effective zookeeper replicaCount with backwards-compatibility support.
Usage: {{ include "common.sizing.zookeeper.effectiveReplicaCount" . }}
Returns: Resolved replica count (callers pipe to | int as needed)
*/}}
{{- define "common.sizing.zookeeper.effectiveReplicaCount" -}}
{{- $sizingReplicaCount := include "common.sizing.zookeeper.replicaCount" . | trim -}}
{{- include "common.sizing.effectiveReplicaCount" (dict "sizingReplicaCount" $sizingReplicaCount "chartDefault" "3" "valuesReplicaCount" .Values.replicaCount) -}}
{{- end }}

{{/*
Get the ZooKeeper heap in MiB derived from the evaluated resources.
ZK_SERVER_HEAP only sets -Xmx, so it follows the limit.
Usage: {{ include "common.sizing.zookeeper.heapSize" (dict "resources" $evaluatedResources "context" .) }}
*/}}
{{- define "common.sizing.zookeeper.heapSize" -}}
{{- $resources := .resources | default dict -}}
{{- $memory := dig "limits" "memory" (dig "requests" "memory" "" $resources) $resources -}}
{{- include "common.sizing.jvm.heapMi" (dict "memory" $memory "javaHeapMemoryFraction" "62.5" "name" "zookeeper.resources.limits.memory" "override" "zookeeper.heapSize") -}}
{{- end }}

{{/*
Get zookeeper affinity
Usage: {{ include "common.sizing.zookeeper.affinity" . }}
*/}}
{{- define "common.sizing.zookeeper.affinity" -}}
{{- include "common.sizing.podAntiAffinity" (dict "labels" (dict "app.kubernetes.io/component" "zookeeper") "context" .) }}
{{- end }}
