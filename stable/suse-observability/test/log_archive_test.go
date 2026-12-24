package test

import (
	"fmt"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	"go.yaml.in/yaml/v3"
	corev1 "k8s.io/api/core/v1"
)

func archiveValues() map[string]string {
	return map[string]string{
		"global.features.experimentalOtelLogArchive": "true",
		"global.logArchive.enabled":                  "true",
		"global.logArchive.bucket":                   "example-log-archive",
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
		"region": "eu-west-1", "endpoint": "https://s3.example.com", "prefix": "installations/example/logs",
	} {
		values["global.logArchive."+key] = value
	}
	for key, value := range map[string]string{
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
			"s3_partition_format": "%Y-%m-%d_%H", "file_prefix": "data-", "unique_key_func_name": "uuidv7", "retry_max_attempts": 1,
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

func TestLogArchiveRequiresExperimentalFlag(t *testing.T) {
	baselineConfig, baseline := renderedLogsConfig(t, nil)
	values := map[string]string{
		"global.logArchive.enabled":                             "true",
		"opentelemetry-collector.logArchive.fromExternalSecret": "archive-writer",
		"clickhouse.logArchiveReader.fromExternalSecret":        "archive-reader",
	}
	config, resources := renderedLogsConfig(t, values)
	assert.Contains(t, config["exporters"], "clickhousests/logs")
	assert.Equal(t, baselineConfig, config)
	assert.NotContains(t, resources.ConfigMaps, "suse-observability-clickhouse-log-archive")
	for _, name := range []string{"suse-observability-otel-collector", "suse-observability-clickhouse-shard0"} {
		assert.Equal(t, baseline.Statefulsets[name].Spec.Template.Spec, resources.Statefulsets[name].Spec.Template.Spec)
	}
	assert.Equal(t, baseline.Deployments["suse-observability-api"].Spec.Template.Spec.Containers[0].Env,
		resources.Deployments["suse-observability-api"].Spec.Template.Spec.Containers[0].Env)
}

func TestLogArchiveDisabledWithReaderConfigured(t *testing.T) {
	values := archiveValues()
	values["global.logArchive.enabled"] = "false"
	values["global.logArchive.endpoint"] = "https://gateway.s3.example.org"
	values["clickhouse.logArchiveReader.useEnvironmentCredentials"] = "true"
	config, resources := renderedLogsConfig(t, values)
	assert.NotContains(t, config["exporters"], "awss3/logs")
	assert.NotContains(t, resources.ConfigMaps, "suse-observability-clickhouse-log-archive")
	assert.NotContains(t, resources.Statefulsets["suse-observability-clickhouse-shard0"].Spec.Template.Annotations, "checksum/log-archive")
	assert.NotContains(t, resources.ConfigMaps["suse-observability-api"].Data["application_stackstate.conf"], "s3_allow_server_credentials_in_user_queries")
	assert.NotContains(t, resources.ConfigMaps["suse-observability-api"].Data["application_stackstate.conf"], "s3_uri_style")
	for _, env := range resources.Deployments["suse-observability-api"].Spec.Template.Spec.Containers[0].Env {
		assert.NotEqual(t, "OTEL_LOGS_COLD_PARTITION_INTERVAL", env.Name)
	}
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
	values["global.logArchive.enabled"] = "false"
	disabled, _ := renderedLogsConfig(t, values)
	assertHotConfigPreserved(t, disabled, enabled)
}

func TestLogArchiveValidation(t *testing.T) {
	for _, tc := range []struct {
		name, field, value, message string
	}{
		{"feature", "global.features.experimentalOtelLogs", "false", "requires global.features.experimentalOtelLogs"},
		{"bucket", "global.logArchive.bucket", "", "logArchive.bucket is required"},
		{"region", "global.logArchive.region", "", "logArchive.region is required"},
		{"alternate", "opentelemetry-collector.alternateConfig.receivers.otlp.protocols.http.endpoint", "0.0.0.0:4318", "requires generated configuration"},
		{"external", "opentelemetry-collector.configMap.existingName", "example-config", "requires generated configuration"},
		{"create", "opentelemetry-collector.configMap.create", "false", "requires generated configuration"},
		{"records", "opentelemetry-collector.logArchive.maxRecordsPerFile", "0", "maxRecordsPerFile"},
		{"bytes", "opentelemetry-collector.logArchive.maxBytesPerFile", "-1", "maxBytesPerFile"},
		{"small-file", "opentelemetry-collector.logArchive.maxBytesPerFile", "1", "maxBytesPerFile"},
		{"concurrency", "opentelemetry-collector.logArchive.maxConcurrentRequests", "0", "maxConcurrentRequests"},
		{"partition", "opentelemetry-collector.logArchive.partitionInterval", "daily", "partitionInterval"},
		{"prefix", "global.logArchive.prefix", "logs/../example", "prefix"},
		{"endpoint", "global.logArchive.endpoint", "https://user:password@example.com", "endpoint"},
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

func TestLogArchiveWriterCredentials(t *testing.T) {
	for _, tc := range []struct {
		name, enabled, secret string
		usesSecret            bool
	}{
		{"writer secret", "true", "archive-writer", true},
		{"workload identity", "true", "", false},
		{"archive disabled", "false", "archive-writer", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := archiveValues()
			values["global.logArchive.enabled"] = tc.enabled
			values["opentelemetry-collector.logArchive.fromExternalSecret"] = tc.secret
			config, resources := renderedLogsConfig(t, values)
			pod := resources.Statefulsets["suse-observability-otel-collector"].Spec.Template.Spec
			env := map[string]corev1.EnvVar{}
			for _, v := range pod.Containers[0].Env {
				env[v.Name] = v
			}
			assert.NotContains(t, resources.ConfigMaps, "suse-observability-clickhouse-log-archive")
			if !tc.usesSecret {
				assert.NotContains(t, env, "LOG_ARCHIVE_ACCESS_KEY_ID")
				assert.NotContains(t, env, "LOG_ARCHIVE_SECRET_ACCESS_KEY")
				return
			}
			uploader := config["exporters"].(map[string]interface{})["awss3/logs"].(map[string]interface{})["s3uploader"].(map[string]interface{})
			for _, key := range []struct{ option, variable, secretKey string }{
				{"access_key", "LOG_ARCHIVE_ACCESS_KEY_ID", "access_key_id"},
				{"secret_key", "LOG_ARCHIVE_SECRET_ACCESS_KEY", "secret_access_key"},
			} {
				assert.Equal(t, "${env:"+key.variable+"}", uploader[key.option])
				require.NotNil(t, env[key.variable].ValueFrom)
				assert.Equal(t, &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: tc.secret}, Key: key.secretKey}, env[key.variable].ValueFrom.SecretKeyRef)
			}
		})
	}
}

func TestLogArchiveReader(t *testing.T) {
	const name = "suse-observability-clickhouse-log-archive"
	values := archiveValues()
	_, disabled := renderedLogsConfig(t, values)
	assert.NotContains(t, disabled.ConfigMaps, name)
	assert.NotContains(t, disabled.Statefulsets["suse-observability-clickhouse-shard0"].Spec.Template.Annotations, "checksum/log-archive")
	values["clickhouse.logArchiveReader.fromExternalSecret"] = "archive-reader"
	values["clickhouse.logArchiveReader.useEnvironmentCredentials"] = "true"
	values["clickhouse.logArchiveReader.roleArn"] = "arn:aws:iam::000000000000:role/example-reader"
	values["global.logArchive.prefix"] = "installations/example/logs"
	values["global.logArchive.endpoint"] = "https://gateway.s3.example.org"
	values["clickhouse.shards"] = "2"
	_, result := renderedLogsConfig(t, values)
	backendConfig := result.ConfigMaps["suse-observability-api"].Data["application_stackstate.conf"]
	assert.Contains(t, backendConfig, `stackstate.clickHouse.parameters.clickhouse_setting_s3_uri_style = "path"`)
	assert.NotContains(t, backendConfig, "s3_allow_server_credentials_in_user_queries")
	xml := result.ConfigMaps[name].Data["log-archive.xml"]
	require.Contains(t, xml, `<url overridable="false">https://gateway.s3.example.org/example-log-archive/installations/example/logs/</url>`)
	require.Contains(t, xml, `<secret_access_key from_env="LOG_ARCHIVE_SECRET_ACCESS_KEY"`)
	assert.NotContains(t, xml, "role_arn")
	assert.NotContains(t, xml, "use_environment_credentials")
	for i := 0; i < 2; i++ {
		pod := result.Statefulsets[fmt.Sprintf("suse-observability-clickhouse-shard%d", i)].Spec.Template
		assert.NotEmpty(t, pod.Annotations["checksum/log-archive"])
		assert.Contains(t, pod.Spec.Volumes, corev1.Volume{Name: "log-archive", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{LocalObjectReference: corev1.LocalObjectReference{Name: name}}}})
		assert.Contains(t, pod.Spec.Containers[0].VolumeMounts, corev1.VolumeMount{Name: "log-archive", MountPath: "/bitnami/clickhouse/etc/conf.d/log-archive", ReadOnly: true})
		assert.Contains(t, pod.Spec.Containers[0].Env, corev1.EnvVar{Name: "LOG_ARCHIVE_SECRET_ACCESS_KEY", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "archive-reader"}, Key: "secret_access_key"}}})
	}
	assert.Contains(t, result.Deployments["suse-observability-api"].Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "OTEL_LOGS_COLD_PARTITION_INTERVAL", Value: "hourly"})
}

