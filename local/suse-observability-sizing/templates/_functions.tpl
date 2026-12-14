{{/*
Validate a URL. This helper uses the built-in 'required' function
to ensure the value exists and then checks if the URL has a scheme (e.g., "http://").

Usage:
{{ include "mychart.validate.url" (dict "value" .Values.some.url "errorMessage" "A custom error message for when the value is missing.") }}

Parameters:
  . (dict): A dictionary containing:
    - "value": The URL string to validate.
    - "errorMessage": The error message to display if "value" is empty (used by 'required').
*/}}
{{- define "sts.values.validateUrl" -}}
  {{- $url := required .errorMessage .value -}}
  {{- $parsedUrl := urlParse $url -}}
  {{- if not $parsedUrl.scheme -}}
    {{- fail (printf "Invalid URL format for '%s'. The URL must include a scheme (e.g., 'http://' or 'https://')." $url) -}}
  {{- end -}}
{{- end -}}

{{- define "sts.values.receiverKey" -}}
{{- if .Values.receiverApiKey -}}
{{ .Values.receiverApiKey }}
{{- else -}}
{{ randAlphaNum 32 | quote }}
{{- end -}}
{{- end -}}

{{/* Checks whether an `adminPassword` is set, if not it will generate
a new password and set this for printing. If the password is set,
this function will validate it is correctly `bcrypt` hashed, if not, it will
hash it for the outputted values.
*/}}
{{- define "sts.values.getOrGenerateAdminPassword" -}}
{{- $pwd := .Values.adminPassword -}}
{{- if $pwd -}}
{{- if regexMatch "^\\$2[abxy]{0,1}\\$(0[4-9]|[12][0-9]|3[01])\\$[./0-9a-zA-Z]{53}$" $pwd -}}
{{ $pwd }}
{{- else -}}
{{ $pwd | bcrypt | quote }}
{{- end -}}
{{- else -}}
{{- $pwd = randAlphaNum 16 -}}
{{- $ignored := set .Values "generatedAdminPassword" $pwd -}}
{{ $pwd | bcrypt | quote }}
{{- end -}}
{{- end -}}

{{/* Generate podAntiAffinity configuration */}}
{{- define "sts.values.podAntiAffinity" -}}
{{- $labels := index . 0 -}}
{{- $required := index . 1 -}}
{{- $topologyKey := index . 2 -}}
podAntiAffinity:
{{- if $required }}
  requiredDuringSchedulingIgnoredDuringExecution:
  - labelSelector:
      matchLabels:
{{- range $key, $value := $labels }}
        {{ $key }}: {{ $value }}
{{- end }}
    topologyKey: {{ $topologyKey }}
{{- else }}
  preferredDuringSchedulingIgnoredDuringExecution:
  - weight: 100
    podAffinityTerm:
      labelSelector:
        matchLabels:
{{- range $key, $value := $labels }}
          {{ $key }}: {{ $value }}
{{- end }}
      topologyKey: {{ $topologyKey }}
{{- end }}
{{- end -}}

{{/*
Get list of valid sizing profiles
Usage: {{ include "common.sizing.profiles.list" . }}
Returns: List of valid profile names
*/}}
{{- define "common.sizing.profiles.list" -}}
{{- list "trial" "10-nonha" "20-nonha" "50-nonha" "100-nonha" "150-ha" "250-ha" "500-ha" "4000-ha" -}}
{{- end -}}

{{/*
Validate sizing profile
Usage: {{ include "common.sizing.profiles.validate" . }}
Fails if global.suseObservability.sizing.profile is set but invalid
*/}}
{{- define "common.sizing.profiles.validate" -}}
{{- if and .Values.global .Values.global.suseObservability .Values.global.suseObservability.sizing .Values.global.suseObservability.sizing.profile -}}
  {{- $profile := .Values.global.suseObservability.sizing.profile -}}
  {{- $validProfiles := list "trial" "10-nonha" "20-nonha" "50-nonha" "100-nonha" "150-ha" "250-ha" "500-ha" "4000-ha" -}}
  {{- if not (has $profile $validProfiles) -}}
    {{- fail (printf "Invalid sizing profile '%s'. Valid profiles are: %s" $profile (join ", " (sortAlpha $validProfiles))) -}}
  {{- end -}}
{{- end -}}
{{- end -}}

