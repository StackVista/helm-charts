package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	corev1 "k8s.io/api/core/v1"
)

func TestElasticsearchHeapFromMemoryRequest(t *testing.T) {
	tests := []struct {
		name       string
		values     map[string]string
		esJavaOpts string
	}{
		{
			name:       "default",
			esJavaOpts: "-Xmx3072m -Xms3072m -Des.allow_insecure_settings=true",
		},
		{
			name: "request-override",
			values: map[string]string{
				"global.suseObservability.sizing.profile": "trial",
				"resources.requests.memory":               "4000Mi",
			},
			esJavaOpts: "-Xmx2400m -Xms2400m -Des.allow_insecure_settings=true",
		},
		{
			name: "limit-only-override",
			values: map[string]string{
				"global.suseObservability.sizing.profile": "trial",
				"resources.limits.memory":                 "8Gi",
			},
			esJavaOpts: "-Xmx1500m -Xms1500m -Des.allow_insecure_settings=true",
		},
		{
			name: "decimal-gigabytes",
			values: map[string]string{
				"resources.requests.memory": "4G",
			},
			esJavaOpts: "-Xmx2288m -Xms2288m -Des.allow_insecure_settings=true",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output := helmtestutil.RenderHelmTemplateOptsNoError(t, "elasticsearch", &helm.Options{
				SetValues: test.values,
			})
			resources := helmtestutil.NewKubernetesResources(t, output)
			require.Len(t, resources.Statefulsets, 1)
			for _, statefulset := range resources.Statefulsets {
				assert.Contains(t, statefulset.Spec.Template.Spec.Containers[0].Env,
					corev1.EnvVar{Name: "ES_JAVA_OPTS", Value: test.esJavaOpts})
			}
		})
	}
}

func TestElasticsearchHeapRejectsMemoryRequestTooSmall(t *testing.T) {
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "elasticsearch", &helm.Options{
		SetValues: map[string]string{
			"resources.requests.memory": "1Mi",
		},
	})
	require.ErrorContains(t, err, "is too small to derive a Java heap")
}
