package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/require"
)

func TestSizingProfileRequired(t *testing.T) {
	t.Parallel()

	cases := map[string]*helm.Options{
		"no values": {},
		"global mode without profile": {SetValues: map[string]string{
			"global.suseObservability.license":       "key",
			"global.suseObservability.baseUrl":       "https://example.com",
			"global.suseObservability.adminPassword": "password",
		}},
		"global.suseObservability null": {SetValues: map[string]string{"global.suseObservability": "null"}},
		"full values with profile cleared": {
			ValuesFiles: []string{"values/full.yaml"},
			SetValues:   map[string]string{"global.suseObservability.sizing.profile": ""},
		},
	}

	for name, options := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := helm.RenderTemplateE(t, options, "..", "suse-observability", nil)
			require.Error(t, err)
			require.Contains(t, err.Error(), "global.suseObservability.sizing.profile is required")
			require.Contains(t, err.Error(), "migrate-to-global-mode.html")
		})
	}
}
