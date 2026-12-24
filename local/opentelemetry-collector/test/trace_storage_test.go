package test

import (
	"fmt"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	"go.yaml.in/yaml/v3"
)

func TestTraceStorageFollowsGlobalFlag(t *testing.T) {
	for _, mode := range []string{"deployment", "daemonset", "statefulset"} {
		for _, enabled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/enabled=%t", mode, enabled), func(t *testing.T) {
				output := helmtestutil.RenderHelmTemplateOptsNoError(t, releaseName, &helm.Options{
					ValuesFiles: []string{"values/default.yaml"},
					SetValues: map[string]string{
						"mode":                                 mode,
						"global.features.experimentalOtelLogs": fmt.Sprint(enabled),
					},
				})
				resources := helmtestutil.NewKubernetesResources(t, output)
				name := fullName
				switch mode {
				case "daemonset":
					name += "-agent"
				case "statefulset":
					name += "-statefulset"
				}
				var config struct {
					Exporters map[string]map[string]interface{} `yaml:"exporters"`
					Service   struct {
						Pipelines map[string]struct {
							Exporters []string `yaml:"exporters"`
						} `yaml:"pipelines"`
					} `yaml:"service"`
				}
				require.NoError(t, yaml.Unmarshal([]byte(resources.ConfigMaps[name].Data["relay"]), &config))
				exporter := config.Exporters["clickhousests"]
				require.NotEmpty(t, exporter)
				if enabled {
					assert.Equal(t, "typed_v1", exporter["trace_storage_format"])
					assert.NotContains(t, config.Exporters["clickhousests/logs"], "trace_storage_format",
						"the separate log exporter does not inherit the trace writer setting")
				} else {
					assert.NotContains(t, exporter, "trace_storage_format", "older collector images retain the legacy default")
				}
				assert.Equal(t, false, exporter["create_traces_table"])
				assert.Equal(t, false, exporter["create_resources_table"])
				assert.Equal(t, []string{"clickhousests"}, config.Service.Pipelines["traces/clickhouse"].Exporters,
					"exactly one writer consumes trace data in either mode")
			})
		}
	}
}
