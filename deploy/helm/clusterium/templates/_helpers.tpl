{{/*
Expand the name of the chart.
*/}}
{{- define "clusterium.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
*/}}
{{- define "clusterium.fullname" -}}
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

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "clusterium.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels.
*/}}
{{- define "clusterium.labels" -}}
helm.sh/chart: {{ include "clusterium.chart" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: {{ include "clusterium.name" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
{{- end }}

{{/*
Core component fullname.
*/}}
{{- define "clusterium.core.fullname" -}}
{{- printf "%s-core" (include "clusterium.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Core selector labels.
*/}}
{{- define "clusterium.core.selectorLabels" -}}
app.kubernetes.io/name: {{ include "clusterium.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: core
{{- end }}

{{/*
Core labels.
*/}}
{{- define "clusterium.core.labels" -}}
{{ include "clusterium.labels" . }}
{{ include "clusterium.core.selectorLabels" . }}
{{- end }}

{{/*
Core ServiceAccount name.
*/}}
{{- define "clusterium.core.serviceAccountName" -}}
{{- if .Values.core.serviceAccount.create }}
{{- default (include "clusterium.core.fullname" .) .Values.core.serviceAccount.name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- default "default" .Values.core.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Core Service DNS name.
*/}}
{{- define "clusterium.core.serviceDNS" -}}
{{- printf "%s.%s.svc.cluster.local" (include "clusterium.core.fullname" .) .Release.Namespace }}
{{- end }}

{{/*
Core ClusterRole/ClusterRoleBinding name (namespaced release-safe).
*/}}
{{- define "clusterium.core.clusterRoleName" -}}
{{- printf "%s-%s" (include "clusterium.core.fullname" .) .Release.Namespace | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Agent component fullname.
*/}}
{{- define "clusterium.agent.fullname" -}}
{{- printf "%s-agent" (include "clusterium.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Agent selector labels.
*/}}
{{- define "clusterium.agent.selectorLabels" -}}
app.kubernetes.io/name: {{ include "clusterium.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: agent
{{- end }}

{{/*
Agent labels.
*/}}
{{- define "clusterium.agent.labels" -}}
{{ include "clusterium.labels" . }}
{{ include "clusterium.agent.selectorLabels" . }}
{{- end }}

{{/*
Agent ServiceAccount name.
*/}}
{{- define "clusterium.agent.serviceAccountName" -}}
{{- if .Values.agent.serviceAccount.create }}
{{- default (include "clusterium.agent.fullname" .) .Values.agent.serviceAccount.name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- default "default" .Values.agent.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
TLS Secret name (Core only).
*/}}
{{- define "clusterium.tlsSecretName" -}}
{{- printf "%s-tls" (include "clusterium.core.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Public CA ConfigMap name.
*/}}
{{- define "clusterium.caConfigMapName" -}}
{{- printf "%s-ca" (include "clusterium.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Core asset overrides ConfigMap name.
*/}}
{{- define "clusterium.core.assetOverridesConfigMapName" -}}
{{- printf "%s-asset-overrides" (include "clusterium.core.fullname" .) | trunc 63 | trimSuffix "-" }}
{{- end }}
