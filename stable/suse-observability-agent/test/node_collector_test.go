package test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	"sigs.k8s.io/yaml"
)

const nodeCollectorName = "suse-observability-agent-node-collector"

type nodeCollectorConfig struct {
	Receivers  map[string]any `json:"receivers"`
	Processors map[string]any `json:"processors"`
	Exporters  map[string]any `json:"exporters"`
	Extensions map[string]any `json:"extensions"`
	Service    struct {
		Extensions []string `json:"extensions"`
		Pipelines  map[string]struct {
			Receivers  []string `json:"receivers"`
			Processors []string `json:"processors"`
			Exporters  []string `json:"exporters"`
		} `json:"pipelines"`
	} `json:"service"`
}

func renderNodeCollector(t *testing.T, valuesFile string) helmtestutil.KubernetesResources {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", valuesFile)
	return helmtestutil.NewKubernetesResources(t, output)
}

func nodeCollectorConfigFrom(t *testing.T, resources helmtestutil.KubernetesResources) nodeCollectorConfig {
	configMap, ok := resources.ConfigMaps[nodeCollectorName+"-config"]
	require.True(t, ok, "node collector config map was not found")
	var config nodeCollectorConfig
	require.NoError(t, yaml.Unmarshal([]byte(configMap.Data["config.yaml"]), &config))
	return config
}

func TestNodeCollectorKubernetesStateMetrics(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-kubernetes-state.yaml")

	configMap, ok := resources.ConfigMaps["suse-observability-agent-k8s-resource-collector-config"]
	require.True(t, ok, "k8s-resource collector config map was not found")
	configData := configMap.Data["config.yaml"]
	assert.Contains(t, configData, "stsksm:")
	assert.Contains(t, configData, "metrics/kubernetes-state")
	assert.Contains(t, configData, "receivers: [stsksm]")
}

func TestNodeCollectorEnabled(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")

	daemonSet, ok := resources.DaemonSets[nodeCollectorName]
	require.True(t, ok, "node collector daemon set was not found")
	_, ok = resources.ServiceAccounts[nodeCollectorName]
	assert.True(t, ok, "node collector service account was not found")
	_, ok = resources.ClusterRoles[nodeCollectorName]
	assert.True(t, ok, "node collector cluster role was not found")
	_, ok = resources.ClusterRoleBindings[nodeCollectorName]
	assert.True(t, ok, "node collector cluster role binding was not found")
	_, ok = resources.Services[nodeCollectorName]
	assert.True(t, ok, "node collector service was not found")

	spec := daemonSet.Spec.Template.Spec
	assert.True(t, spec.HostNetwork)
	assert.False(t, spec.HostPID)
	assert.Equal(t, "ClusterFirstWithHostNet", string(spec.DNSPolicy))

	container := spec.Containers[0]
	assert.Contains(t, container.Image, "sts-opentelemetry-collector")
	require.NotNil(t, container.SecurityContext)
	require.NotNil(t, container.SecurityContext.RunAsNonRoot)
	assert.True(t, *container.SecurityContext.RunAsNonRoot)
	assert.Nil(t, container.SecurityContext.RunAsUser)

	env := map[string]string{}
	for _, variable := range container.Env {
		switch {
		case variable.ValueFrom != nil && variable.ValueFrom.FieldRef != nil:
			env[variable.Name] = variable.ValueFrom.FieldRef.FieldPath
		default:
			env[variable.Name] = variable.Value
		}
	}
	assert.Equal(t, "spec.nodeName", env["KUBE_NODE_NAME"])
	assert.Equal(t, "status.hostIP", env["KUBE_NODE_IP"])
	assert.Equal(t, "test-cluster", env["K8S_CLUSTER_NAME"])
	assert.Equal(t, "https://my-suse-observability-instance.com/receiver/stsAgent/otel", env["PLATFORM_OTLP_ENDPOINT"])
	assert.Equal(t, "status.podIP", env["POD_IP"])
	assert.Equal(t, "460MiB", env["GOMEMLIMIT"])

	var hostfsMount *string
	for _, mount := range container.VolumeMounts {
		if mount.Name == "hostfs" {
			value := mount.MountPath
			hostfsMount = &value
		}
	}
	require.NotNil(t, hostfsMount)
	assert.Equal(t, "/hostfs", *hostfsMount)

	config := nodeCollectorConfigFrom(t, resources)
	for _, receiver := range []string{"kubeletstats", "prometheus/cadvisor", "prometheus/kubelet", "prometheus/probes", "prometheus/slis", "hostmetrics"} {
		assert.Contains(t, config.Receivers, receiver)
	}
	for _, processor := range []string{"memory_limiter", "k8sattributes", "transform/node-identity", "cumulativetodelta", "deltatorate", "transform/resource-compat", "transform/agent-v2-labels", "filter/drop-native", "batch"} {
		assert.Contains(t, config.Processors, processor)
	}
	assert.Contains(t, config.Exporters, "otlphttp/suse-observability")
	assert.Contains(t, config.Exporters, "debug")
	assert.Contains(t, config.Extensions, "pprof")
	assert.Contains(t, config.Service.Extensions, "pprof")
	assert.Equal(t, []string{"memory_limiter", "k8sattributes", "transform/node-identity", "cumulativetodelta", "deltatorate", "transform/resource-compat", "transform/agent-v2-labels", "filter/drop-native", "batch"},
		config.Service.Pipelines["metrics/native"].Processors)
	assert.Equal(t, []string{"otlphttp/suse-observability"}, config.Service.Pipelines["metrics/native"].Exporters)
	assert.Equal(t, []string{"otlphttp/suse-observability"}, config.Service.Pipelines["metrics/self"].Exporters)
	assert.Equal(t, "/hostfs", config.Receivers["hostmetrics"].(map[string]any)["root_path"])
	kubeletstats := config.Receivers["kubeletstats"].(map[string]any)
	assert.Contains(t, kubeletstats, "extra_metadata_labels")
	configData := resources.ConfigMaps[nodeCollectorName+"-config"].Data["config.yaml"]
	assert.Contains(t, configData, "container.image.name")
	assert.Contains(t, configData, "kube_app_name")
	assert.Contains(t, config.Processors["cumulativetodelta"], "include")
	assert.Contains(t, config.Processors["deltatorate"], "metrics")
}

