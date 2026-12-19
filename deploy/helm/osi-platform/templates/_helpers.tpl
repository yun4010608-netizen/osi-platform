{{/* 이름은 릴리스 이름을 따른다 (osi-platform 이면 osi-platform-server ...) */}}
{{- define "osi.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 50 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 50 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{/* selector 라벨과 함께 쓰는 공통 라벨 (instance 는 selector 쪽에 있다) */}}
{{- define "osi.commonLabels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
app.kubernetes.io/part-of: osi-platform
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end -}}

{{- define "osi.labels" -}}
{{ include "osi.commonLabels" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{/* component: server | web | db-upgrade */}}
{{- define "osi.selectorLabels" -}}
app.kubernetes.io/name: {{ printf "osi-%s" .component }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
{{- end -}}

{{- define "osi.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (printf "%s-server" (include "osi.fullname" .)) .Values.serviceAccount.name -}}
{{- else -}}
{{- required "serviceAccount.create=false 이면 serviceAccount.name 이 필요합니다" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "osi.secretName" -}}
{{- required "secrets.existingSecret 이 필요합니다 (README.md 「비밀값」)" .Values.secrets.existingSecret -}}
{{- end -}}

{{- define "osi.serverImage" -}}
{{- printf "%s:%s" .Values.image.server.repository (default .Chart.AppVersion .Values.image.server.tag) -}}
{{- end -}}

{{- define "osi.webImage" -}}
{{- printf "%s:%s" .Values.image.web.repository (default .Chart.AppVersion .Values.image.web.tag) -}}
{{- end -}}

{{/* 서버·마이그레이션 공통 설정. 기본값 위에 .Values.config 를 덮는다 */}}
{{- define "osi.config" -}}
{{- $base := dict
  "OSI_ENV" "production"
  "OSI_HOST" "0.0.0.0"
  "OSI_DRAIN_SECONDS" (toString .Values.server.drainSeconds)
  "EXEC_RUNTIME_MODE" "k8s"
  "EXEC_K8S_NAMESPACE" .Values.runs.namespace
-}}
{{- $merged := merge (deepCopy .Values.config) $base -}}
{{- range $k, $v := $merged }}
{{ $k }}: {{ $v | toString | quote }}
{{- end }}
{{- end -}}

{{/* 서버·웹·마이그레이션 컨테이너 공통 보안 설정 (Pod Security restricted) */}}
{{- define "osi.containerSecurity" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: ["ALL"]
{{- end -}}

{{- define "osi.topologySpread" -}}
- maxSkew: 1
  topologyKey: kubernetes.io/hostname
  whenUnsatisfiable: ScheduleAnyway
  labelSelector:
    matchLabels:
      {{- include "osi.selectorLabels" . | nindent 6 }}
- maxSkew: 1
  topologyKey: topology.kubernetes.io/zone
  whenUnsatisfiable: ScheduleAnyway
  labelSelector:
    matchLabels:
      {{- include "osi.selectorLabels" . | nindent 6 }}
{{- end -}}
