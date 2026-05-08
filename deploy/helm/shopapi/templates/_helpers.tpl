{{- /*
  Common labels and naming helpers.
  Calls like {{ include "shopapi.labels" . }} flow .Chart and .Release through
  so every emitted resource has the same Helm-managed identity.
*/ -}}

{{- define "shopapi.name" -}}
{{- .Chart.Name -}}
{{- end -}}

{{- define "shopapi.fullname" -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "shopapi.labels" -}}
app.kubernetes.io/name: {{ include "shopapi.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" }}
{{- end -}}

{{- define "shopapi.selectorLabels" -}}
app.kubernetes.io/name: {{ include "shopapi.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
