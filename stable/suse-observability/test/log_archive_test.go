package test

import (
	"fmt"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	"gopkg.in/yaml.v3"
	corev1 "k8s.io/api/core/v1"
)

func archiveValues() map[string]string {
	return map[string]string{
		"opentelemetry-collector.logArchive.enabled": "true",
		"opentelemetry-collector.logArchive.bucket":  "example-log-archive",
	}
}

func renderedLogsConfig(t *testing.T, values map[string]string) (map[string]interface{}, helmtestutil.KubernetesResources) {
	t.Helper()
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability", &helm.Options{
		ValuesFiles: []string{"values/otel_logs_with_traces_valid.yaml"},
		SetValues:   values,
	})
	resources := helmtestutil.NewKubernetesResources(t, output)
	var config map[string]interface{}
	require.NoError(t, yaml.Unmarshal([]byte(resources.ConfigMaps["suse-observability-otel-collector-statefulset"].Data["relay"]), &config))
	return config, resources
}

func TestLogArchiveFanout(t *testing.T) {
	t.Parallel()
	disabled, disabledResources := renderedLogsConfig(t, nil)
	values := archiveValues()
	for key, value := range map[string]string{
		"region": "eu-west-1", "endpoint": "https://s3.example.com", "forcePathStyle": "true", "prefix": "installations/example/logs",
		"batchTimeout": "5s", "maxRecordsPerFile": "123", "maxBytesPerFile": "1048576", "maxConcurrentRequests": "3", "timeout": "8s",
	} {
		values["opentelemetry-collector.logArchive."+key] = value
	}
	enabled, enabledResources := renderedLogsConfig(t, values)
	assert.Equal(t, len(disabledResources.Statefulsets), len(enabledResources.Statefulsets))
	assert.Equal(t, len(disabledResources.Deployments), len(enabledResources.Deployments))
	archive := enabled["exporters"].(map[string]interface{})["awss3/logs"]
	assert.Equal(t, map[string]interface{}{
		"encoding": "stsarchiveparquet", "encoding_file_extension": "parquet", "timeout": "8s",
		"s3uploader": map[string]interface{}{
			"s3_bucket": "example-log-archive", "region": "eu-west-1", "endpoint": "https://s3.example.com",
			"s3_force_path_style": true, "s3_prefix": "installations/example/logs", "s3_partition_timezone": "UTC",
			"s3_partition_format": "%Y-%m-%d/%H", "file_prefix": "data-", "unique_key_func_name": "uuidv7", "retry_max_attempts": 1,
		},
		"retry_on_failure": map[string]interface{}{"enabled": false},
		"sending_queue": map[string]interface{}{
			"enabled": true, "sizer": "requests", "queue_size": 64, "num_consumers": 3,
			"block_on_overflow": false, "wait_for_result": false,
			"batch": map[string]interface{}{"sizer": "bytes", "min_size": 1, "max_size": 1048576},
		},
	}, archive)
	assert.Equal(t, map[string]interface{}{"send_batch_size": 123, "send_batch_max_size": 123, "timeout": "5s"},
		enabled["processors"].(map[string]interface{})["batch/logArchive"])
	assert.Equal(t, map[string]interface{}{}, enabled["extensions"].(map[string]interface{})["stsarchiveparquet"])
	pipelines := enabled["service"].(map[string]interface{})["pipelines"].(map[string]interface{})
	assert.Equal(t, map[string]interface{}{
		"receivers": []interface{}{"forward"}, "exporters": []interface{}{"awss3/logs"},
		"processors": []interface{}{"resource/removeStsApiKey", "attributes/removeStsApiKey", "batch/logArchive"},
	}, pipelines["logs/archive"])
	assertHotConfigPreserved(t, disabled, enabled)
}

func assertHotConfigPreserved(t *testing.T, disabled, enabled map[string]interface{}) {
	t.Helper()
	delete(enabled["exporters"].(map[string]interface{}), "awss3/logs")
	delete(enabled["processors"].(map[string]interface{}), "batch/logArchive")
	delete(enabled["extensions"].(map[string]interface{}), "stsarchiveparquet")
	service := enabled["service"].(map[string]interface{})
	delete(service["pipelines"].(map[string]interface{}), "logs/archive")
	extensions := service["extensions"].([]interface{})
	require.NotEmpty(t, extensions)
	require.Equal(t, "stsarchiveparquet", extensions[len(extensions)-1])
	service["extensions"] = extensions[:len(extensions)-1]
	assert.Equal(t, disabled, enabled)
}

func TestLogArchiveDisabledByDefault(t *testing.T) {
	t.Parallel()
	config, _ := renderedLogsConfig(t, map[string]string{"global.features.experimentalOtelLogs": "false"})
	assert.NotContains(t, config["exporters"], "awss3/logs")
	assert.NotContains(t, config["exporters"], "clickhousests/logs")
}