func TestLogArchiveReaderCredentialEnvPrecedence(t *testing.T) {
	for _, secret := range []string{"", "archive-reader"} {
		t.Run("readerSecret="+secret, func(t *testing.T) {
			values := archiveValues()
			values["clickhouse.logArchiveReader.fromExternalSecret"] = secret
			extraNames := []string{"LOG_ARCHIVE_ACCESS_KEY_ID", "LOG_ARCHIVE_SECRET_ACCESS_KEY", "CUSTOM_SETTING"}
			for i, name := range extraNames {
				prefix := fmt.Sprintf("clickhouse.extraEnvVars[%d]", i)
				values[prefix+".name"] = name
				values[prefix+".value"] = "example-value"
			}
			_, result := renderedLogsConfig(t, values)
			env := result.Statefulsets["suse-observability-clickhouse-shard0"].Spec.Template.Spec.Containers[0].Env
			secretKeys := map[string]string{"LOG_ARCHIVE_ACCESS_KEY_ID": "access_key_id", "LOG_ARCHIVE_SECRET_ACCESS_KEY": "secret_access_key"}
			for _, name := range extraNames {
				var matches []corev1.EnvVar
				for _, entry := range env {
					if entry.Name == name {
						matches = append(matches, entry)
					}
				}
				expected := corev1.EnvVar{Name: name, Value: "example-value"}
				if key, reserved := secretKeys[name]; reserved && secret != "" {
					expected = corev1.EnvVar{Name: name, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: secret}, Key: key}}}
				}
				assert.Equal(t, []corev1.EnvVar{expected}, matches)
			}
		})
	}
}

