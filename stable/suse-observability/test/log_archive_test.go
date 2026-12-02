package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	"gopkg.in/yaml.v3"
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
		"endpoint": "https://s3.example.com", "forcePathStyle": "true", "prefix": "installations/example/logs",
		"maxRecordsPerFile": "123", "maxBytesPerFile": "1048576", "maxConcurrentRequests": "3", "timeout": "8s",
	} {
		values["opentelemetry-collector.logArchive."+key] = value
	}
	enabled, enabledResources := renderedLogsConfig(t, values)
	assert.Equal(t, len(disabledResources.Statefulsets), len(enabledResources.Statefulsets))
	assert.Equal(t, len(disabledResources.Deployments), len(enabledResources.Deployments))
	assert.NotContains(t, disabled["exporters"], "stslogarchive/logs")
	archive := enabled["exporters"].(map[string]interface{})["stslogarchive/logs"]
	assert.Equal(t, map[string]interface{}{
		"bucket": "example-log-archive", "region": "eu-central-1", "endpoint": "https://s3.example.com",
		"s3_force_path_style": true, "prefix": "installations/example/logs",
		"max_records_per_file": 123, "max_bytes_per_file": 1048576, "max_concurrent_requests": 3, "timeout": "8s",
	}, archive)
	assertHotConfigPreserved(t, disabled, enabled)
}

// Remove only the new archive exporter and its pipeline reference before comparing the entire configuration.
func assertHotConfigPreserved(t *testing.T, disabled, enabled map[string]interface{}) {
	t.Helper()
	delete(enabled["exporters"].(map[string]interface{}), "stslogarchive/logs")
	pipelines := enabled["service"].(map[string]interface{})["pipelines"].(map[string]interface{})
	logs := pipelines["logs/clickhouse"].(map[string]interface{})
	exporters := logs["exporters"].([]interface{})
	require.Equal(t, []interface{}{"clickhousests/logs", "stslogarchive/logs"}, exporters)
	logs["exporters"] = exporters[:1]
	assert.Equal(t, disabled, enabled)
}

func TestLogArchiveDisabledByDefault(t *testing.T) {
	t.Parallel()
	config, _ := renderedLogsConfig(t, map[string]string{"global.features.experimentalOtelLogs": "false"})
	assert.NotContains(t, config["exporters"], "stslogarchive/logs")
	assert.NotContains(t, config["exporters"], "clickhousests/logs")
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
		{"prefix", "opentelemetry-collector.logArchive.prefix", "logs/../example", "prefix"},
		{"endpoint", "opentelemetry-collector.logArchive.endpoint", "https://user:password@example.com", "endpoint"},
		{"credentials", "opentelemetry-collector.logArchive.accessKey", "unsupported", "accessKey"},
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
