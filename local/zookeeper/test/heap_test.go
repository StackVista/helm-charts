package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	corev1 "k8s.io/api/core/v1"
)

func TestZookeeperHeapFromMemoryLimit(t *testing.T) {
	tests := []struct {
		name   string
		values map[string]string
		heap   string
	}{
		{
			name: "default",
			heap: "400",
		},
		{
			name: "profile-4000-ha",
			values: map[string]string{
				"global.suseObservability.sizing.profile": "4000-ha",
			},
			heap: "512",
		},
		{
			name: "limit-override",
			values: map[string]string{
				"global.suseObservability.sizing.profile": "150-ha",
				"resources.limits.memory":                 "2Gi",
			},
			heap: "1280",
		},
		{
			name: "request-only-override",
			values: map[string]string{
				"global.suseObservability.sizing.profile": "150-ha",
				"resources.requests.memory":               "512Mi",
			},
			heap: "400",
		},
		{
			name: "explicit-heap",
			values: map[string]string{
				"heapSize": "256",
			},
			heap: "256",
		},
		{
			name: "explicit-heap-with-small-limit",
			values: map[string]string{
				"heapSize":                "256",
				"resources.limits.memory": "1Mi",
			},
			heap: "256",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output := helmtestutil.RenderHelmTemplateOptsNoError(t, "zookeeper", &helm.Options{
				SetValues: test.values,
			})
			resources := helmtestutil.NewKubernetesResources(t, output)
			require.Len(t, resources.Statefulsets, 1)
			for _, statefulset := range resources.Statefulsets {
				assert.Contains(t, statefulset.Spec.Template.Spec.Containers[0].Env,
					corev1.EnvVar{Name: "ZK_SERVER_HEAP", Value: test.heap})
			}
		})
	}
}

func TestZookeeperHeapRejectsMemoryLimitTooSmall(t *testing.T) {
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "zookeeper", &helm.Options{
		SetValues: map[string]string{
			"resources.limits.memory": "1Mi",
		},
	})
	require.ErrorContains(t, err, "is too small to derive a Java heap")
}