{{/*
Resolve effective replica count with backwards-compatibility support.
Usage: {{ include "common.sizing.effectiveCount" (dict "sizingCount" $sizing "chartDefault" "3" "valuesCount" .Values.replicaCount) }}
Parameters:
  - sizingCount: Already-resolved sizing profile value (from common.sizing.<component>.replicaCount)
  - chartDefault: Backwards-compatibility default matching pre-global-mode parent chart
  - valuesCount: The .Values.xxx.replicaCount value
Returns: The raw resolved value (callers pipe to | int as needed)
*/}}
{{- define "common.sizing.effectiveCount" -}}
{{- ternary .valuesCount (.sizingCount | default .chartDefault) (not (kindIs "invalid" .valuesCount)) -}}
{{- end -}}

{{/*
Resolve effective replica count with backwards-compatibility support.
Usage: {{ include "common.sizing.effectiveReplicaCount" (dict "sizingReplicaCount" $sizing "chartDefault" "3" "valuesReplicaCount" .Values.replicaCount) }}
Parameters:
  - sizingReplicaCount: Already-resolved sizing profile value (from common.sizing.<component>.replicaCount)
  - chartDefault: Backwards-compatibility default matching pre-global-mode parent chart
  - valuesReplicaCount: The .Values.xxx.replicaCount value
Returns: The raw resolved value (callers pipe to | int as needed)
*/}}
{{- define "common.sizing.effectiveReplicaCount" -}}
{{- include "common.sizing.effectiveCount" (dict "sizingCount" .sizingReplicaCount "chartDefault" .chartDefault "valuesCount" .valuesReplicaCount) -}}
{{- end -}}

{{/*
Profile lookup helper - returns value from a dict based on current sizing profile
Usage: {{ include "common.sizing.profileLookup" (dict "profileMap" $profileMap "context" .) }}
Parameters:
  - profileMap: A dict mapping profile names to values
  - context: The template context (.)
Returns: The value for the current profile, or empty string if no profile is set
*/}}
{{- define "common.sizing.profileLookup" -}}
{{- $profileMap := .profileMap -}}
{{- $context := .context -}}
{{- if and $context.Values.global $context.Values.global.suseObservability $context.Values.global.suseObservability.sizing $context.Values.global.suseObservability.sizing.profile -}}
  {{- $profile := $context.Values.global.suseObservability.sizing.profile -}}
  {{- if hasKey $profileMap $profile -}}
    {{- index $profileMap $profile -}}
  {{- end -}}
{{- end -}}
{{- end -}}

{{/*
Convert a Kubernetes memory quantity to MiB.
Usage: {{ include "common.sizing.memoryToMi" (dict "quantity" "5Gi" "name" "elasticsearch.resources.requests.memory") }}
Returns: MiB as a decimal string; callers pipe to | float64.
*/}}
{{- define "common.sizing.memoryToMi" -}}
{{- $quantity := .quantity | toString -}}
{{- $units := dict "" 1 "m" 0.001 "k" 1000 "M" 1000000 "G" 1000000000 "T" 1000000000000 "P" 1000000000000000 "E" 1000000000000000000 "Ki" 1024 "Mi" 1048576 "Gi" 1073741824 "Ti" 1099511627776 "Pi" 1125899906842624 "Ei" 1152921504606846976 -}}
{{- $unit := regexFind "[A-Za-z]+$" $quantity -}}
{{- $number := trimSuffix $unit $quantity -}}
{{- if or (not (regexMatch "^\\+?([0-9]+(\\.[0-9]*)?|\\.[0-9]+)([eE][+-]?[0-9]+)?$" $number)) (not (hasKey $units $unit)) -}}
{{- fail (printf "Cannot read %s %q as a memory quantity; use a byte quantity or an SI/binary suffix" .name $quantity) -}}
{{- end -}}
{{- divf (mulf ($number | float64) (index $units $unit)) 1048576 -}}
{{- end -}}

{{/*
JVM heap in MiB: memory * javaHeapMemoryFraction / 100, rounded down.
Usage: {{ include "common.sizing.jvm.heapMi" (dict "memory" "5Gi" "javaHeapMemoryFraction" "60" "name" "elasticsearch.resources.requests.memory" "override" "elasticsearch.esJavaOpts") }}
*/}}
{{- define "common.sizing.jvm.heapMi" -}}
{{- if not .memory -}}
{{- fail (printf "Cannot derive the Java heap without %s; set it or set %s explicitly" .name .override) -}}
{{- end -}}
{{- $memoryMi := include "common.sizing.memoryToMi" (dict "quantity" .memory "name" .name) | float64 -}}
{{- $heapMi := divf (mulf $memoryMi (.javaHeapMemoryFraction | float64)) 100 | floor | int -}}
{{- if lt $heapMi 1 -}}
{{- fail (printf "%s %s is too small to derive a Java heap; raise it or set %s explicitly" .name (.memory | toString) .override) -}}
{{- end -}}
{{- $heapMi -}}
{{- end -}}
