package test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
)

const nodeAgentDaemonSet = "suse-observability-agent-node-agent"

func containerNames(resources helmtestutil.KubernetesResources, daemonSet string) []string {
	var names []string
	for _, container := range resources.DaemonSets[daemonSet].Spec.Template.Spec.Containers {
		names = append(names, container.Name)
	}
	return names
}

func volumeNames(resources helmtestutil.KubernetesResources, daemonSet string) []string {
	var names []string
	for _, volume := range resources.DaemonSets[daemonSet].Spec.Template.Spec.Volumes {
		names = append(names, volume.Name)
	}
	return names
}

func TestNodeCollectorDisabledKeepsCoreAgent(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-disabled.yaml")

	assert.Equal(t, []string{"node-agent", "process-agent"}, containerNames(resources, nodeAgentDaemonSet))
	assert.Subset(t, volumeNames(resources, nodeAgentDaemonSet), []string{"kubelet", "nfs"})
	_, ok := resources.Services[nodeAgentDaemonSet]
	assert.True(t, ok, "node agent service was not found")
}

func TestNodeCollectorReplacesCoreAgent(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")

	_, ok := resources.DaemonSets[nodeCollectorName]
	require.True(t, ok, "node collector daemon set was not found")
	assert.Equal(t, []string{"process-agent"}, containerNames(resources, nodeAgentDaemonSet))
	assert.NotContains(t, volumeNames(resources, nodeAgentDaemonSet), "kubelet")
	assert.NotContains(t, volumeNames(resources, nodeAgentDaemonSet), "nfs")
	_, ok = resources.Services[nodeAgentDaemonSet]
	assert.False(t, ok, "node agent service has no backend without the core agent")
}

// The cluster agent check exists only for the core agent, its only client on the nodes.
func TestNodeCollectorWithoutClusterAgent(t *testing.T) {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", "values/node-collector-enabled.yaml", "values/node-collector-without-cluster-agent.yaml")
	resources := helmtestutil.NewKubernetesResources(t, output)

	assert.Equal(t, []string{"process-agent"}, containerNames(resources, nodeAgentDaemonSet))
}

func TestNodeCollectorWithoutProcessAgent(t *testing.T) {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", "values/node-collector-enabled.yaml", "values/node-collector-without-process-agent.yaml")
	resources := helmtestutil.NewKubernetesResources(t, output)

	_, ok := resources.DaemonSets[nodeAgentDaemonSet]
	assert.False(t, ok, "node agent daemon set has no containers left")
	_, ok = resources.DaemonSets[nodeCollectorName]
	assert.True(t, ok, "node collector daemon set was not found")
}
