package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
)

var valuesChartBaseConfig = map[string]string{
	"stackstate.baseUrl":                      "https://example.com",
	"stackstate.license.key":                  "key",
	"stackstate.authentication.adminPassword": "password",
}

func TestValuesChartOutputRejected(t *testing.T) {
	t.Parallel()
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability", &helm.Options{
		ValuesFiles: []string{"values/full.yaml"},
		SetValues:   valuesChartBaseConfig,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "stackstate.baseUrl, stackstate.license.key and stackstate.authentication.adminPassword are no longer supported")
	require.Contains(t, err.Error(), "suse-observability-values chart")
	require.Contains(t, err.Error(), "migrate-to-global-mode.html")
}

func TestValuesChartOutputPartialAllowed(t *testing.T) {
	t.Parallel()
	for key, value := range valuesChartBaseConfig {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability", &helm.Options{
				ValuesFiles: []string{"values/full.yaml"},
				SetValues:   map[string]string{key: value},
			})
		})
	}
}
