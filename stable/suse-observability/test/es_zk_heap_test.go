package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	corev1 "k8s.io/api/core/v1"
)

const (
	esStatefulSet = "suse-observability-elasticsearch-master"
	zkStatefulSet = "suse-observability-zookeeper"
)

func renderHeapEnv(t *testing.T, values map[string]string) (es, zk []corev1.EnvVar) {
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability", &helm.Options{
		ValuesFiles: []string{"values/global_sizing_trial.yaml"},
		SetValues:   values,
	})
	resources := helmtestutil.NewKubernetesResources(t, output)
	esSts, ok := resources.Statefulsets[esStatefulSet]
	require.True(t, ok)
	zkSts, ok := resources.Statefulsets[zkStatefulSet]
	require.True(t, ok)
	return esSts.Spec.Template.Spec.Containers[0].Env, zkSts.Spec.Template.Spec.Containers[0].Env
}

func TestElasticsearchAndZookeeperHeapBySizingProfile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		profile string
		esHeap  string
		zkHeap  string
	}{
		{"trial", "1500m", "400"},
		{"10-nonha", "1500m", "400"},
		{"20-nonha", "1800m", "400"},
		{"50-nonha", "2457m", "400"},
		{"100-nonha", "3072m", "400"},
		{"150-ha", "3072m", "400"},
		{"250-ha", "3072m", "400"},
		{"500-ha", "3072m", "400"},
		{"4000-ha", "3072m", "512"},
	}

	for _, test := range tests {
		t.Run(test.profile, func(t *testing.T) {
			es, zk := renderHeapEnv(t, map[string]string{"global.suseObservability.sizing.profile": test.profile})
			assert.Contains(t, es, corev1.EnvVar{Name: "ES_JAVA_OPTS",
				Value: "-Xmx" + test.esHeap + " -Xms" + test.esHeap + " -Des.allow_insecure_settings=true"})
			assert.Contains(t, zk, corev1.EnvVar{Name: "ZK_SERVER_HEAP", Value: test.zkHeap})
		})
	}
}

func TestElasticsearchHeapFollowsResources(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		values     map[string]string
		esJavaOpts string
	}{
		{
			name:       "memory-request",
			values:     map[string]string{"elasticsearch.resources.requests.memory": "10Gi"},
			esJavaOpts: "-Xmx6144m -Xms6144m -Des.allow_insecure_settings=true",
		},
		{
			name: "explicit-opts",
			values: map[string]string{
				"elasticsearch.resources.requests.memory": "10Gi",
				"elasticsearch.esJavaOpts":                "-Xmx4g -Xms4g",
			},
			esJavaOpts: "-Xmx4g -Xms4g -Des.allow_insecure_settings=true",
		},
		{
			name: "explicit-opts-with-flag",
			values: map[string]string{
				"elasticsearch.esJavaOpts": "-Xmx4g -Xms4g -Des.allow_insecure_settings=true",
			},
			esJavaOpts: "-Xmx4g -Xms4g -Des.allow_insecure_settings=true",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.values["global.suseObservability.sizing.profile"] = "150-ha"
			es, _ := renderHeapEnv(t, test.values)
			assert.Contains(t, es, corev1.EnvVar{Name: "ES_JAVA_OPTS", Value: test.esJavaOpts})
		})
	}
}

func TestZookeeperHeapIgnoresCarriedForwardDefault(t *testing.T) {
	t.Parallel()

	_, zk := renderHeapEnv(t, map[string]string{
		"global.suseObservability.sizing.profile": "4000-ha",
		"zookeeper.heapSize":                      "400",
	})
	assert.Contains(t, zk, corev1.EnvVar{Name: "ZK_SERVER_HEAP", Value: "512"})
}

func TestZookeeperHeapFollowsResources(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		values map[string]string
		heap   string
	}{
		{
			name:   "memory-limit",
			values: map[string]string{"zookeeper.resources.limits.memory": "1Gi"},
			heap:   "640",
		},
		{
			name: "explicit-heap",
			values: map[string]string{
				"zookeeper.resources.limits.memory": "1Gi",
				"zookeeper.heapSize":                "300",
			},
			heap: "300",
		},
		{
			name: "carried-forward-default",
			values: map[string]string{
				"zookeeper.resources.limits.memory": "1Gi",
				"zookeeper.heapSize":                "400",
			},
			heap: "640",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.values["global.suseObservability.sizing.profile"] = "150-ha"
			_, zk := renderHeapEnv(t, test.values)
			assert.Contains(t, zk, corev1.EnvVar{Name: "ZK_SERVER_HEAP", Value: test.heap})
		})
	}
}
