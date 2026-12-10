{{/*
AI task token: signing keys for the token the AI proxy issues per AI Assistant operation.
The contract (Secret keys, mount path, config names) is shared with the platform, Borg and MCP.
*/}}

{{- define "stackstate.aiTaskToken.mountPath" -}}
/opt/stackstate/task-token
{{- end -}}

{{- define "stackstate.aiTaskToken.secret.name" -}}
{{- default (include "stackstate.aiTaskToken.secret.fullname" .) .Values.ai.assistant.taskToken.fromExternalSecret.name -}}
{{- end -}}

{{/*
The key Secret is created by the Job, not rendered, so it is never pruned, changed or deleted by Helm or Argo CD.
*/}}
{{- define "stackstate.aiTaskToken.keysJob.enabled" -}}
{{- if and .Values.ai.assistant.enabled (not .Values.ai.assistant.taskToken.fromExternalSecret.name) -}}
true
{{- end -}}
{{- end -}}

{{/*
Validated ai.assistant.taskToken.operationTimeout in seconds. Accepts the Go duration units h, m and s.
*/}}
{{- define "stackstate.aiTaskToken.operationTimeout.seconds" -}}
{{- $value := .Values.ai.assistant.taskToken.operationTimeout | toString -}}
{{- if or (not $value) (not (regexMatch "^([0-9]+h)?([0-9]+m)?([0-9]+s)?$" $value)) -}}
{{- fail (printf "ai.assistant.taskToken.operationTimeout must be a duration such as `30m` or `1h30m` (got %q)" $value) -}}
{{- end -}}
{{- $hours := regexFind "[0-9]+h" $value | trimSuffix "h" | default "0" | atoi -}}
{{- $minutes := regexFind "[0-9]+m" $value | trimSuffix "m" | default "0" | atoi -}}
{{- $seconds := regexFind "[0-9]+s" $value | trimSuffix "s" | default "0" | atoi -}}
{{- $total := add (mul $hours 3600) (mul $minutes 60) $seconds -}}
{{- if or (le $total 0) (gt $total 7200) -}}
{{- fail (printf "ai.assistant.taskToken.operationTimeout must be more than 0 and at most `2h` (got %q)" $value) -}}
{{- end -}}
{{- $total -}}
{{- end -}}

{{- define "stackstate.aiTaskToken.operationTimeout.hocon" -}}
{{- $seconds := include "stackstate.aiTaskToken.operationTimeout.seconds" . | atoi -}}
{{- if eq (mod $seconds 60) 0 -}}
{{ div $seconds 60 }} minutes
{{- else -}}
{{ $seconds }} seconds
{{- end -}}
{{- end -}}

{{/*
Validated ai.assistant.taskToken.maxTokenBytes. The platform and AI Assistant must use the same value.
*/}}
{{- define "stackstate.aiTaskToken.maxTokenBytes" -}}
{{- $value := .Values.ai.assistant.taskToken.maxTokenBytes | toString -}}
{{- if or (not (regexMatch "^[0-9]+$" $value)) (lt ($value | atoi) 1024) (gt ($value | atoi) 32768) -}}
{{- fail (printf "ai.assistant.taskToken.maxTokenBytes must be an integer between 1024 and 32768 (got %q)" $value) -}}
{{- end -}}
{{- $value | atoi -}}
{{- end -}}

{{/*
Platform configuration for the pod that runs the AI proxy and serves the API (server, or api in split mode).
Returns a YAML map of environment variables.
*/}}
{{- define "stackstate.aiTaskToken.platform.env" -}}
{{- $mountPath := include "stackstate.aiTaskToken.mountPath" . -}}
CONFIG_FORCE_stackstate_ai_taskToken_privateKeyFile: {{ printf "%s/private-key.pem" $mountPath | quote }}
CONFIG_FORCE_stackstate_ai_taskToken_activeKidFile: {{ printf "%s/active-kid" $mountPath | quote }}
CONFIG_FORCE_stackstate_ai_taskToken_jwksFile: {{ printf "%s/jwks.json" $mountPath | quote }}
CONFIG_FORCE_stackstate_ai_taskToken_operationTimeout: {{ include "stackstate.aiTaskToken.operationTimeout.hocon" . | quote }}
CONFIG_FORCE_stackstate_ai_taskToken_maxTokenBytes: {{ include "stackstate.aiTaskToken.maxTokenBytes" . | quote }}
{{- end -}}

{{- define "stackstate.aiTaskToken.volumeMount" -}}
- name: ai-task-token
  mountPath: {{ include "stackstate.aiTaskToken.mountPath" . }}
  readOnly: true
{{- end -}}

{{/*
The signing key and active kid go only to the AI proxy pod; other pods get the JWKS only.
*/}}
{{- define "stackstate.aiTaskToken.platform.volume" -}}
- name: ai-task-token
  secret:
    secretName: {{ include "stackstate.aiTaskToken.secret.name" . }}
    items:
    - key: private-key.pem
      path: private-key.pem
      # Readable through the pod fsGroup only. The platform does not start when it cannot read the key.
      mode: 0440
    - key: active-kid
      path: active-kid
    - key: jwks.json
      path: jwks.json
{{- end -}}

{{- define "stackstate.aiTaskToken.jwks.volume" -}}
- name: ai-task-token
  secret:
    secretName: {{ include "stackstate.aiTaskToken.secret.name" . }}
    items:
    - key: jwks.json
      path: jwks.json
{{- end -}}
