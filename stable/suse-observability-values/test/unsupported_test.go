package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/require"
)

func TestValuesChartIsUnsupported(t *testing.T) {
	_, err := helm.RenderTemplateE(t, &helm.Options{SetValues: map[string]string{
		"license": "key", "baseUrl": "https://example.com", "sizing.profile": "150-ha",
	}}, "..", "suse-observability-values", nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "The suse-observability-values chart is no longer supported")
	require.Contains(t, err.Error(), "migrate-to-global-mode.html")
}