func TestLogArchiveDailyPartition(t *testing.T) {
	t.Parallel()
	values := archiveValues()
	values["opentelemetry-collector.logArchive.partitionInterval"] = "daily"
	config, _ := renderedLogsConfig(t, values)
	archive := config["exporters"].(map[string]interface{})["awss3/logs"].(map[string]interface{})
	uploader := archive["s3uploader"].(map[string]interface{})
	assert.Equal(t, "%Y-%m-%d", uploader["s3_partition_format"])
	assert.Equal(t, "UTC", uploader["s3_partition_timezone"])
}

func TestLogArchivePreservesHotOverrides(t *testing.T) {
	t.Parallel()
	values := archiveValues()
	for key, value := range map[string]string{
		"config.exporters.clickhousests.sending_queue.enabled":             "true",
		"config.exporters.clickhousests.sending_queue.batch.flush_timeout": "2s",
		"config.exporters.clickhousests.connection_params.async_insert":    "1",
		"config.exporters.clickhousests.timeout":                           "0s",
		"config.service.pipelines.logs.processors[0]":                      "memory_limiter",
		"config.service.pipelines.logs.processors[1]":                      "batch/custom",
		"config.processors.batch/custom.timeout":                           "1s",
	} {
		values["opentelemetry-collector."+key] = value
	}
	enabled, _ := renderedLogsConfig(t, values)
	assert.Equal(t, "2s", enabled["processors"].(map[string]interface{})["batch/logArchive"].(map[string]interface{})["timeout"])
	values["opentelemetry-collector.logArchive.enabled"] = "false"
	disabled, _ := renderedLogsConfig(t, values)
	assertHotConfigPreserved(t, disabled, enabled)
}

func TestLogArchiveValidation(t *testing.T) {
	for _, tc := range []struct {
		name, field, value, message string
	}{
		{"feature", "global.features.experimentalOtelLogs", "false", "requires global.features.experimentalOtelLogs"},
		{"bucket", "opentelemetry-collector.logArchive.bucket", "", "logArchive.bucket is required"},
		{"region", "opentelemetry-collector.logArchive.region", "", "logArchive.region is required"},
		{"alternate", "opentelemetry-collector.alternateConfig.receivers.otlp.protocols.http.endpoint", "0.0.0.0:4318", "requires generated configuration"},
		{"external", "opentelemetry-collector.configMap.existingName", "example-config", "requires generated configuration"},
		{"create", "opentelemetry-collector.configMap.create", "false", "requires generated configuration"},
		{"records", "opentelemetry-collector.logArchive.maxRecordsPerFile", "0", "maxRecordsPerFile"},
		{"bytes", "opentelemetry-collector.logArchive.maxBytesPerFile", "-1", "maxBytesPerFile"},
		{"small-file", "opentelemetry-collector.logArchive.maxBytesPerFile", "1", "maxBytesPerFile"},
		{"concurrency", "opentelemetry-collector.logArchive.maxConcurrentRequests", "0", "maxConcurrentRequests"},
		{"partition", "opentelemetry-collector.logArchive.partitionInterval", "weekly", "partitionInterval"},
		{"prefix", "opentelemetry-collector.logArchive.prefix", "logs/../example", "prefix"},
		{"endpoint", "opentelemetry-collector.logArchive.endpoint", "https://user:password@example.com", "endpoint"},
		{"credentials", "opentelemetry-collector.logArchive.accessKey", "unsupported", "accessKey"},
		{"batch-timeout", "opentelemetry-collector.logArchive.batchTimeout", "0s", "logArchive.batchTimeout must be positive"},
		{"timeout", "opentelemetry-collector.logArchive.timeout", "0s", "must be positive"},
		{"intake", "opentelemetry-collector.config.service.pipelines.logs.exporters[0]", "debug", "requires the generated logs intake"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := archiveValues()
			values[tc.field] = tc.value
			_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability", &helm.Options{
				ValuesFiles: []string{"values/otel_logs_with_traces_valid.yaml"},
				SetValues:   values,
			})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.message)
		})
	}
}