func TestNodeCollectorDebugExporter(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-debug.yaml")
	config := nodeCollectorConfigFrom(t, resources)
	assert.Equal(t, []string{"otlphttp/suse-observability", "debug"}, config.Service.Pipelines["metrics/native"].Exporters)
	debug, ok := config.Exporters["debug"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "detailed", debug["verbosity"])
}

func assertNodeCollectorAbsent(t *testing.T, resources helmtestutil.KubernetesResources) {
	assert.NotContains(t, resources.DaemonSets, nodeCollectorName)
	assert.NotContains(t, resources.ConfigMaps, nodeCollectorName+"-config")
	assert.NotContains(t, resources.ServiceAccounts, nodeCollectorName)
	assert.NotContains(t, resources.ClusterRoles, nodeCollectorName)
	assert.NotContains(t, resources.ClusterRoleBindings, nodeCollectorName)
	assert.NotContains(t, resources.Services, nodeCollectorName)
	assert.NotContains(t, resources.Pdbs, nodeCollectorName)
}

func TestNodeCollectorDisabled(t *testing.T) {
	assertNodeCollectorAbsent(t, renderNodeCollector(t, "values/node-collector-disabled.yaml"))
}

func TestNodeCollectorDisabledByOtelMasterSwitch(t *testing.T) {
	assertNodeCollectorAbsent(t, renderNodeCollector(t, "values/node-collector-enabled-with-otel-disabled.yaml"))
}

func TestNodeCollectorDefaultOff(t *testing.T) {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml")
	assertNodeCollectorAbsent(t, helmtestutil.NewKubernetesResources(t, output))
}

func TestNodeCollectorRunAsRoot(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-run-as-root.yaml")
	daemonSet, ok := resources.DaemonSets[nodeCollectorName]
	require.True(t, ok)
	securityContext := daemonSet.Spec.Template.Spec.Containers[0].SecurityContext
	require.NotNil(t, securityContext)
	require.NotNil(t, securityContext.RunAsUser)
	assert.Equal(t, int64(0), *securityContext.RunAsUser)
	require.NotNil(t, securityContext.RunAsNonRoot)
	assert.False(t, *securityContext.RunAsNonRoot)
}

func TestNodeCollectorSCC(t *testing.T) {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", "values/node-collector-scc.yaml")
	assert.Contains(t, output, "kind: SecurityContextConstraints")
	assert.Contains(t, output, "system:serviceaccount:default:suse-observability-agent-node-collector")
	assert.True(t, strings.Contains(output, "allowHostDirVolumePlugin: true"))
}
