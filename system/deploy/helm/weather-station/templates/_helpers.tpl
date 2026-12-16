{{- define "weather-station.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "weather-station.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "weather-station.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "weather-station.componentLabels" -}}
helm.sh/chart: {{ include "weather-station.chart" .root }}
{{ include "weather-station.componentSelectorLabels" (dict "root" .root "component" .component) }}
{{- if .root.Chart.AppVersion }}
app.kubernetes.io/version: {{ .root.Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
{{- end }}

{{- define "weather-station.componentSelectorLabels" -}}
app.kubernetes.io/name: {{ include "weather-station.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{- define "weather-station.secretEnv" -}}
- name: {{ .envName }}
  {{- if and .secret .secret.name }}
  valueFrom:
    secretKeyRef:
      name: {{ .secret.name }}
      key: {{ default .defaultKey (index .secret .keyField) }}
  {{- else }}
  value: {{ .fallback | quote }}
  {{- end }}
{{- end }}

{{- define "weather-station.securityContext" -}}
runAsNonRoot: true
runAsUser: {{ .uid }}
runAsGroup: {{ .gid }}
allowPrivilegeEscalation: false
capabilities:
  drop:
    - ALL
seccompProfile:
  type: RuntimeDefault
{{- end }}

{{- define "weather-station.initPermissions" -}}
{{- $initImg := .root.Values.global.initImage | default (dict) }}
- name: init-permissions
  image: "{{ $initImg.repository | default "busybox" }}:{{ $initImg.tag | default "1.37" }}"
  imagePullPolicy: {{ $initImg.pullPolicy | default "IfNotPresent" }}
  command: ["sh", "-c", "chown -R {{ .uid }}:{{ .gid }} {{ .mountPath }}"]
  securityContext:
    runAsUser: 0
    runAsNonRoot: false
  resources:
    requests:
      cpu: 10m
      memory: 16Mi
    limits:
      cpu: 100m
      memory: 64Mi
  volumeMounts:
    - name: {{ .volumeName }}
      mountPath: {{ .mountPath }}
{{- end }}

{{- define "weather-station.pvc" -}}
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: {{ include "weather-station.fullname" .root }}-{{ .nameSuffix }}
  labels:
    {{- include "weather-station.componentLabels" (dict "root" .root "component" .component) | nindent 4 }}
spec:
  accessModes:
    - {{ .persistence.accessMode | default "ReadWriteOnce" }}
  resources:
    requests:
      storage: {{ .persistence.size | default .defaultSize }}
  {{- $storageClass := default .root.Values.global.storageClass .persistence.storageClass }}
  {{- if $storageClass }}
  storageClassName: {{ $storageClass | quote }}
  {{- end }}
{{- end }}