func TestLogArchiveReader(t *testing.T) {
	const name = "suse-observability-clickhouse-log-archive"
	values := archiveValues()
	_, disabled := renderedLogsConfig(t, values)
	assert.NotContains(t, disabled.ConfigMaps, name)
	assert.NotContains(t, disabled.Statefulsets["suse-observability-clickhouse-shard0"].Spec.Template.Annotations, "checksum/log-archive")
	values["clickhouse.logArchiveReader.credentialsSecret"] = "archive-reader"
	values["opentelemetry-collector.logArchive.prefix"] = "installations/example/logs"
	values["opentelemetry-collector.logArchive.partitionInterval"] = "daily"
	values["opentelemetry-collector.logArchive.endpoint"] = "https://s3.example.com"
	values["opentelemetry-collector.logArchive.forcePathStyle"] = "true"
	values["clickhouse.shards"] = "2"
	_, result := renderedLogsConfig(t, values)
	assert.NotContains(t, result.ConfigMaps["suse-observability-api"].Data["application_stackstate.conf"], "s3_allow_server_credentials_in_user_queries")
	xml := result.ConfigMaps[name].Data["log-archive.xml"]
	require.Contains(t, xml, `<url overridable="false">https://s3.example.com/example-log-archive/installations/example/logs/</url>`)
	require.Contains(t, xml, `<secret_access_key from_env="LOG_ARCHIVE_SECRET_ACCESS_KEY"`)
	for i := 0; i < 2; i++ {
		pod := result.Statefulsets[fmt.Sprintf("suse-observability-clickhouse-shard%d", i)].Spec.Template
		assert.NotEmpty(t, pod.Annotations["checksum/log-archive"])
		assert.Contains(t, pod.Spec.Volumes, corev1.Volume{Name: "log-archive", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: name}}}})
		assert.Contains(t, pod.Spec.Containers[0].VolumeMounts, corev1.VolumeMount{Name: "log-archive", MountPath: "/bitnami/clickhouse/etc/conf.d/log-archive", ReadOnly: true})
		assert.Contains(t, pod.Spec.Containers[0].Env, corev1.EnvVar{Name: "LOG_ARCHIVE_SECRET_ACCESS_KEY", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "archive-reader"}, Key: "secret_access_key"}}})
	}
	assert.Contains(t, result.Deployments["suse-observability-api"].Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "OTEL_LOGS_COLD_PARTITION_INTERVAL", Value: "daily"})
}

func TestLogArchiveReaderPodIdentity(t *testing.T) {
	const role = "arn:aws:iam::000000000000:role/example-clickhouse"
	const setting = "clickhouse_setting_s3_allow_server_credentials_in_user_queries"
	values := archiveValues()
	values[`clickhouse.serviceAccount.annotations.eks\.amazonaws\.com/role-arn`] = role
	_, r := renderedLogsConfig(t, values)
	pod := r.Statefulsets["suse-observability-clickhouse-shard0"].Spec.Template
	assert.Equal(t, role, r.ServiceAccounts[pod.Spec.ServiceAccountName].Annotations["eks.amazonaws.com/role-arn"])
	xml := r.ConfigMaps["suse-observability-clickhouse-log-archive"].Data["log-archive.xml"]
	assert.Contains(t, xml, `<use_environment_credentials overridable="false">1</use_environment_credentials>`)
	assert.NotContains(t, xml, "role_arn")
	assert.NotContains(t, xml, "access_key")
	assert.NotEmpty(t, pod.Annotations["checksum/log-archive"])
	assert.Contains(t, r.Deployments["suse-observability-api"].Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "OTEL_LOGS_COLD_PARTITION_INTERVAL", Value: "hourly"})
	assert.Contains(t, r.ConfigMaps["suse-observability-api"].Data["application_stackstate.conf"], setting)
	assert.NotContains(t, r.ConfigMaps["suse-observability-initializer"].Data["application_stackstate.conf"], setting)
}

func TestLogArchiveReaderRole(t *testing.T) {
	values := archiveValues()
	values["clickhouse.logArchiveReader.roleArn"] = "arn:aws:iam::000000000000:role/example-reader"
	values["stackstate.features.server.split"] = "false"
	_, result := renderedLogsConfig(t, values)
	xml := result.ConfigMaps["suse-observability-clickhouse-log-archive"].Data["log-archive.xml"]
	assert.Contains(t, xml, `<url overridable="false">https://example-log-archive.s3.eu-central-1.amazonaws.com/logs/</url>`)
	assert.Contains(t, xml, `<role_arn overridable="false">arn:aws:iam::000000000000:role/example-reader</role_arn>`)
	assert.NotContains(t, xml, "access_key")
	assert.NotContains(t, result.ConfigMaps[monolithComponent].Data["application_stackstate.conf"], "s3_allow_server_credentials_in_user_queries")
	assert.Contains(t, result.Deployments[monolithComponent].Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "OTEL_LOGS_COLD_PARTITION_INTERVAL", Value: "hourly"})
}

func TestLogArchiveReaderRejectsAmbiguousConfiguration(t *testing.T) {
	for _, tc := range []struct{ field, value, message string }{
		{"clickhouse.logArchiveReader.roleArn", "example-role", "set only one"},
		{"opentelemetry-collector.logArchive.endpoint", "https://s3.example.com/gateway", "root S3 endpoint"},
		{"opentelemetry-collector.logArchive.endpoint", "https://objects.example.com", "forcePathStyle=true"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			values := archiveValues()
			values["clickhouse.logArchiveReader.credentialsSecret"] = "archive-reader"
			values[tc.field] = tc.value
			_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability", &helm.Options{ValuesFiles: []string{"values/otel_logs_with_traces_valid.yaml"}, SetValues: values})
			require.ErrorContains(t, err, tc.message)
		})
	}
}
