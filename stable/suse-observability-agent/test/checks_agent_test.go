package test

import (
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	corev1 "k8s.io/api/core/v1"
)

const checksAgentName = "suse-observability-agent-checks-agent"

var checksAgentOverride = map[string]string{
	"checksAgent.config.override[0].name": "conf.yaml",
	"checksAgent.config.override[0].path": "/etc/stackstate-agent/conf.d/zabbix.d",
	"checksAgent.config.override[0].data": "init_config:\ninstances:\n  - url: http://zabbix",
}

func envNames(env []corev1.EnvVar) []string {
	names := make([]string, 0, len(env))
	for _, e := range env {
		names = append(names, e.Name)
	}
	return names
}

func TestChecksAgentDisabledByDefault(t *testing.T) {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml")
	resources := helmtestutil.NewKubernetesResources(t, output)

	assert.NotContains(t, resources.Deployments, checksAgentName)
	assert.NotContains(t, resources.ConfigMaps, checksAgentName)
	assert.NotContains(t, resources.ServiceAccounts, checksAgentName)
	assert.NotContains(t, resources.ClusterRoleBindings, checksAgentName)
	assert.NotContains(t, resources.Pdbs, checksAgentName)
}

func TestChecksAgentRunsItsOwnChecksWithoutClusterChecks(t *testing.T) {
	values := map[string]string{"checksAgent.enabled": "true"}
	for k, v := range checksAgentOverride {
		values[k] = v
	}
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml"},
		SetValues:   values,
	})
	resources := helmtestutil.NewKubernetesResources(t, output)

	deployment, ok := resources.Deployments[checksAgentName]
	require.True(t, ok, "checks agent deployment should exist")
	assert.Contains(t, resources.ConfigMaps, checksAgentName)

	env := deployment.Spec.Template.Spec.Containers[0].Env
	names := envNames(env)
	assert.NotContains(t, names, "STS_EXTRA_CONFIG_PROVIDERS")
	assert.NotContains(t, names, "STS_CLUSTER_AGENT_KUBERNETES_SERVICE_NAME")
	assert.NotContains(t, names, "STS_CLUSTER_AGENT_AUTH_TOKEN")
	assert.Contains(t, env, corev1.EnvVar{Name: "STS_CLUSTER_AGENT_ENABLED", Value: "false"})
}

func TestNodeAgentHasNoEndpointsChecksProvider(t *testing.T) {
	values := map[string]string{"checksAgent.enabled": "true"}
	for k, v := range checksAgentOverride {
		values[k] = v
	}
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml"},
		SetValues:   values,
	})
	resources := helmtestutil.NewKubernetesResources(t, output)

	daemonSet, ok := resources.DaemonSets[fullNodeAgentName]
	require.True(t, ok, "node agent daemonset should exist")
	for _, container := range daemonSet.Spec.Template.Spec.Containers {
		assert.NotContains(t, envNames(container.Env), "STS_EXTRA_CONFIG_PROVIDERS", container.Name)
	}
}

func TestChecksAgentWithoutClusterAgentRenders(t *testing.T) {
	values := map[string]string{"checksAgent.enabled": "true"}
	for k, v := range checksAgentOverride {
		values[k] = v
	}
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/cluster-agent-disabled.yaml", "values/node-agent-disabled.yaml"},
		SetValues:   values,
	})
	resources := helmtestutil.NewKubernetesResources(t, output)

	assert.Contains(t, resources.Deployments, checksAgentName)
	assert.NotContains(t, resources.Deployments, "suse-observability-agent-cluster-agent")
}

func TestClusterAgentDispatchesNoClusterChecks(t *testing.T) {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", "values/checks-agent-enabled.yaml")
	resources := helmtestutil.NewKubernetesResources(t, output)

	deployment, ok := resources.Deployments["suse-observability-agent-cluster-agent"]
	require.True(t, ok, "cluster agent deployment should exist")
	names := envNames(deployment.Spec.Template.Spec.Containers[0].Env)
	assert.NotContains(t, names, "STS_CLUSTER_CHECKS_ENABLED")
	assert.NotContains(t, names, "STS_EXTRA_CONFIG_PROVIDERS")
	assert.NotContains(t, names, "STS_EXTRA_LISTENERS")
}

func TestChecksAgentOverrideWhileDisabledIsRejected(t *testing.T) {
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml"},
		SetValues:   checksAgentOverride,
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "checksAgent.config.override configures checks, but checksAgent.enabled is false")
	assert.Contains(t, err.Error(), "Set checksAgent.enabled to true")
}

func TestKubeStateMetricsClusterCheckIsRejected(t *testing.T) {
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml"},
		SetValues:   map[string]string{"clusterAgent.collection.kubeStateMetrics.clusterCheck": "true"},
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "clusterAgent.collection.kubeStateMetrics.clusterCheck is no longer supported")
}

func TestClusterAgentOverrideWithClusterCheckIsRejected(t *testing.T) {
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml"},
		SetValues: map[string]string{
			"clusterAgent.config.override[0].name": "conf.yaml",
			"clusterAgent.config.override[0].path": "/etc/stackstate-agent/conf.d/http_check.d",
			"clusterAgent.config.override[0].data": "cluster_check: true\ninit_config:\ninstances:\n  - url: http://example",
		},
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "sets cluster_check: true")
}

func TestClusterAgentOverrideWithoutClusterCheckIsAllowed(t *testing.T) {
	helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml"},
		SetValues: map[string]string{
			"clusterAgent.config.override[0].name": "conf.yaml",
			"clusterAgent.config.override[0].path": "/etc/stackstate-agent/conf.d/http_check.d",
			"clusterAgent.config.override[0].data": "init_config:\ninstances:\n  - url: http://example\n    cluster_check_hint: true",
		},
	})
}