func TestLogArchiveReaderPodIdentity(t *testing.T) {
	const role = "arn:aws:iam::000000000000:role/example-clickhouse"
	const setting = "clickhouse_setting_s3_allow_server_credentials_in_user_queries"
	values := archiveValues()
	values[`clickhouse.serviceAccount.annotations.eks\.amazonaws\.com/role-arn`] = role
	values["clickhouse.logArchiveReader.useEnvironmentCredentials"] = "true"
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

func TestLogArchiveReaderExistingServiceAccount(t *testing.T) {
	values := archiveValues()
	values["clickhouse.serviceAccount.create"] = "false"
	values["clickhouse.serviceAccount.name"] = "archive-pod"
	values[`clickhouse.serviceAccount.annotations.eks\.amazonaws\.com/role-arn`] = "arn:aws:iam::000000000000:role/example"
	config, r := renderedLogsConfig(t, values)
	assert.Contains(t, config["exporters"], "awss3/logs")
	assert.NotContains(t, r.ServiceAccounts, "archive-pod")
	assert.Equal(t, "archive-pod", r.Statefulsets["suse-observability-clickhouse-shard0"].Spec.Template.Spec.ServiceAccountName)
	assert.NotContains(t, r.ConfigMaps, "suse-observability-clickhouse-log-archive")
	assert.NotContains(t, r.ConfigMaps["suse-observability-api"].Data["application_stackstate.conf"], "s3_allow_server_credentials_in_user_queries")
}

func TestLogArchiveReaderRole(t *testing.T) {
	values := archiveValues()
	values["clickhouse.logArchiveReader.roleArn"] = "arn:aws:iam::000000000000:role/example-reader"
	values["clickhouse.logArchiveReader.useEnvironmentCredentials"] = "true"
	values["stackstate.features.server.split"] = "false"
	config, result := renderedLogsConfig(t, values)
	uploader := config["exporters"].(map[string]interface{})["awss3/logs"].(map[string]interface{})["s3uploader"].(map[string]interface{})
	assert.Equal(t, false, uploader["s3_force_path_style"])
	xml := result.ConfigMaps["suse-observability-clickhouse-log-archive"].Data["log-archive.xml"]
	assert.Contains(t, xml, `<url overridable="false">https://example-log-archive.s3.eu-central-1.amazonaws.com/logs/</url>`)
	assert.Contains(t, xml, `<role_arn overridable="false">arn:aws:iam::000000000000:role/example-reader</role_arn>`)
	assert.NotContains(t, xml, "access_key")
	assert.NotContains(t, result.ConfigMaps[monolithComponent].Data["application_stackstate.conf"], "s3_allow_server_credentials_in_user_queries")
	assert.NotContains(t, result.ConfigMaps[monolithComponent].Data["application_stackstate.conf"], "s3_uri_style")
	assert.Contains(t, result.Deployments[monolithComponent].Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "OTEL_LOGS_COLD_PARTITION_INTERVAL", Value: "hourly"})
}

func TestLogArchiveReaderRejectsInvalidEndpoint(t *testing.T) {
	values := archiveValues()
	values["clickhouse.logArchiveReader.fromExternalSecret"] = "archive-reader"
	values["global.logArchive.endpoint"] = "https://s3.example.com/gateway"
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability", &helm.Options{ValuesFiles: []string{"values/otel_logs_with_traces_valid.yaml"}, SetValues: values})
	require.ErrorContains(t, err, "root S3 endpoint")
}
