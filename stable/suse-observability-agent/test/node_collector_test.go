package test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	corev1 "k8s.io/api/core/v1"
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
	for _, receiver := range []string{"kubeletstats", "prometheus/cadvisor", "prometheus/kubelet", "prometheus/probes", "prometheus/slis", "kubeletsummary", "hostmetrics", "filenr"} {
		assert.Contains(t, config.Receivers, receiver)
	}
	for _, processor := range []string{"memory_limiter", "transform/scrape-pod", "groupbyattrs/pod", "transform/pod-level", "k8simageid", "k8sattributes", "transform/node-identity", "cumulativetodelta", "transform/io-await", "metricsgeneration/io-await", "deltatorate", "transform/resource-compat", "transform/agent-v2-labels", "filter/contract", "batch"} {
		assert.Contains(t, config.Processors, processor)
	}
	assert.Contains(t, config.Exporters, "otlphttp/suse-observability")
	assert.Contains(t, config.Exporters, "debug")
	assert.Contains(t, config.Extensions, "pprof")
	assert.Contains(t, config.Service.Extensions, "pprof")
	assert.Equal(t, []string{"memory_limiter", "transform/scrape-pod", "groupbyattrs/pod", "transform/pod-level", "k8simageid", "k8sattributes", "transform/node-identity", "cumulativetodelta", "transform/io-await", "metricsgeneration/io-await", "deltatorate", "transform/resource-compat", "transform/agent-v2-labels", "filter/contract", "batch"},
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

// The collector needs no host PID namespace, root or process scraper.
func TestNodeCollectorRunsUnprivileged(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	spec := resources.DaemonSets[nodeCollectorName].Spec.Template.Spec
	assert.False(t, spec.HostPID)
	securityContext := spec.Containers[0].SecurityContext
	require.NotNil(t, securityContext)
	require.NotNil(t, securityContext.RunAsNonRoot)
	assert.True(t, *securityContext.RunAsNonRoot)
	scrapers := nodeCollectorConfigFrom(t, resources).Receivers["hostmetrics"].(map[string]any)["scrapers"].(map[string]any)
	assert.NotContains(t, scrapers, "process")
	assert.NotContains(t, scrapers, "processes")
}

// Like the other agent components that replace one, the collector is behind a global experimental feature.
func TestNodeCollectorNeedsExperimentalFeature(t *testing.T) {
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml"},
		SetValues:   map[string]string{"global.features.experimentalOtelNodeCollector": "false"},
	})
	assertNodeCollectorAbsent(t, helmtestutil.NewKubernetesResources(t, output))

	output = helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml"},
		SetValues:   map[string]string{"otel.enabled": "true", "global.features.experimentalOtelNodeCollector": "true"},
	})
	_, ok := helmtestutil.NewKubernetesResources(t, output).DaemonSets[nodeCollectorName]
	assert.True(t, ok, "otel.nodeCollector.enabled defaults to true, so the feature turns it on")
}

func nodeCollectorSCCRendered(output string) bool {
	for _, doc := range strings.Split(output, "\n---") {
		if strings.Contains(doc, "kind: SecurityContextConstraints") && strings.Contains(doc, "name: "+nodeCollectorName+"\n") {
			return true
		}
	}
	return false
}

func TestNodeCollectorSCCFollowsNodeAgent(t *testing.T) {
	for name, tc := range map[string]struct {
		set  map[string]string
		want bool
	}{
		"default":        {map[string]string{}, false},
		"node agent SCC": {map[string]string{"nodeAgent.scc.enabled": "true"}, true},
		"explicitly off": {map[string]string{"nodeAgent.scc.enabled": "true", "otel.nodeCollector.scc.enabled": "false"}, false},
		"explicitly on":  {map[string]string{"otel.nodeCollector.scc.enabled": "true"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
				ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml"}, SetValues: tc.set,
			})
			assert.Equal(t, tc.want, nodeCollectorSCCRendered(output))
		})
	}
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-scc.yaml"},
		SetValues:   map[string]string{"otel.nodeCollector.useHostNetwork": "false"},
	})
	assert.Contains(t, output, "allowHostNetwork: false")
	assert.Contains(t, output, "allowHostPorts: false")
}

func TestNodeCollectorSCC(t *testing.T) {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", "values/node-collector-scc.yaml")
	assert.Contains(t, output, "kind: SecurityContextConstraints")
	assert.Contains(t, output, "system:serviceaccount:default:suse-observability-agent-node-collector")
	assert.True(t, strings.Contains(output, "allowHostDirVolumePlugin: true"))
	// Host-network Pods' container ports are host ports, and the collector requests the RuntimeDefault seccomp profile.
	assert.Contains(t, output, "allowHostPorts: true")
	assert.Contains(t, output, "seccompProfiles:\n  - runtime/default")
}

// With the host network every port is a node port: none of the OTel defaults, and the self-metrics only on loopback.
func TestNodeCollectorPorts(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	config := nodeCollectorConfigFrom(t, resources)
	assert.Equal(t, "0.0.0.0:13134", config.Extensions["health_check"].(map[string]any)["endpoint"])
	telemetry := nodeCollectorTelemetryPrometheus(t, resources)
	assert.Equal(t, "127.0.0.1", telemetry["host"])
	assert.EqualValues(t, 18888, telemetry["port"])
	selfScrape := config.Receivers["prometheus/self"].(map[string]any)["config"].(map[string]any)["scrape_configs"].([]any)[0].(map[string]any)
	self := selfScrape["static_configs"].([]any)[0].(map[string]any)["targets"]
	assert.Equal(t, []any{"127.0.0.1:18888"}, self)

	pod := resources.DaemonSets[nodeCollectorName].Spec.Template
	require.Len(t, pod.Spec.Containers[0].Ports, 1)
	assert.Equal(t, int32(13134), pod.Spec.Containers[0].Ports[0].ContainerPort)
	for key := range pod.Annotations {
		assert.False(t, strings.HasPrefix(key, "ad.stackstate.com/"), "its OTLP self-metrics replace the annotation check: %s", key)
	}
	service := resources.Services[nodeCollectorName]
	require.Len(t, service.Spec.Ports, 1)
	assert.Equal(t, "health", service.Spec.Ports[0].TargetPort.String())

	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml"},
		SetValues:   map[string]string{"otel.nodeCollector.ports.health": "14000", "otel.nodeCollector.ports.metrics": "14001", "otel.nodeCollector.ports.pprof": "14002"},
	})
	config = nodeCollectorConfigFrom(t, helmtestutil.NewKubernetesResources(t, output))
	assert.Equal(t, "0.0.0.0:14000", config.Extensions["health_check"].(map[string]any)["endpoint"])
	assert.Equal(t, "127.0.0.1:14002", config.Extensions["pprof"].(map[string]any)["endpoint"])
}

func nodeCollectorTelemetryPrometheus(t *testing.T, resources helmtestutil.KubernetesResources) map[string]any {
	t.Helper()
	var raw map[string]any
	require.NoError(t, yaml.Unmarshal([]byte(resources.ConfigMaps[nodeCollectorName+"-config"].Data["config.yaml"]), &raw))
	readers := raw["service"].(map[string]any)["telemetry"].(map[string]any)["metrics"].(map[string]any)["readers"].([]any)
	return readers[0].(map[string]any)["pull"].(map[string]any)["exporter"].(map[string]any)["prometheus"].(map[string]any)
}

// The exporter follows the platform endpoint settings the other collectors use.
func TestNodeCollectorPlatformEndpoints(t *testing.T) {
	render := func(set map[string]string) (nodeCollectorConfig, map[string]string) {
		output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
			ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml"}, SetValues: set,
		})
		resources := helmtestutil.NewKubernetesResources(t, output)
		env := map[string]string{}
		for _, e := range resources.DaemonSets[nodeCollectorName].Spec.Template.Spec.Containers[0].Env {
			env[e.Name] = e.Value
		}
		return nodeCollectorConfigFrom(t, resources), env
	}

	config, _ := render(map[string]string{"otel.platformGrpcOtlpEndpoint": "otlp.example.com:443", "global.proxy.url": "http://proxy.example.com:3128"})
	assert.Contains(t, config.Exporters, "otlp/suse-observability")
	assert.NotContains(t, config.Exporters, "otlphttp/suse-observability")
	assert.NotContains(t, config.Exporters["otlp/suse-observability"], "proxy_url", "the gRPC exporter has no proxy_url")
	for name, pipeline := range config.Service.Pipelines {
		assert.Contains(t, pipeline.Exporters, "otlp/suse-observability", name)
	}

	config, _ = render(map[string]string{"otel.platformHttpOtlpEndpoint": "http://otlp.example.com:4318"})
	assert.Equal(t, true, config.Exporters["otlphttp/suse-observability"].(map[string]any)["tls"].(map[string]any)["insecure"])

	_, env := render(map[string]string{"global.url.fromSecret": "agent-url", "stackstate.url": ""})
	assert.Contains(t, env, "STS_URL")
	assert.Equal(t, "$(STS_URL)/otel", env["PLATFORM_OTLP_ENDPOINT"])
}

func nodeCollectorScrapes(config nodeCollectorConfig) map[string]map[string]any {
	scrapes := map[string]map[string]any{}
	for _, receiver := range []string{"prometheus/cadvisor", "prometheus/kubelet", "prometheus/probes", "prometheus/slis"} {
		scrapeConfigs := config.Receivers[receiver].(map[string]any)["config"].(map[string]any)["scrape_configs"].([]any)
		scrapes[receiver] = scrapeConfigs[0].(map[string]any)
	}
	return scrapes
}

func TestNodeCollectorKubeletTLS(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	assert.Equal(t, true, config.Receivers["kubeletstats"].(map[string]any)["insecure_skip_verify"])
	for receiver, scrape := range nodeCollectorScrapes(config) {
		tlsConfig := scrape["tls_config"].(map[string]any)
		assert.Equal(t, true, tlsConfig["insecure_skip_verify"], receiver)
		assert.Equal(t, "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt", tlsConfig["ca_file"], receiver)
	}

	config = nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-verify-kubelet-tls.yaml"))
	assert.Equal(t, false, config.Receivers["kubeletstats"].(map[string]any)["insecure_skip_verify"])
	for receiver, scrape := range nodeCollectorScrapes(config) {
		assert.Equal(t, false, scrape["tls_config"].(map[string]any)["insecure_skip_verify"], receiver)
	}
}

func kubeletCAFiles(config nodeCollectorConfig) map[string]any {
	files := map[string]any{}
	for _, receiver := range []string{"kubeletstats", "kubeletpodspec"} {
		files[receiver] = config.Receivers[receiver].(map[string]any)["ca_file"]
	}
	for receiver, scrape := range nodeCollectorScrapes(config) {
		files[receiver] = scrape["tls_config"].(map[string]any)["ca_file"]
	}
	return files
}

func kubeletCAVolume(t *testing.T, resources helmtestutil.KubernetesResources) (*corev1.Volume, *corev1.VolumeMount) {
	spec := resources.DaemonSets[nodeCollectorName].Spec.Template.Spec
	var volume *corev1.Volume
	var mount *corev1.VolumeMount
	for i := range spec.Volumes {
		if spec.Volumes[i].Name == "kubelet-ca" {
			volume = &spec.Volumes[i]
		}
	}
	for i := range spec.Containers[0].VolumeMounts {
		if spec.Containers[0].VolumeMounts[i].Name == "kubelet-ca" {
			mount = &spec.Containers[0].VolumeMounts[i]
		}
	}
	return volume, mount
}

// Every kubelet-facing receiver verifies against the same CA: the service account CA unless one is supplied.
func TestNodeCollectorKubeletCADefault(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	files := kubeletCAFiles(nodeCollectorConfigFrom(t, resources))
	assert.Len(t, files, 6)
	for receiver, file := range files {
		assert.Equal(t, "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt", file, receiver)
	}
	volume, mount := kubeletCAVolume(t, resources)
	assert.Nil(t, volume)
	assert.Nil(t, mount)
	assert.NotContains(t, resources.ConfigMaps[nodeCollectorName+"-config"].Data, "kubelet-ca.crt")
}

func TestNodeCollectorKubeletCASupplied(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values map[string]string
		files  []string
		check  func(t *testing.T, volume *corev1.Volume)
	}{
		{"configMap", map[string]string{"otel.nodeCollector.kubeletCA.configMapName": "kubelet-ca", "otel.nodeCollector.kubeletCA.key": "root.pem"}, nil, func(t *testing.T, volume *corev1.Volume) {
			require.NotNil(t, volume.ConfigMap)
			assert.Equal(t, "kubelet-ca", volume.ConfigMap.Name)
			assert.Equal(t, []corev1.KeyToPath{{Key: "root.pem", Path: "ca.crt"}}, volume.ConfigMap.Items)
		}},
		{"secret", map[string]string{"otel.nodeCollector.kubeletCA.secretName": "kubelet-ca"}, nil, func(t *testing.T, volume *corev1.Volume) {
			require.NotNil(t, volume.Secret)
			assert.Equal(t, "kubelet-ca", volume.Secret.SecretName)
			assert.Equal(t, []corev1.KeyToPath{{Key: "ca.crt", Path: "ca.crt"}}, volume.Secret.Items)
		}},
		{"pemData", nil, []string{"values/node-collector-kubelet-ca-pem.yaml"}, func(t *testing.T, volume *corev1.Volume) {
			require.NotNil(t, volume.ConfigMap)
			assert.Equal(t, nodeCollectorName+"-config", volume.ConfigMap.Name)
			assert.Equal(t, []corev1.KeyToPath{{Key: "kubelet-ca.crt", Path: "ca.crt"}}, volume.ConfigMap.Items)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
				ValuesFiles: append([]string{"values/minimal.yaml", "values/node-collector-enabled.yaml"}, tc.files...),
				SetValues:   tc.values,
			})
			resources := helmtestutil.NewKubernetesResources(t, output)
			for receiver, file := range kubeletCAFiles(nodeCollectorConfigFrom(t, resources)) {
				assert.Equal(t, "/etc/kubelet-ca/ca.crt", file, receiver)
			}
			volume, mount := kubeletCAVolume(t, resources)
			require.NotNil(t, volume)
			require.NotNil(t, mount)
			assert.Equal(t, "/etc/kubelet-ca", mount.MountPath)
			assert.True(t, mount.ReadOnly)
			tc.check(t, volume)
			data := resources.ConfigMaps[nodeCollectorName+"-config"].Data
			if tc.files != nil {
				assert.Contains(t, data["kubelet-ca.crt"], "-----BEGIN CERTIFICATE-----")
			} else {
				assert.NotContains(t, data, "kubelet-ca.crt")
			}
		})
	}
}

func TestNodeCollectorKubeletCAOneSource(t *testing.T) {
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml", "values/node-collector-kubelet-ca-pem.yaml"},
		SetValues:   map[string]string{"otel.nodeCollector.kubeletCA.secretName": "kubelet-ca"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "set only one of configMapName, secretName and pemData")
}

func TestNodeCollectorPprofOnLoopback(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	config := nodeCollectorConfigFrom(t, resources)
	assert.Equal(t, "127.0.0.1:11777", config.Extensions["pprof"].(map[string]any)["endpoint"])
	for _, port := range resources.DaemonSets[nodeCollectorName].Spec.Template.Spec.Containers[0].Ports {
		assert.NotEqual(t, int32(1777), port.ContainerPort)
	}

	config = nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-pprof-disabled.yaml"))
	assert.NotContains(t, config.Extensions, "pprof")
	assert.NotContains(t, config.Service.Extensions, "pprof")
}

func TestNodeCollectorTolerationsMatchNodeAgent(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	assert.Empty(t, resources.DaemonSets[nodeCollectorName].Spec.Template.Spec.Tolerations)
}

func TestNodeCollectorOptInMetrics(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	metrics := config.Receivers["kubeletstats"].(map[string]any)["metrics"].(map[string]any)
	assert.Equal(t, map[string]any{
		"k8s.pod.volume.usage":                   map[string]any{"enabled": true},
		"k8s.node.system_container.cpu.usage":    map[string]any{"enabled": true},
		"k8s.node.system_container.memory.usage": map[string]any{"enabled": true},
	}, metrics)
}

// Agent V2's kubelet check reports the kubelet and runtime system containers from the stats summary, CPU in
// nanocores, and the node filesystem's used bytes, all without Pod tags.
func TestNodeCollectorKubeletSystemContainers(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	statements := transformStatements(config, "transform/resource-compat")
	scale := indexOf(statements, any(`scale_metric(1000000000.0) where IsMatch(metric.name, "^kubernetes[.](kubelet|runtime)[.]cpu[.]usage$")`))
	require.GreaterOrEqual(t, scale, 0)
	for _, container := range []string{"kubelet", "runtime"} {
		cpu := indexOf(statements, any(`set(metric.name, "kubernetes.`+container+`.cpu.usage") where metric.name == "k8s.node.system_container.cpu.usage" and resource.attributes["k8s.node.system_container.name"] == "`+container+`"`))
		require.GreaterOrEqual(t, cpu, 0, container)
		assert.Less(t, cpu, scale, container)
		assert.Contains(t, statements, `set(metric.name, "kubernetes.`+container+`.memory.usage") where metric.name == "k8s.node.system_container.memory.usage" and resource.attributes["k8s.node.system_container.name"] == "`+container+`"`)
	}
	assert.Contains(t, statements, `set(metric.name, "kubernetes.node.filesystem.usage") where metric.name == "k8s.node.filesystem.usage"`)
	kept := contractAllowlist(t, config)
	host := hostSeriesPattern(t, config)
	for _, name := range []string{"kubernetes.kubelet.cpu.usage", "kubernetes.kubelet.memory.usage", "kubernetes.runtime.cpu.usage", "kubernetes.runtime.memory.usage", "kubernetes.node.filesystem.usage"} {
		assert.True(t, kept.MatchString(name), name)
		assert.True(t, host.MatchString(name), name)
	}
	for _, name := range []string{"k8s.node.system_container.cpu.usage", "kubernetes.node.filesystem.usage_pct", "kubernetes.kubelet.memory.rss"} {
		assert.False(t, kept.MatchString(name), name)
	}
}

// Agent V2 reports ephemeral storage per pod, from the kubelet summary's pod EphemeralStorage, which is what
// kubeletstats reports as k8s.pod.filesystem.usage.
func TestNodeCollectorEphemeralStoragePerPod(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	statements := transformStatements(config, "transform/resource-compat")
	assert.Contains(t, statements, `set(metric.name, "kubernetes.ephemeral_storage.usage") where metric.name == "k8s.pod.filesystem.usage"`)
	assert.NotContains(t, fmt.Sprint(statements), "k8s.container.ephemeral_storage.usage")
}

// Agent V2 submits these as monotonic counts, the increase per 40-second kubelet check run, whatever the scrape
// interval. Its runtime operation and error counters are gauges of the raw count.
func TestNodeCollectorKubeletCountersAsDeltas(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	deltas := config.Processors["cumulativetodelta"].(map[string]any)["include"].(map[string]any)["metrics"].([]any)
	rates := config.Processors["deltatorate"].(map[string]any)["metrics"].([]any)
	statements := transformStatements(config, "transform/resource-compat")
	scale := `scale_metric(40.0) where IsMatch(metric.name, "^kubernetes[.]kubelet[.](evictions|pleg[.]discard_events|cpu_manager[.]pinning_(errors|requests)_total)$")`
	require.Contains(t, statements, scale)
	pattern := regexp.MustCompile(strings.TrimSuffix(strings.TrimPrefix(scale, `scale_metric(40.0) where IsMatch(metric.name, "`), `")`))
	// The scrape keeps the exposition names so the counters stay sums through delta and rate conversion.
	for source, metric := range map[string]string{
		"kubelet_evictions":                          "kubernetes.kubelet.evictions",
		"kubelet_pleg_discard_events":                "kubernetes.kubelet.pleg.discard_events",
		"kubelet_cpu_manager_pinning_errors_total":   "kubernetes.kubelet.cpu_manager.pinning_errors_total",
		"kubelet_cpu_manager_pinning_requests_total": "kubernetes.kubelet.cpu_manager.pinning_requests_total",
	} {
		assert.Contains(t, deltas, source)
		assert.Contains(t, rates, source)
		rename := indexOf(statements, any(`set(metric.name, "`+metric+`") where metric.name == "`+source+`"`))
		require.GreaterOrEqual(t, rename, 0, source)
		assert.Less(t, rename, indexOf(statements, any(scale)), source)
		assert.True(t, pattern.MatchString(metric), metric)
		for _, rule := range relabelRules(nodeCollectorScrapes(config)["prometheus/kubelet"]) {
			assert.NotEqual(t, metric, rule["replacement"], "renaming at scrape time drops the counter type")
		}
	}
	for _, metric := range []string{"kubernetes.kubelet.runtime.operations", "kubernetes.kubelet.runtime.errors", "kubernetes.kubelet.pleg.last_seen", "kubernetes.kubelet.pod.start.duration.count"} {
		assert.NotContains(t, deltas, metric)
		assert.NotContains(t, rates, metric)
		assert.False(t, pattern.MatchString(metric), metric)
	}
}

func TestNodeCollectorKubeletHistogramSums(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	renames := map[string]any{}
	for _, rule := range nodeCollectorScrapes(config)["prometheus/kubelet"]["metric_relabel_configs"].([]any) {
		rule := rule.(map[string]any)
		renames[rule["regex"].(string)] = rule["replacement"]
	}
	statements := config.Processors["transform/resource-compat"].(map[string]any)["metric_statements"].([]any)[0].(map[string]any)["statements"].([]any)
	// Agent V2 reports histogram sums in microseconds.
	for source, name := range map[string]string{
		"kubelet_pod_start_duration_seconds_sum":          "kubernetes.kubelet.pod.start.duration.sum",
		"kubelet_pod_worker_duration_seconds_sum":         "kubernetes.kubelet.pod.worker.duration.sum",
		"kubelet_pod_worker_start_duration_seconds_sum":   "kubernetes.kubelet.pod.worker.start.duration.sum",
		"kubelet_runtime_operations_duration_seconds_sum": "kubernetes.kubelet.runtime.operations.duration.sum",
	} {
		assert.Equal(t, name, renames[source], source)
		assert.Contains(t, statements, `scale_metric(1000000.0) where metric.name == "`+name+`"`)
	}
}

// Agent V2's kubelet check sends histograms with send_histogram_buckets on: every finite bucket as a .count series
// with its upper_bound, and the total count with upper_bound none. It converts the latency histograms to
// microseconds, formatting the bounds with %f, and sends the others, in seconds, with the bounds unchanged.
var nodeCollectorKubeletHistograms = map[string]string{
	"kubelet_pod_start_duration_seconds":              "kubernetes.kubelet.pod.start.duration",
	"kubelet_pod_worker_duration_seconds":             "kubernetes.kubelet.pod.worker.duration",
	"kubelet_pod_worker_start_duration_seconds":       "kubernetes.kubelet.pod.worker.start.duration",
	"kubelet_runtime_operations_duration_seconds":     "kubernetes.kubelet.runtime.operations.duration",
	"kubelet_pleg_relist_duration_seconds":            "kubernetes.kubelet.pleg.relist_duration",
	"kubelet_pleg_relist_interval_seconds":            "kubernetes.kubelet.pleg.relist_interval",
	"apiserver_client_certificate_expiration_seconds": "kubernetes.apiserver.certificate.expiration",
	"rest_client_request_duration_seconds":            "kubernetes.rest.client.latency",
}

var nodeCollectorMicrosecondHistograms = []string{
	"kubernetes.kubelet.pod.start.duration", "kubernetes.kubelet.pod.worker.duration",
	"kubernetes.kubelet.pod.worker.start.duration", "kubernetes.kubelet.runtime.operations.duration",
}

func TestNodeCollectorKubeletHistogramBuckets(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	rules := relabelRules(nodeCollectorScrapes(config)["prometheus/kubelet"])
	renames := map[string]any{}
	renameAt := map[string]int{}
	for i, rule := range rules {
		if rule["target_label"] == "__name__" {
			renames[rule["regex"].(string)] = rule["replacement"]
			renameAt[rule["regex"].(string)] = i
		}
	}
	byBound := []string{"__name__", "le"}
	for source, name := range nodeCollectorKubeletHistograms {
		assert.Equal(t, name+".count", renames[source+"_(count|bucket)"], source)
		assert.Equal(t, name+".sum", renames[source+"_sum"], source)
		assert.True(t, relabelDrops(t, rules, byBound, source+"_bucket", "+Inf"), source)
		assert.False(t, relabelDrops(t, rules, byBound, source+"_bucket", "0.5"), source)
		assert.False(t, relabelDrops(t, rules, byBound, source+"_count", ""), source)
		total := -1
		for i, rule := range rules {
			if rule["target_label"] == "upper_bound" && regexp.MustCompile("^(?:"+rule["regex"].(string)+")$").MatchString(source+"_count") {
				assert.Equal(t, "none", rule["replacement"])
				assert.False(t, regexp.MustCompile("^(?:"+rule["regex"].(string)+")$").MatchString(source+"_bucket"))
				total = i
			}
		}
		require.GreaterOrEqual(t, total, 0, source)
		assert.Less(t, total, renameAt[source+"_(count|bucket)"], source)
	}

	statements := transformStatements(config, "transform/resource-compat")
	microseconds := `^kubernetes[.]kubelet[.](pod[.](start|worker|worker[.]start)|runtime[.]operations)[.]duration[.]count$`
	unchanged := `^kubernetes[.](kubelet[.]pleg[.]relist_(duration|interval)|apiserver[.]certificate[.]expiration|rest[.]client[.]latency)[.]count$`
	deleted := `^kubernetes[.](kubelet|apiserver|rest)[.].+[.]count$`
	converted := indexOf(statements, any(`set(attributes["upper_bound"], Format("%f", [Double(attributes["le"]) * 1000000.0])) where IsMatch(metric.name, "`+microseconds+`") and attributes["le"] != nil`))
	copied := indexOf(statements, any(`set(attributes["upper_bound"], attributes["le"]) where IsMatch(metric.name, "`+unchanged+`") and attributes["le"] != nil`))
	removed := indexOf(statements, any(`delete_key(attributes, "le") where IsMatch(metric.name, "`+deleted+`")`))
	require.GreaterOrEqual(t, converted, 0)
	require.GreaterOrEqual(t, copied, 0)
	assert.Less(t, converted, removed)
	assert.Less(t, copied, removed)
	for _, name := range nodeCollectorKubeletHistograms {
		inMicroseconds := false
		for _, other := range nodeCollectorMicrosecondHistograms {
			inMicroseconds = inMicroseconds || other == name
		}
		assert.Equal(t, inMicroseconds, regexp.MustCompile(microseconds).MatchString(name+".count"), name)
		assert.Equal(t, !inMicroseconds, regexp.MustCompile(unchanged).MatchString(name+".count"), name)
		assert.True(t, regexp.MustCompile(deleted).MatchString(name+".count"), name)
		assert.Equal(t, inMicroseconds, indexOf(statements, any(`scale_metric(1000000.0) where metric.name == "`+name+`.sum"`)) >= 0, name)
	}
}

// Agent V2's kubelet check sends the REST client request counter and the kubelet's Go runtime gauges as gauges of the
// raw value.
func TestNodeCollectorKubeletRawGauges(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	renames := map[string]any{}
	for _, rule := range relabelRules(nodeCollectorScrapes(config)["prometheus/kubelet"]) {
		if rule["target_label"] == "__name__" {
			renames[rule["regex"].(string)] = rule["replacement"]
		}
	}
	deltas := config.Processors["cumulativetodelta"].(map[string]any)["include"].(map[string]any)["metrics"].([]any)
	kept := contractAllowlist(t, config)
	host := hostSeriesPattern(t, config)
	for source, name := range map[string]string{
		"rest_client_requests_total": "kubernetes.rest.client.requests",
		"go_threads":                 "kubernetes.go_threads",
		"go_goroutines":              "kubernetes.go_goroutines",
	} {
		assert.Equal(t, name, renames[source], source)
		assert.NotContains(t, deltas, name)
		assert.True(t, kept.MatchString(name), name)
		assert.True(t, host.MatchString(name), name)
	}
	assert.False(t, host.MatchString("kubernetes.go_threadsX"))
}

// Agent V2's SLI provider renames the name label to sli_name and drops tags starting with type.
func TestNodeCollectorSLILabels(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	rules := relabelRules(nodeCollectorScrapes(config)["prometheus/slis"])
	copyAt, dropAt := -1, -1
	for i, rule := range rules {
		if fmt.Sprint(rule["source_labels"]) == "[name]" && rule["target_label"] == "sli_name" {
			assert.Nil(t, rule["regex"])
			assert.Nil(t, rule["replacement"])
			copyAt = i
		}
		if rule["action"] == "labeldrop" {
			dropAt = i
			drop := regexp.MustCompile("^(?:" + rule["regex"].(string) + ")$")
			for _, label := range []string{"name", "type", "types"} {
				assert.True(t, drop.MatchString(label), label)
			}
			for _, label := range []string{"sli_name", "status", "__name__"} {
				assert.False(t, drop.MatchString(label), label)
			}
		}
	}
	require.GreaterOrEqual(t, copyAt, 0)
	assert.Less(t, copyAt, dropAt)
}

func TestNodeCollectorContractAllowlist(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	kept := contractAllowlist(t, config)
	for _, name := range []string{"container.cpu.usage", "kubernetes.memory.limits", "kubernetes.kubelet.evictions", "kubernetes.kubelet.pod.start.duration.sum", "kubernetes.liveness_probe.failure.total", "container.memory.working_set"} {
		assert.True(t, kept.MatchString(name), name)
	}
	for _, name := range []string{"container.filesystem.usage", "container.cpu.time", "k8s.pod.cpu.usage", "system.cpu.time", "container_cpu_usage_seconds_total", "kubelet_pod_start_duration_seconds_sum", "kubernetesXcpuXusageXtotal"} {
		assert.False(t, kept.MatchString(name), name)
	}
}

// Agent V2's kubelet check scrapes /metrics and /metrics/slis by default, but reports container filesystem usage
// from the stats summary only when that is its source, which is Windows-only by default.
func TestNodeCollectorKubeletDefaultsOnly(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	kept := contractAllowlist(t, config)
	assert.False(t, kept.MatchString("kubernetes.filesystem.usage"))
	assert.NotContains(t, fmt.Sprint(transformStatements(config, "transform/resource-compat")), "kubernetes.filesystem.usage")
	for _, name := range []string{"kubernetes.kubelet.pleg.last_seen", "kubernetes.kubelet.pod.worker.duration.sum", "kubernetes.kubelet.runtime.operations", "kubernetes.kubelet.cpu_manager.pinning_requests_total", "kubernetes.slis.kubernetes_healthcheck"} {
		assert.True(t, kept.MatchString(name), name)
	}
}

// Current kubelets no longer register cAdvisor's load metrics, so there is no source for this row.
func TestNodeCollectorNoCPULoadAverage(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	assert.False(t, contractAllowlist(t, config).MatchString("kubernetes.cpu.load.10s.avg"))
	keep := relabelRules(nodeCollectorScrapes(config)["prometheus/cadvisor"])[0]["regex"].(string)
	assert.NotContains(t, keep, "container_cpu_load_average_10s")
	assert.NotContains(t, fmt.Sprint(transformStatements(config, "transform/resource-compat")), "kubernetes.cpu.load")
}

func TestNodeCollectorSettingsIgnoredWhenDisabled(t *testing.T) {
	baseline := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", "values/node-collector-disabled.yaml")
	withSettings := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", "values/node-collector-disabled.yaml", "values/node-collector-disabled-with-settings.yaml")
	assert.Equal(t, withoutRandomValues(baseline), withoutRandomValues(withSettings))
}

// The cluster agent token is random per render, and so are the checksums derived from it.
var randomRenderValues = regexp.MustCompile(`(?m)^(\s*(?:checksum/secret|STS_CLUSTER_AGENT_AUTH_TOKEN):).*$`)

func withoutRandomValues(output string) string {
	return randomRenderValues.ReplaceAllString(output, "$1")
}

func relabelRules(scrape map[string]any) []map[string]any {
	var rules []map[string]any
	for _, rule := range scrape["metric_relabel_configs"].([]any) {
		rules = append(rules, rule.(map[string]any))
	}
	return rules
}

func relabelDrops(t *testing.T, rules []map[string]any, labels []string, values ...string) bool {
	for _, rule := range rules {
		if rule["action"] != "drop" || len(rule["source_labels"].([]any)) != len(labels) {
			continue
		}
		matches := true
		for i, label := range rule["source_labels"].([]any) {
			matches = matches && label == labels[i]
		}
		if matches && regexp.MustCompile("^(?:"+rule["regex"].(string)+")$").MatchString(strings.Join(values, ";")) {
			return true
		}
	}
	return false
}

// Agent V2 reports cAdvisor container series per container and network series per pod.
func TestNodeCollectorCadvisorAggregatesDropped(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	rules := relabelRules(nodeCollectorScrapes(config)["prometheus/cadvisor"])
	byContainer := []string{"__name__", "container"}
	byPod := []string{"__name__", "pod"}

	assert.True(t, relabelDrops(t, rules, byContainer, "container_memory_cache", ""))
	assert.True(t, relabelDrops(t, rules, byContainer, "container_cpu_cfs_periods_total", "POD"))
	assert.False(t, relabelDrops(t, rules, byContainer, "container_memory_cache", "app"))
	assert.False(t, relabelDrops(t, rules, byContainer, "container_network_receive_bytes_total", ""))
	assert.True(t, relabelDrops(t, rules, byPod, "container_network_receive_bytes_total", ""))
	assert.False(t, relabelDrops(t, rules, byPod, "container_network_receive_bytes_total", "web-1"))

	var dropped []string
	for _, rule := range rules {
		if rule["action"] == "labeldrop" {
			dropped = append(dropped, rule["regex"].(string))
		}
	}
	assert.Equal(t, []string{"id|image|name"}, dropped)
}

func TestNodeCollectorScrapeOnlyLabelsRemoved(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	scrapes := nodeCollectorScrapes(config)
	assert.Contains(t, relabelRules(scrapes["prometheus/kubelet"]), map[string]any{"regex": "uid", "action": "labeldrop"})
	assert.Contains(t, relabelRules(scrapes["prometheus/probes"]), map[string]any{"regex": "pod_uid", "action": "labeldrop"})

	statements := config.Processors["transform/agent-v2-labels"].(map[string]any)["metric_statements"].([]any)[0].(map[string]any)["statements"].([]any)
	keep := statements[len(statements)-1].(string)
	require.True(t, strings.HasPrefix(keep, "keep_keys(attributes, ["), "the resource allowlist must be the last resource statement")
	for _, attribute := range []string{"server.address", "server.port", "url.scheme", "service.name", "service.instance.id", "container.id", "k8s.pod.start_time", "k8s.container.restart_count"} {
		assert.NotContains(t, keep, `"`+attribute+`"`)
	}
	for _, attribute := range []string{"cluster_name", "sts_host", "namespace", "pod_name", "container", "container_id", "k8s.cluster.name", "k8s.namespace.name", "k8s.pod.name", "k8s.pod.uid", "k8s.container.name"} {
		assert.Contains(t, keep, `"`+attribute+`"`)
	}
}

// Agent V2's container check names block devices by kernel name, as device and device_name.
func TestNodeCollectorContainerIODeviceNames(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	statements := transformStatements(config, "transform/resource-compat")
	assert.Contains(t, statements, `replace_pattern(attributes["device"], "^/dev/", "") where IsMatch(metric.name, "^container[.]io[.]")`)
	assert.Contains(t, statements, `set(attributes["device_name"], attributes["device"]) where IsMatch(metric.name, "^container[.]io[.]") and attributes["device"] != nil`)
	for _, rule := range relabelRules(nodeCollectorScrapes(config)["prometheus/cadvisor"]) {
		assert.NotEqual(t, "device", rule["target_label"])
	}
}

func transformStatements(config nodeCollectorConfig, processor string) []any {
	var statements []any
	for _, group := range config.Processors[processor].(map[string]any)["metric_statements"].([]any) {
		statements = append(statements, group.(map[string]any)["statements"].([]any)...)
	}
	return statements
}

// Agent V2's kubelet check sends kubernetes.network.* as rates.
func TestNodeCollectorPodNetworkRates(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	deltas := config.Processors["cumulativetodelta"].(map[string]any)["include"].(map[string]any)["metrics"].([]any)
	rates := config.Processors["deltatorate"].(map[string]any)["metrics"].([]any)
	statements := transformStatements(config, "transform/resource-compat")
	kept := contractAllowlist(t, config)
	for source, name := range map[string]string{
		"container_network_receive_bytes_total":            "kubernetes.network.rx_bytes",
		"container_network_transmit_bytes_total":           "kubernetes.network.tx_bytes",
		"container_network_receive_errors_total":           "kubernetes.network.rx_errors",
		"container_network_transmit_errors_total":          "kubernetes.network.tx_errors",
		"container_network_receive_packets_dropped_total":  "kubernetes.network.rx_dropped",
		"container_network_transmit_packets_dropped_total": "kubernetes.network.tx_dropped",
	} {
		assert.Contains(t, deltas, source)
		assert.Contains(t, rates, source)
		assert.Contains(t, statements, `set(metric.name, "`+name+`") where metric.name == "`+source+`"`)
		assert.True(t, kept.MatchString(name), name)
	}
}

// The tier-2 kubelet-check copies of container rows and the low-value container rows were dropped on
// 2026-12-11 (groups G15 and G16 of the node agent metrics contract); nothing produces them any more.
var droppedTier2Rows = []string{
	"kubernetes.cpu.cfs.periods", "kubernetes.cpu.cfs.throttled.periods", "kubernetes.cpu.cfs.throttled.seconds",
	"kubernetes.cpu.system.total", "kubernetes.cpu.usage.total", "kubernetes.cpu.user.total",
	"kubernetes.io.read_bytes", "kubernetes.io.write_bytes",
	"kubernetes.memory.cache", "kubernetes.memory.rss", "kubernetes.memory.swap", "kubernetes.memory.sw_limit",
	"kubernetes.memory.usage", "kubernetes.memory.usage_pct", "kubernetes.memory.working_set",
	"container.memory.limit", "container.memory.swap", "container.memory.page_faults", "container.memory.major_page_faults",
	"container.uptime", "container.net.rcvd", "container.net.rcvd.packets", "container.net.sent", "container.net.sent.packets",
}

func TestNodeCollectorDroppedTier2Rows(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	config := nodeCollectorConfigFrom(t, resources)
	kept := contractAllowlist(t, config)
	configData := resources.ConfigMaps[nodeCollectorName+"-config"].Data["config.yaml"]
	for _, name := range droppedTier2Rows {
		assert.False(t, kept.MatchString(name), name)
		assert.NotContains(t, configData, `"`+name+`"`, name)
	}
	for _, source := range []string{"container_cpu_system_seconds_total", "container_cpu_user_seconds_total", "container_memory_swap", "container_spec_memory_swap_limit_bytes", "container_network_receive_packets_total", "container_network_transmit_packets_total", "k8s.container.memory_limit_utilization", "sts.container_net"} {
		assert.NotContains(t, configData, source)
	}
}

// The kubelet dropped its network plugin metrics with dockershim, and the hostmetrics network and processes
// scrapers feed no row, so none of them is collected.
func TestNodeCollectorNeverSentRows(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	config := nodeCollectorConfigFrom(t, resources)
	configData := resources.ConfigMaps[nodeCollectorName+"-config"].Data["config.yaml"]
	kept := contractAllowlist(t, config)
	for _, name := range []string{"kubernetes.kubelet.network_plugin.latency.count", "kubernetes.kubelet.network_plugin.latency.sum"} {
		assert.False(t, kept.MatchString(name), name)
	}
	assert.NotContains(t, configData, "network_plugin")
	scrapers := config.Receivers["hostmetrics"].(map[string]any)["scrapers"].(map[string]any)
	assert.NotContains(t, scrapers, "network")
	assert.NotContains(t, scrapers, "processes")
}

func contractAllowlist(t *testing.T, config nodeCollectorConfig) *regexp.Regexp {
	conditions := config.Processors["filter/contract"].(map[string]any)["metrics"].(map[string]any)["metric"].([]any)
	require.Len(t, conditions, 1)
	match := regexp.MustCompile(`^not IsMatch\(metric\.name, "(.+)"\)$`).FindStringSubmatch(conditions[0].(string))
	require.Len(t, match, 2)
	return regexp.MustCompile(match[1])
}

func datapointDrops(config nodeCollectorConfig) []any {
	return config.Processors["filter/contract"].(map[string]any)["metrics"].(map[string]any)["datapoint"].([]any)
}

// Agent V2's container check reads these from the cgroup; cAdvisor exposes the same counters. Throttled time is
// sent in nanoseconds per second.
func TestNodeCollectorContainerCgroupRows(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	statements := transformStatements(config, "transform/resource-compat")
	for name, source := range map[string]string{
		"container.cpu.elapsed.periods":   "container_cpu_cfs_periods_total",
		"container.cpu.throttled.periods": "container_cpu_cfs_throttled_periods_total",
		"container.cpu.throttled":         "container_cpu_cfs_throttled_seconds_total",
		"container.memory.cache":          "container_memory_cache",
		"container.io.read":               "container_fs_reads_bytes_total",
		"container.io.write":              "container_fs_writes_bytes_total",
	} {
		assert.Contains(t, statements, `set(metric.name, "`+name+`") where metric.name == "`+source+`"`)
	}
	rename := indexOf(statements, `set(metric.name, "container.cpu.throttled") where metric.name == "container_cpu_cfs_throttled_seconds_total"`)
	require.GreaterOrEqual(t, rename, 0)
	assert.Less(t, rename, indexOf(statements, `scale_metric(1000000000.0) where metric.name == "container.cpu.throttled"`))
	assert.Contains(t, statements, `set(metric.name, "container.memory.kernel") where metric.name == "container_memory_kernel_usage"`)
	assert.Contains(t, statements, `set(metric.name, "container.pid.thread_count") where metric.name == "container_threads"`)
	assert.Contains(t, datapointDrops(config), `metric.name == "container.memory.kernel" and value_double == 0.0`)

	kept := contractAllowlist(t, config)
	for _, name := range []string{"container.cpu.elapsed.periods", "container.cpu.throttled", "container.cpu.throttled.periods", "container.memory.cache", "container.memory.kernel", "container.io.read", "container.io.write", "container.pid.thread_count"} {
		assert.True(t, kept.MatchString(name), name)
	}
	rules := relabelRules(nodeCollectorScrapes(config)["prometheus/cadvisor"])
	assert.True(t, relabelDrops(t, rules, []string{"__name__", "container"}, "container_threads", ""))
	assert.True(t, relabelDrops(t, rules, []string{"__name__", "container"}, "container_threads", "POD"))
	assert.False(t, relabelDrops(t, rules, []string{"__name__", "container"}, "container_threads", "app"))
}

// Agent V2's container check reads PSI, peak memory, the pids limit and the open file count from the cgroup and
// procfs; cAdvisor exposes the same values. PSI "some" time is sent in nanoseconds per second.
func TestNodeCollectorContainerPressureAndLimits(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	statements := transformStatements(config, "transform/resource-compat")
	deltas := config.Processors["cumulativetodelta"].(map[string]any)["include"].(map[string]any)["metrics"].([]any)
	rates := config.Processors["deltatorate"].(map[string]any)["metrics"].([]any)
	scale := indexOf(statements, any(`scale_metric(1000000000.0) where IsMatch(metric.name, "^container[.](cpu|io|memory)[.]partial_stall$")`))
	require.GreaterOrEqual(t, scale, 0)
	for _, resource := range []string{"cpu", "io", "memory"} {
		source := "container_pressure_" + resource + "_waiting_seconds_total"
		assert.Contains(t, deltas, source)
		assert.Contains(t, rates, source)
		rename := indexOf(statements, any(`set(metric.name, "container.`+resource+`.partial_stall") where metric.name == "`+source+`"`))
		require.GreaterOrEqual(t, rename, 0, source)
		assert.Less(t, rename, scale)
	}
	for name, source := range map[string]string{
		"container.pid.thread_limit":  "container_threads_max",
		"container.pid.open_files":    "container_file_descriptors",
		"container.memory.usage.peak": "container_memory_max_usage_bytes",
	} {
		assert.Contains(t, statements, `set(metric.name, "`+name+`") where metric.name == "`+source+`"`)
		assert.NotContains(t, deltas, source)
	}
	assert.Contains(t, datapointDrops(config), `metric.name == "container.pid.thread_limit" and value_double == 0.0`)
	assert.Contains(t, datapointDrops(config), `metric.name == "container.memory.usage.peak" and value_double == 0.0`)
	assert.NotContains(t, fmt.Sprint(statements), "_stalled_seconds_total")

	rules := relabelRules(nodeCollectorScrapes(config)["prometheus/cadvisor"])
	for _, source := range []string{"container_threads_max", "container_file_descriptors", "container_memory_max_usage_bytes", "container_pressure_io_waiting_seconds_total"} {
		assert.True(t, relabelDrops(t, rules, []string{"__name__", "container"}, source, ""), source)
		assert.True(t, relabelDrops(t, rules, []string{"__name__", "container"}, source, "POD"), source)
		assert.False(t, relabelDrops(t, rules, []string{"__name__", "container"}, source, "app"), source)
	}
	host := hostSeriesPattern(t, config)
	kept := contractAllowlist(t, config)
	for _, name := range nodeCollectorTier2["container"] {
		assert.True(t, kept.MatchString(name), name)
		assert.False(t, host.MatchString(name), name)
	}
}

// Agent V2's image_id is the full image reference from the container status, not only its digest.
func TestNodeCollectorImageIDFullReference(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	statements := transformStatements(config, "transform/agent-v2-labels")
	digests := indexOf(statements, `set(attributes["image_id"], attributes["container.image.repo_digests"][0]) where attributes["container.image.repo_digests"] != nil and Len(attributes["container.image.repo_digests"]) > 0`)
	imageID := indexOf(statements, `set(attributes["image_id"], attributes["container.image.id"]) where attributes["container.image.id"] != nil`)
	prefix := indexOf(statements, `replace_pattern(attributes["image_id"], "^docker-pullable://", "") where attributes["image_id"] != nil`)
	require.GreaterOrEqual(t, digests, 0)
	assert.Less(t, digests, imageID)
	assert.Less(t, imageID, prefix)
	assert.NotContains(t, fmt.Sprint(statements), "ExtractPatterns(attributes[\"container.image.repo_digests\"]")
	for _, statement := range statements {
		if strings.HasPrefix(statement.(string), "keep_keys(") {
			assert.NotContains(t, statement, `"container.image.id"`)
		}
	}
}

// k8sattributes emits container.image.tag only with its DontEmitV0K8sConventions gate off; the stable
// container.image.tags holds the same tag, "latest" when the image has none, as Agent V2's tagger.
func TestNodeCollectorImageTagFromStableAttribute(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	metadata := config.Processors["k8sattributes"].(map[string]any)["extract"].(map[string]any)["metadata"]
	assert.Contains(t, metadata, "container.image.tags")
	assert.NotContains(t, metadata, "container.image.tag")

	statements := transformStatements(config, "transform/agent-v2-labels")
	tags := indexOf(statements, `set(attributes["image_tag"], attributes["container.image.tags"][0]) where attributes["container.image.tags"] != nil and Len(attributes["container.image.tags"]) > 0`)
	podLevel := indexOf(statements, `delete_key(attributes, "container.image.tags") where attributes["sts.pod_level"] == true`)
	require.GreaterOrEqual(t, podLevel, 0)
	assert.Less(t, podLevel, tags)
	assert.Contains(t, statements, `set(attributes["image_tag"], attributes["container.image.tag"]) where attributes["container.image.tag"] != nil`, "the pod-spec receiver sets container.image.tag")
}

// The Agent V2 tagger gives a CronJob's Pods their Job as owner, plus kube_job and kube_cronjob, which the platform
// stores as job_name and cronjob.
func TestNodeCollectorJobOwnerLabels(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	statements := transformStatements(config, "transform/agent-v2-labels")
	ownerKind := `set(attributes["kube_ownerref_kind"], "job") where attributes["k8s.replicaset.name"] == nil and attributes["k8s.statefulset.name"] == nil and attributes["k8s.daemonset.name"] == nil and attributes["k8s.job.name"] != nil`
	require.Contains(t, statements, ownerKind)
	assert.NotContains(t, ownerKind, "k8s.cronjob.name")
	assert.Contains(t, statements, `set(attributes["kube_ownerref_name"], attributes["k8s.job.name"]) where attributes["k8s.replicaset.name"] == nil and attributes["k8s.statefulset.name"] == nil and attributes["k8s.daemonset.name"] == nil and attributes["k8s.job.name"] != nil`)
	assert.Contains(t, statements, `set(attributes["job_name"], attributes["k8s.job.name"]) where attributes["k8s.job.name"] != nil`)
	assert.Contains(t, statements, `set(attributes["cronjob"], attributes["k8s.cronjob.name"]) where attributes["k8s.cronjob.name"] != nil`)
	extract := config.Processors["k8sattributes"].(map[string]any)["extract"].(map[string]any)["metadata"]
	assert.Contains(t, extract, "k8s.job.name")
	assert.Contains(t, extract, "k8s.cronjob.name")
	keep := statements[indexOf(statements, `delete_key(attributes, "sts.pod_level")`):]
	for _, statement := range keep {
		if strings.HasPrefix(statement.(string), "keep_keys(") {
			for _, label := range []string{"job_name", "cronjob", "kube_ownerref_kind", "kube_ownerref_name"} {
				assert.Contains(t, statement, `"`+label+`"`)
			}
		}
	}
}

// Agent V2's kubelet and container checks skip network series of host-network Pods.
func TestNodeCollectorNoNetworkForHostNetworkPods(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	extract := config.Processors["k8sattributes"].(map[string]any)["extract"].(map[string]any)["metadata"]
	assert.Contains(t, extract, "k8s.pod.ip")
	assert.Contains(t, transformStatements(config, "transform/resource-compat"),
		`set(attributes["sts.host_network"], true) where IsMatch(metric.name, "^kubernetes[.]network[.]") and resource.attributes["k8s.pod.ip"] == "${env:KUBE_NODE_IP}"`)
	assert.Contains(t, datapointDrops(config), `attributes["sts.host_network"] == true`)
	assert.Contains(t, transformStatements(config, "transform/self-metrics"), `delete_key(attributes, "k8s.pod.ip")`)
	for _, statement := range transformStatements(config, "transform/agent-v2-labels") {
		if strings.HasPrefix(statement.(string), "keep_keys(") {
			assert.NotContains(t, statement, `"k8s.pod.ip"`)
		}
	}
}

// Agent V2's cpu, load, memory and io checks report host totals in percent, per CPU, MiB and kB/s, with no tagger tags.
func TestNodeCollectorSystemRows(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	config := nodeCollectorConfigFrom(t, resources)
	scrapers := config.Receivers["hostmetrics"].(map[string]any)["scrapers"].(map[string]any)
	assert.Equal(t, map[string]any{"system.cpu.utilization": map[string]any{"enabled": true}}, scrapers["cpu"].(map[string]any)["metrics"])
	assert.Equal(t, true, scrapers["load"].(map[string]any)["cpu_average"])
	memory := scrapers["memory"].(map[string]any)["metrics"].(map[string]any)
	for _, metric := range []string{"system.memory.limit", "system.linux.memory.available"} {
		assert.Equal(t, map[string]any{"enabled": true}, memory[metric], metric)
	}
	assert.Contains(t, resources.DaemonSets[nodeCollectorName].Spec.Template.Spec.Containers[0].Args, "--feature-gates=-receiver.hostmetricsreceiver.UseLinuxMemAvailable,metricsgeneration.MatchAttributes")

	deltas := config.Processors["cumulativetodelta"].(map[string]any)["include"].(map[string]any)["metrics"].([]any)
	rates := config.Processors["deltatorate"].(map[string]any)["metrics"].([]any)
	assert.Contains(t, deltas, "system.disk.io")
	assert.Contains(t, rates, "system.disk.io")

	statements := transformStatements(config, "transform/resource-compat")
	for _, statement := range []string{
		`copy_metric(name="system.cpu.user") where metric.name == "system.cpu.utilization"`,
		`set(metric.name, "system.load.norm.1") where metric.name == "system.cpu.load_average.1m"`,
		`copy_metric(name="system.mem.used") where metric.name == "system.memory.usage"`,
		`set(metric.name, "system.mem.total") where metric.name == "system.memory.limit"`,
		`set(metric.name, "system.mem.usable") where metric.name == "system.linux.memory.available"`,
		`copy_metric(name="system.swap.total") where metric.name == "system.paging.usage"`,
		`copy_metric(name="system.io.rkb_s") where metric.name == "system.disk.io"`,
		`set(value_double, 0.0) where metric.name == "system.cpu.user" and attributes["state"] != "user" and attributes["state"] != "nice"`,
		`set(value_double, 0.0) where metric.name == "system.cpu.system" and attributes["state"] != "system" and attributes["state"] != "interrupt" and attributes["state"] != "softirq"`,
		`set(value_double, 0.0) where metric.name == "system.mem.used" and attributes["state"] != "used" and attributes["state"] != "buffered" and attributes["state"] != "cached"`,
		`set(value_double, 0.0) where metric.name == "system.io.rkb_s" and attributes["direction"] != "read"`,
		`scale_metric(100.0) where IsMatch(metric.name, "^system[.]cpu[.](idle|iowait|stolen|system|user)$")`,
		`scale_metric(0.00000095367431640625) where IsMatch(metric.name, "^system[.](mem|swap)[.]")`,
		`scale_metric(0.0009765625) where IsMatch(metric.name, "^system[.]io[.][rw]kb_s$")`,
	} {
		assert.Contains(t, statements, statement)
	}
	toDouble := indexOf(statements, `set(value_double, Double(value_int)) where IsMatch(metric.name, "^system[.](mem|swap)[.]")`)
	require.GreaterOrEqual(t, toDouble, 0)
	assert.Less(t, toDouble, indexOf(statements, `set(value_double, 0.0) where metric.name == "system.mem.buffered" and attributes["state"] != "buffered"`))
	mean := indexOf(statements, `aggregate_on_attributes("mean", ["state"]) where IsMatch(metric.name, "^system[.]cpu[.](idle|iowait|stolen|system|user)$")`)
	sum := indexOf(statements, `aggregate_on_attributes("sum", []) where IsMatch(metric.name, "^system[.](cpu[.](idle|iowait|stolen|system|user)|mem[.](buffered|cached|used)|swap[.](free|total))$")`)
	require.GreaterOrEqual(t, mean, 0)
	assert.Less(t, mean, sum)
	assert.Contains(t, statements, `aggregate_on_attributes("sum", ["device", "device_name"]) where IsMatch(metric.name, "^system[.]io[.]([rw]kb_s|[rw]_s)$")`)

	assert.True(t, hostSeriesPattern(t, config).MatchString("system.mem.used"))

	kept := contractAllowlist(t, config)
	for _, name := range []string{"system.cpu.idle", "system.cpu.iowait", "system.cpu.system", "system.cpu.user", "system.load.norm.1", "system.load.norm.5", "system.load.norm.15", "system.mem.buffered", "system.mem.cached", "system.mem.total", "system.mem.usable", "system.mem.used", "system.swap.free", "system.swap.total", "system.io.rkb_s", "system.io.wkb_s"} {
		assert.True(t, kept.MatchString(name), name)
	}
	for _, name := range []string{"system.cpu.utilization", "system.memory.usage", "system.disk.io", "system.cpu.load_average.1m"} {
		assert.False(t, kept.MatchString(name), name)
	}
}

// Agent V2's cpu check reports steal time as a host-wide percentage, like the other CPU states.
func TestNodeCollectorCPUStolen(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	statements := transformStatements(config, "transform/resource-compat")
	copied := indexOf(statements, `copy_metric(name="system.cpu.stolen") where metric.name == "system.cpu.utilization"`)
	zeroed := indexOf(statements, `set(value_double, 0.0) where metric.name == "system.cpu.stolen" and attributes["state"] != "steal"`)
	require.GreaterOrEqual(t, copied, 0)
	assert.Less(t, copied, zeroed)
	for _, pattern := range []string{"^system[.]cpu[.](idle|iowait|stolen|system|user)$", "^system[.](cpu[.](idle|iowait|stolen|system|user)|mem[.](buffered|cached|used)|swap[.](free|total))$"} {
		assert.True(t, regexp.MustCompile(pattern).MatchString("system.cpu.stolen"))
	}
	assert.True(t, contractAllowlist(t, config).MatchString("system.cpu.stolen"))
	assert.True(t, hostSeriesPattern(t, config).MatchString("system.cpu.stolen"))
}

// Agent V2's disk check reports each partition by device, in KiB, with utilisation in percent and in_use as a
// fraction, and skips inode rows for filesystems that have no inodes.
func TestNodeCollectorDiskRows(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	config := nodeCollectorConfigFrom(t, resources)
	filesystem := config.Receivers["hostmetrics"].(map[string]any)["scrapers"].(map[string]any)["filesystem"].(map[string]any)
	assert.Equal(t, map[string]any{"system.filesystem.utilization": map[string]any{"enabled": true}}, filesystem["metrics"])
	assert.NotContains(t, filesystem, "include_virtual_filesystems")
	// gopsutil resolves /dev/mapper names through HOST_DEV; the node agent's container has no /dev/mapper.
	assert.Contains(t, resources.DaemonSets[nodeCollectorName].Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "HOST_DEV", Value: "/dev"})

	statements := transformStatements(config, "transform/resource-compat")
	disk := `"^system[.](disk[.](total|used|free|utilized|in_use)|fs[.]inodes[.](total|used|free))$"`
	counts := `"^system[.](disk|fs[.]inodes)[.](total|used|free)$"`
	ordered := []string{
		`copy_metric(name="system.disk.total") where metric.name == "system.filesystem.usage"`,
		`copy_metric(name="system.disk.in_use") where metric.name == "system.filesystem.utilization"`,
		`copy_metric(name="system.fs.inodes.free") where metric.name == "system.filesystem.inodes.usage"`,
		`set(value_double, Double(value_int)) where IsMatch(metric.name, ` + counts + `)`,
		`set(value_double, -1.0e18) where IsMatch(metric.name, "^system[.]fs[.]inodes[.]") and attributes["state"] == "used" and value_double == 0.0`,
		`set(value_double, 0.0) where metric.name == "system.fs.inodes.free" and attributes["state"] != "free" and value_double >= 0.0`,
		`replace_pattern(attributes["device_name"], "^.*/", "") where IsMatch(metric.name, ` + disk + `)`,
		`aggregate_on_attributes("sum", ["device", "device_name", "mountpoint"]) where IsMatch(metric.name, ` + counts + `)`,
		`aggregate_on_attributes("max", ["device", "device_name"]) where IsMatch(metric.name, ` + disk + `)`,
		`scale_metric(0.0009765625) where IsMatch(metric.name, "^system[.]disk[.](total|used|free)$")`,
	}
	for i, statement := range ordered {
		at := indexOf(statements, any(statement))
		require.GreaterOrEqual(t, at, 0, statement)
		if i > 0 {
			assert.Less(t, indexOf(statements, any(ordered[i-1])), at, statement)
		}
	}
	for _, statement := range []string{
		`copy_metric(name="system.disk.used") where metric.name == "system.filesystem.usage"`,
		`copy_metric(name="system.disk.free") where metric.name == "system.filesystem.usage"`,
		`copy_metric(name="system.disk.utilized") where metric.name == "system.filesystem.utilization"`,
		`copy_metric(name="system.fs.inodes.total") where metric.name == "system.filesystem.inodes.usage"`,
		`copy_metric(name="system.fs.inodes.used") where metric.name == "system.filesystem.inodes.usage"`,
		`set(value_double, 0.0) where metric.name == "system.disk.used" and attributes["state"] != "used"`,
		`set(value_double, 0.0) where metric.name == "system.disk.free" and attributes["state"] != "free"`,
		`set(value_double, 0.0) where metric.name == "system.fs.inodes.used" and attributes["state"] != "used"`,
		`scale_metric(100.0) where metric.name == "system.disk.utilized"`,
	} {
		assert.Contains(t, statements, statement)
	}
	assert.NotContains(t, statements, `set(value_double, 0.0) where metric.name == "system.disk.total" and attributes["state"] != "used"`)
	assert.Contains(t, datapointDrops(config), `IsMatch(metric.name, "^system[.]fs[.]inodes[.]") and value_double < 0.0`)

	kept := contractAllowlist(t, config)
	host := hostSeriesPattern(t, config)
	for _, name := range nodeCollectorTier2["disk"] {
		assert.True(t, kept.MatchString(name), name)
		assert.True(t, host.MatchString(name), name)
	}
	for _, name := range []string{"system.filesystem.usage", "system.filesystem.utilization", "system.filesystem.inodes.usage", "system.fs.inodes.in_use", "system.fs.inodes.utilized"} {
		assert.False(t, kept.MatchString(name), name)
	}
}

// Agent V2's io check reports IOPS as rates, utilisation in percent and the queue size as weighted IO time in ms per
// second divided by 1024, its gauges rounded to two decimals.
func TestNodeCollectorIORows(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	deltas := config.Processors["cumulativetodelta"].(map[string]any)["include"].(map[string]any)["metrics"].([]any)
	rates := config.Processors["deltatorate"].(map[string]any)["metrics"].([]any)
	for _, source := range []string{"system.disk.operations", "system.disk.weighted_io_time", "system.disk.io_time"} {
		assert.Contains(t, deltas, source)
		assert.Contains(t, rates, source)
	}
	statements := transformStatements(config, "transform/resource-compat")
	ordered := []string{
		`copy_metric(name="system.io.r_s") where metric.name == "system.disk.operations"`,
		`set(value_double, 0.0) where metric.name == "system.io.r_s" and attributes["direction"] != "read"`,
		`aggregate_on_attributes("sum", ["device", "device_name"]) where IsMatch(metric.name, "^system[.]io[.]([rw]kb_s|[rw]_s)$")`,
		`scale_metric(0.9765625) where metric.name == "system.io.avg_q_sz"`,
		`set(value_double, Double(Int(value_double * 100.0 + 0.5)) / 100.0) where IsMatch(metric.name, "^system[.]io[.](avg_q_sz|util|await|r_await|w_await)$")`,
	}
	for i, statement := range ordered {
		at := indexOf(statements, any(statement))
		require.GreaterOrEqual(t, at, 0, statement)
		if i > 0 {
			assert.Less(t, indexOf(statements, any(ordered[i-1])), at, statement)
		}
	}
	for _, statement := range []string{
		`copy_metric(name="system.io.w_s") where metric.name == "system.disk.operations"`,
		`set(value_double, 0.0) where metric.name == "system.io.w_s" and attributes["direction"] != "write"`,
		`set(metric.name, "system.io.avg_q_sz") where metric.name == "system.disk.weighted_io_time"`,
		`set(metric.name, "system.io.util") where metric.name == "system.disk.io_time"`,
		`scale_metric(100.0) where metric.name == "system.io.util"`,
	} {
		assert.Contains(t, statements, statement)
	}
	aggregate := regexp.MustCompile(`^system[.]io[.]([rw]kb_s|[rw]_s)$`)
	for _, name := range []string{"system.io.rkb_s", "system.io.wkb_s", "system.io.r_s", "system.io.w_s"} {
		assert.True(t, aggregate.MatchString(name), name)
	}
	assert.False(t, aggregate.MatchString("system.io.avg_q_sz"))

	kept := contractAllowlist(t, config)
	host := hostSeriesPattern(t, config)
	for _, name := range nodeCollectorTier2["io"] {
		assert.True(t, kept.MatchString(name), name)
		assert.True(t, host.MatchString(name), name)
	}
	for _, name := range []string{"sts.io.await.time", "sts.io.await.ops", "system.disk.operations", "system.disk.operation_time", "system.disk.io_time"} {
		assert.False(t, kept.MatchString(name), name)
	}
}

// Agent V2's uptime check and the hostmetrics system scraper both send whole seconds since boot as system.uptime.
func TestNodeCollectorUptime(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	assert.Contains(t, config.Receivers["hostmetrics"].(map[string]any)["scrapers"], "system")
	assert.True(t, contractAllowlist(t, config).MatchString("system.uptime"))
	assert.True(t, hostSeriesPattern(t, config).MatchString("system.uptime"))
	assert.NotContains(t, fmt.Sprint(transformStatements(config, "transform/resource-compat")), "system.uptime")
}

func hostSeriesPattern(t *testing.T, config nodeCollectorConfig) *regexp.Regexp {
	statement := regexp.MustCompile(`^delete_key\(resource\.attributes, "(cluster_name|k8s\.cluster\.name)"\) where IsMatch\(metric\.name, "(.+)"\)$`)
	patterns := map[string]string{}
	for _, s := range transformStatements(config, "transform/agent-v2-labels") {
		if m := statement.FindStringSubmatch(s.(string)); m != nil {
			patterns[m[1]] = m[2]
		}
	}
	require.Len(t, patterns, 2)
	require.Equal(t, patterns["cluster_name"], patterns["k8s.cluster.name"])
	return regexp.MustCompile(patterns["cluster_name"])
}

// Agent V2's host-level series carry no Pod tags and so no cluster_name, which vmagent turns into the RBAC scope.
// Series it tags with Pod tags (volume stats, container log usage, probes) keep the cluster labels.
func TestNodeCollectorHostSeriesWithoutCluster(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	host := hostSeriesPattern(t, config)
	kept := contractAllowlist(t, config)
	for _, name := range []string{
		"system.cpu.user", "system.mem.used", "system.io.rkb_s", "system.load.norm.1",
		"kubernetes.kubelet.evictions", "kubernetes.kubelet.pleg.discard_events", "kubernetes.kubelet.pleg.last_seen",
		"kubernetes.kubelet.cpu_manager.pinning_errors_total", "kubernetes.kubelet.cpu_manager.pinning_requests_total",
		"kubernetes.kubelet.runtime.operations", "kubernetes.kubelet.runtime.errors",
		"kubernetes.kubelet.runtime.operations.duration.count", "kubernetes.kubelet.runtime.operations.duration.sum",
		"kubernetes.kubelet.pod.start.duration.count", "kubernetes.kubelet.pod.worker.duration.sum",
		"kubernetes.kubelet.pod.worker.start.duration.count",
		"kubernetes.slis.kubernetes_healthcheck", "kubernetes.slis.kubernetes_healthchecks_total",
		"kubernetes.kubelet.pleg.relist_duration.count", "kubernetes.kubelet.pleg.relist_interval.sum",
		"kubernetes.apiserver.certificate.expiration.count", "kubernetes.rest.client.latency.sum",
		"kubernetes.rest.client.requests", "kubernetes.go_threads", "kubernetes.go_goroutines",
	} {
		assert.True(t, kept.MatchString(name), name)
		assert.True(t, host.MatchString(name), name)
	}
	for _, name := range []string{
		"kubernetes.kubelet.volume.stats.used_bytes", "kubernetes.kubelet.volume.stats.inodes",
		"kubernetes.kubelet.container.log_filesystem.used_bytes",
		"kubernetes.liveness_probe.success.total", "kubernetes.readiness_probe.failure.total",
		"kubernetes.memory.limits", "container.memory.usage", "kubernetes.network.rx_bytes",
		"container.cpu.usage", "kubernetes.ephemeral_storage.usage", "kubernetes.kubeletX",
	} {
		assert.False(t, host.MatchString(name), name)
	}

	statements := transformStatements(config, "transform/agent-v2-labels")
	hostScope := indexOf(statements, any(`delete_key(resource.attributes, "cluster_name") where IsMatch(metric.name, "`+host.String()+`")`))
	require.GreaterOrEqual(t, hostScope, 0)
	assert.Less(t, indexOf(statements, `set(attributes["sts_host"], Concat([attributes["k8s.node.name"], "-", attributes["cluster_name"]], "")) where attributes["k8s.node.name"] != nil and attributes["cluster_name"] != nil`), hostScope)
}

// Agent V2 adds the Orchestrator-cardinality tags of a Pod mounting the PVC to its volume stats
// (minus pod_phase and persistentvolumeclaim). The kubelet's /metrics series carry only namespace and
// persistentvolumeclaim, so they come from kubeletstats' per-Pod volume stats, which hold the same values.
func TestNodeCollectorVolumeStatsWithPodTags(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	kubeletstats := config.Receivers["kubeletstats"].(map[string]any)
	assert.Contains(t, kubeletstats["metric_groups"], "volume")
	assert.Contains(t, kubeletstats["extra_metadata_labels"], "k8s.volume.type")
	assert.Equal(t, map[string]any{"enabled": true}, kubeletstats["metrics"].(map[string]any)["k8s.pod.volume.usage"])

	rules := relabelRules(nodeCollectorScrapes(config)["prometheus/kubelet"])
	statements := transformStatements(config, "transform/resource-compat")
	kept := contractAllowlist(t, config)
	host := hostSeriesPattern(t, config)
	for source, name := range map[string]string{
		"k8s.volume.available":   "available_bytes",
		"k8s.volume.capacity":    "capacity_bytes",
		"k8s.pod.volume.usage":   "used_bytes",
		"k8s.volume.inodes":      "inodes",
		"k8s.volume.inodes.free": "inodes_free",
		"k8s.volume.inodes.used": "inodes_used",
	} {
		assert.True(t, relabelDrops(t, rules, []string{"__name__"}, "kubelet_volume_stats_"+name), name)
		assert.Contains(t, statements, `set(metric.name, "kubernetes.kubelet.volume.stats.`+name+`") where metric.name == "`+source+`" and resource.attributes["k8s.persistentvolumeclaim.name"] != nil`)
		assert.True(t, kept.MatchString("kubernetes.kubelet.volume.stats."+name), name)
		assert.False(t, host.MatchString("kubernetes.kubelet.volume.stats."+name), name)
	}
	for _, rule := range rules {
		assert.NotContains(t, fmt.Sprint(rule["replacement"]), "volume", "the kubelet scrape must not produce volume series")
	}
	assert.False(t, kept.MatchString("k8s.volume.available"))

	labels := transformStatements(config, "transform/agent-v2-labels")
	pvc := indexOf(labels, any(`set(attributes["persistentvolumeclaim"], attributes["k8s.persistentvolumeclaim.name"]) where attributes["k8s.persistentvolumeclaim.name"] != nil`))
	require.GreaterOrEqual(t, pvc, 0)
	keep := -1
	for i, statement := range labels {
		if strings.HasPrefix(statement.(string), "keep_keys(attributes, [") {
			keep = i
			assert.Contains(t, statement, `"persistentvolumeclaim"`)
			assert.NotContains(t, statement, `"k8s.persistentvolumeclaim.name"`)
			assert.NotContains(t, statement, `"k8s.volume.name"`)
		}
	}
	assert.Less(t, pvc, keep)
	assert.NotContains(t, config.Processors["groupbyattrs/pod"].(map[string]any)["keys"], "persistentvolumeclaim")
}

// metric.type is an enum in OTTL; comparing it with a string never matches.
func TestNodeCollectorSumsConvertedToGauges(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	assert.Contains(t, transformStatements(config, "transform/agent-v2-labels"), "convert_sum_to_gauge() where metric.type == METRIC_DATA_TYPE_SUM")
}

func TestNodeCollectorCadvisorKeepsMappedSeriesOnly(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	rules := relabelRules(nodeCollectorScrapes(config)["prometheus/cadvisor"])
	require.Equal(t, "keep", rules[0]["action"])
	keep := regexp.MustCompile("^(?:" + rules[0]["regex"].(string) + ")$")
	sources := regexp.MustCompile(`where metric\.name == "(container_[a-z0-9_]+)"`)
	for _, statement := range transformStatements(config, "transform/resource-compat") {
		if match := sources.FindStringSubmatch(statement.(string)); match != nil {
			assert.True(t, keep.MatchString(match[1]), match[1])
		}
	}
	assert.False(t, keep.MatchString("container_blkio_device_usage_total"))
}

// k8sattributes falls back to a single-container pod's container for pod-level resources; Agent V2 reports those
// metrics, such as ephemeral storage, per pod.
func TestNodeCollectorPodLevelResourcesWithoutContainer(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	processors := config.Service.Pipelines["metrics/native"].Processors
	assert.Less(t, indexOf(processors, "transform/pod-level"), indexOf(processors, "k8simageid"))
	assert.Less(t, indexOf(processors, "k8simageid"), indexOf(processors, "k8sattributes"))
	assert.Contains(t, transformStatements(config, "transform/pod-level"),
		`set(attributes["sts.pod_level"], true) where (attributes["k8s.pod.uid"] != nil or attributes["k8s.pod.name"] != nil) and attributes["k8s.container.name"] == nil`)
	statements := transformStatements(config, "transform/agent-v2-labels")
	for _, attribute := range []string{"k8s.container.name", "container.id", "container.image.name", "container.image.tags", "container.image.repo_digests"} {
		assert.Contains(t, statements, `delete_key(attributes, "`+attribute+`") where attributes["sts.pod_level"] == true`)
	}
	assert.Less(t, indexOf(statements, `delete_key(attributes, "sts.pod_level")`), indexOf(statements, `set(attributes["container"], attributes["k8s.container.name"]) where attributes["k8s.container.name"] != nil`))
}

func indexOf[T comparable](items []T, item T) int {
	for i, candidate := range items {
		if candidate == item {
			return i
		}
	}
	return -1
}

// cAdvisor series match their Pod by UID, so a Pod recreated under the same name is not given its predecessor's metadata.
func TestNodeCollectorCadvisorPodUID(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	var rule map[string]any
	for _, r := range relabelRules(nodeCollectorScrapes(config)["prometheus/cadvisor"]) {
		if r["target_label"] == "sts_cgroup_pod_uid" {
			rule = r
		}
	}
	require.NotNil(t, rule)
	assert.Equal(t, []any{"id"}, rule["source_labels"])
	pattern := regexp.MustCompile("^(?:" + rule["regex"].(string) + ")$")
	// The collector unescapes $$ before Prometheus expands the groups.
	replacement := strings.ReplaceAll(rule["replacement"].(string), "$$", "$")
	uid := func(id string) string {
		if !pattern.MatchString(id) {
			return ""
		}
		return pattern.ReplaceAllString(id, replacement)
	}
	const want = "0d3b5c1e-7f2a-4c9b-8e61-2a4f9c7d1b30"
	for _, id := range []string{
		"/kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod0d3b5c1e_7f2a_4c9b_8e61_2a4f9c7d1b30.slice/cri-containerd-4f1e9c2b7a6d.scope",
		"/kubelet.slice/kubelet-kubepods.slice/kubelet-kubepods-besteffort.slice/kubelet-kubepods-besteffort-pod0d3b5c1e_7f2a_4c9b_8e61_2a4f9c7d1b30.slice/cri-containerd-4f1e9c2b7a6d.scope",
		"/kubepods.slice/kubepods-pod0d3b5c1e_7f2a_4c9b_8e61_2a4f9c7d1b30.slice/crio-4f1e9c2b7a6d.scope",
		"/kubepods/burstable/pod0d3b5c1e-7f2a-4c9b-8e61-2a4f9c7d1b30/4f1e9c2b7a6d",
		"/kubepods/pod0d3b5c1e-7f2a-4c9b-8e61-2a4f9c7d1b30",
	} {
		assert.Equal(t, want, uid(id), id)
	}
	for _, id := range []string{
		"/kubepods/burstable/pod5c8f2e1a9b3d4c7e6f0a1b2c3d4e5f6a/4f1e9c2b7a6d",
		"/system.slice/containerd.service",
		"/",
	} {
		assert.Empty(t, uid(id), id)
	}

	statements := transformStatements(config, "transform/scrape-pod")
	assert.Contains(t, statements, `set(attributes["k8s.pod.uid"], attributes["sts_cgroup_pod_uid"]) where attributes["k8s.pod.name"] != nil and attributes["sts_cgroup_pod_uid"] != nil`)
	assert.Contains(t, statements, `delete_key(attributes, "sts_cgroup_pod_uid")`)
}

func TestNodeCollectorScrapedSeriesEnrichedPerPod(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	config := nodeCollectorConfigFrom(t, resources)
	processors := config.Service.Pipelines["metrics/native"].Processors
	assert.Less(t, indexOf(processors, "transform/scrape-pod"), indexOf(processors, "groupbyattrs/pod"))
	assert.Less(t, indexOf(processors, "groupbyattrs/pod"), indexOf(processors, "transform/pod-level"))
	assert.Less(t, indexOf(processors, "transform/pod-level"), indexOf(processors, "k8simageid"))
	assert.Less(t, indexOf(processors, "k8simageid"), indexOf(processors, "k8sattributes"))

	statements := transformStatements(config, "transform/scrape-pod")
	assert.Contains(t, statements, `set(attributes["k8s.pod.name"], attributes["pod"]) where attributes["pod"] != nil and attributes["namespace"] != nil`)
	assert.Contains(t, statements, `set(attributes["k8s.container.name"], attributes["container"]) where attributes["k8s.pod.name"] != nil and attributes["container"] != nil and attributes["container"] != ""`)
	assert.Contains(t, statements, `delete_key(attributes, "pod") where attributes["k8s.pod.name"] != nil`)

	groupByAttrs, ok := config.Processors["groupbyattrs/pod"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"k8s.namespace.name", "k8s.pod.name", "k8s.pod.uid", "k8s.container.name"}, groupByAttrs["keys"])

	k8sAttributes := config.Processors["k8sattributes"].(map[string]any)
	assert.Contains(t, k8sAttributes["pod_association"], map[string]any{"sources": []any{
		map[string]any{"from": "resource_attribute", "name": "k8s.pod.name"},
		map[string]any{"from": "resource_attribute", "name": "k8s.namespace.name"},
	}})
	extract := k8sAttributes["extract"].(map[string]any)
	assert.Contains(t, extract["labels"], map[string]any{"tag_name": "kube_app_part_of", "key": "app.kubernetes.io/part-of", "from": "pod"})
	assert.Contains(t, extract["labels"], map[string]any{"tag_name": "kube_app_version", "key": "app.kubernetes.io/version", "from": "pod"})
	assert.Contains(t, extract["labels"], map[string]any{"tag_name": "kube_app_managed_by", "key": "app.kubernetes.io/managed-by", "from": "pod"})
	for _, attribute := range []string{"k8s.deployment.name", "k8s.replicaset.name", "k8s.daemonset.name", "k8s.statefulset.name", "container.id"} {
		assert.Contains(t, extract["metadata"], attribute)
	}

	clusterRole := resources.ClusterRoles[nodeCollectorName]
	found := false
	for _, rule := range clusterRole.Rules {
		if len(rule.APIGroups) == 1 && rule.APIGroups[0] == "apps" && len(rule.Resources) == 1 && rule.Resources[0] == "replicasets" {
			found = true
		}
	}
	assert.True(t, found, "node collector needs replicasets to resolve deployment owners")

	assert.True(t, strings.HasSuffix(resources.DaemonSets[nodeCollectorName].Spec.Template.Spec.Containers[0].Image, ":v0.0.84-agent"))
}

// The pod provider's series keep Agent V2's tagger cardinality: k8sattributes would add container.id to
// restarts and reason series, splitting them per container run.
func TestNodeCollectorPodSpecPipeline(t *testing.T) {
	resources := renderNodeCollector(t, "values/node-collector-enabled.yaml")
	config := nodeCollectorConfigFrom(t, resources)

	podspec, ok := config.Service.Pipelines["metrics/podspec"]
	require.True(t, ok, "pod spec pipeline was not found")
	assert.Equal(t, []string{"kubeletpodspec"}, podspec.Receivers)
	assert.NotContains(t, podspec.Processors, "k8sattributes")
	assert.Less(t, indexOf(podspec.Processors, "transform/agent-v2-labels"), indexOf(podspec.Processors, "transform/podspec-cardinality"))
	assert.Contains(t, podspec.Processors, "filter/podspec")
	for name, pipeline := range config.Service.Pipelines {
		if name != "metrics/podspec" {
			assert.NotContains(t, pipeline.Receivers, "kubeletpodspec", name)
		}
	}

	filter := config.Processors["filter/podspec"].(map[string]any)["metrics"].(map[string]any)["metric"].([]any)
	assert.Equal(t, []any{`metric.name == "kubernetes.memory.limits"`}, filter)

	statements := config.Processors["transform/agent-v2-labels"].(map[string]any)["metric_statements"].([]any)[0].(map[string]any)["statements"].([]any)
	keep := statements[len(statements)-1].(string)
	for _, attribute := range []string{"persistentvolumeclaim", "kube_app_version", "kube_app_managed_by"} {
		assert.Contains(t, keep, `"`+attribute+`"`)
	}

	container := resources.DaemonSets[nodeCollectorName].Spec.Template.Spec.Containers[0]
	assert.True(t, strings.HasSuffix(container.Image, ":v0.0.84-agent"), container.Image)
}

// The node agent sent to the platform through global.proxy.url and trusted global.customCertificates;
// the proxy applies to the platform exporter only, not to kubelet or API server traffic.
func TestNodeCollectorGlobalConnectionSettings(t *testing.T) {
	output := helmtestutil.RenderHelmTemplate(t, "suse-observability-agent", "values/minimal.yaml", "values/node-collector-enabled.yaml", "values/node-collector-global-connection.yaml")
	resources := helmtestutil.NewKubernetesResources(t, output)
	config := nodeCollectorConfigFrom(t, resources)

	exporter := config.Exporters["otlphttp/suse-observability"].(map[string]any)
	assert.Equal(t, "http://proxy.example.com:3128", exporter["proxy_url"])
	assert.Equal(t, true, exporter["tls"].(map[string]any)["insecure_skip_verify"])
	for name, receiver := range config.Receivers {
		if r, ok := receiver.(map[string]any); ok {
			assert.NotContains(t, r, "proxy_url", name)
		}
	}

	spec := resources.DaemonSets[nodeCollectorName].Spec.Template.Spec
	var mounted, volume bool
	for _, m := range spec.Containers[0].VolumeMounts {
		mounted = mounted || (m.Name == "custom-certificates" && m.MountPath == "/etc/pki/tls/certs")
	}
	for _, v := range spec.Volumes {
		volume = volume || v.Name == "custom-certificates"
	}
	assert.True(t, mounted, "custom certificates are mounted")
	assert.True(t, volume, "custom certificates volume exists")
}

func TestNodeCollectorWithoutProxy(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	exporter := config.Exporters["otlphttp/suse-observability"].(map[string]any)
	assert.NotContains(t, exporter, "proxy_url")
	assert.Equal(t, false, exporter["tls"].(map[string]any)["insecure_skip_verify"])
}

// Tier 1 of the node agent metrics contract: used by shipped content, so no setting turns it off.
var nodeCollectorTier1 = []string{
	"container.cpu.elapsed.periods", "container.cpu.throttled", "container.cpu.throttled.periods",
	"container.cpu.usage", "container.io.read", "container.io.read.operations",
	"container.io.write", "container.io.write.operations", "container.memory.cache",
	"container.memory.kernel", "container.memory.rss", "container.memory.usage",
	"container.pid.thread_count", "kubernetes.kubelet.volume.stats.available_bytes", "kubernetes.kubelet.volume.stats.capacity_bytes",
	"kubernetes.kubelet.volume.stats.inodes", "kubernetes.kubelet.volume.stats.inodes_used", "kubernetes.kubelet.volume.stats.used_bytes",
	"kubernetes.memory.limits", "system.cpu.idle", "system.cpu.iowait",
	"system.cpu.system", "system.cpu.user", "system.fs.file_handles.max", "system.fs.file_handles.used", "system.io.rkb_s",
	"system.io.wkb_s", "system.load.norm.1", "system.load.norm.15",
	"system.load.norm.5", "system.mem.buffered", "system.mem.cached",
	"system.mem.total", "system.mem.usable", "system.mem.used",
	"system.swap.free", "system.swap.total",
}

// Pod-spec rows in tier 1; the pod-spec pipeline has no allowlist.
var nodeCollectorPodSpecTier1 = []string{"kubernetes.containers.restarts", "kubernetes.cpu.requests", "kubernetes.cpu.limits", "kubernetes.memory.requests"}

// Tier 2 per otel.nodeCollector.metrics group, including pod-spec rows.
var nodeCollectorTier2 = map[string][]string{
	"container": {
		"container.cpu.partial_stall", "container.io.partial_stall", "container.memory.oom_events",
		"container.memory.partial_stall", "container.memory.usage.peak", "container.memory.working_set",
		"container.pid.open_files", "container.pid.thread_limit",
	},
	"cpu": {
		"system.cpu.stolen",
	},
	"disk": {
		"system.disk.free", "system.disk.in_use", "system.disk.total", "system.disk.used", "system.disk.utilized",
		"system.fs.inodes.free", "system.fs.inodes.total", "system.fs.inodes.used",
	},
	"io": {
		"system.io.avg_q_sz", "system.io.await", "system.io.r_await", "system.io.r_s", "system.io.util", "system.io.w_await", "system.io.w_s",
	},
	"kubelet": {
		"kubernetes.containers.last_state.terminated", "kubernetes.containers.last_state.waiting",
		"kubernetes.containers.running", "kubernetes.containers.state.terminated",
		"kubernetes.containers.state.waiting", "kubernetes.ephemeral-storage.limits",
		"kubernetes.ephemeral-storage.requests", "kubernetes.ephemeral_storage.usage",
		"kubernetes.kubelet.container.log_filesystem.used_bytes", "kubernetes.kubelet.cpu_manager.pinning_errors_total",
		"kubernetes.kubelet.cpu_manager.pinning_requests_total", "kubernetes.kubelet.evictions",
		"kubernetes.kubelet.pleg.discard_events", "kubernetes.kubelet.pleg.last_seen",
		"kubernetes.kubelet.pleg.relist_duration.count", "kubernetes.kubelet.pleg.relist_duration.sum",
		"kubernetes.kubelet.pleg.relist_interval.count", "kubernetes.kubelet.pleg.relist_interval.sum",
		"kubernetes.apiserver.certificate.expiration.count", "kubernetes.apiserver.certificate.expiration.sum",
		"kubernetes.rest.client.latency.count", "kubernetes.rest.client.latency.sum", "kubernetes.rest.client.requests",
		"kubernetes.go_goroutines", "kubernetes.go_threads",
		"kubernetes.kubelet.pod.start.duration.count", "kubernetes.kubelet.pod.start.duration.sum",
		"kubernetes.kubelet.pod.worker.duration.count", "kubernetes.kubelet.pod.worker.duration.sum",
		"kubernetes.kubelet.pod.worker.start.duration.count", "kubernetes.kubelet.pod.worker.start.duration.sum",
		"kubernetes.kubelet.runtime.errors", "kubernetes.kubelet.runtime.operations",
		"kubernetes.kubelet.runtime.operations.duration.count", "kubernetes.kubelet.runtime.operations.duration.sum",
		"kubernetes.kubelet.volume.stats.inodes_free", "kubernetes.liveness_probe.failure.total",
		"kubernetes.liveness_probe.success.total", "kubernetes.liveness_probe.unknown.total",
		"kubernetes.network.rx_bytes", "kubernetes.network.rx_dropped",
		"kubernetes.network.rx_errors", "kubernetes.network.tx_bytes",
		"kubernetes.network.tx_dropped", "kubernetes.network.tx_errors",
		"kubernetes.kubelet.cpu.usage", "kubernetes.kubelet.memory.usage", "kubernetes.runtime.cpu.usage",
		"kubernetes.runtime.memory.usage", "kubernetes.node.filesystem.usage",
		"kubernetes.node.image.filesystem.usage", "kubernetes.node.image.filesystem.usage_pct",
		"kubernetes.pod.resize.pending", "kubernetes.pod.terminating.duration",
		"kubernetes.pods.expired", "kubernetes.pods.running",
		"kubernetes.readiness_probe.failure.total", "kubernetes.readiness_probe.success.total",
		"kubernetes.readiness_probe.unknown.total", "kubernetes.slis.kubernetes_healthcheck",
		"kubernetes.slis.kubernetes_healthchecks_total", "kubernetes.startup_probe.failure.total",
		"kubernetes.startup_probe.success.total", "kubernetes.startup_probe.unknown.total",
	},
	"uptime": {
		"system.uptime",
	},
}

func renderNodeCollectorGroups(t *testing.T, disabled ...string) (nodeCollectorConfig, string) {
	values := map[string]string{}
	for _, group := range disabled {
		values["otel.nodeCollector.metrics."+group+".enabled"] = "false"
	}
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml"},
		SetValues:   values,
	})
	resources := helmtestutil.NewKubernetesResources(t, output)
	return nodeCollectorConfigFrom(t, resources), resources.ConfigMaps[nodeCollectorName+"-config"].Data["config.yaml"]
}

// The pod-spec filter's group condition, or nil when every group is enabled.
func podSpecGroupDrops(t *testing.T, config nodeCollectorConfig) *regexp.Regexp {
	conditions := config.Processors["filter/podspec"].(map[string]any)["metrics"].(map[string]any)["metric"].([]any)
	require.Equal(t, `metric.name == "kubernetes.memory.limits"`, conditions[0])
	if len(conditions) == 1 {
		return nil
	}
	require.Len(t, conditions, 2)
	match := regexp.MustCompile(`^IsMatch\(metric\.name, "(.+)"\)$`).FindStringSubmatch(conditions[1].(string))
	require.Len(t, match, 2)
	return regexp.MustCompile(match[1])
}

func TestNodeCollectorMetricGroupsDefault(t *testing.T) {
	config, _ := renderNodeCollectorGroups(t)
	kept := contractAllowlist(t, config)
	for _, name := range nodeCollectorTier1 {
		assert.True(t, kept.MatchString(name), name)
	}
	for group, names := range nodeCollectorTier2 {
		for _, name := range names {
			assert.True(t, kept.MatchString(name), group+": "+name)
		}
	}
	assert.Nil(t, podSpecGroupDrops(t, config))
	assert.Equal(t, []string{"kubeletstats", "prometheus/cadvisor", "prometheus/kubelet", "prometheus/probes", "prometheus/slis", "kubeletsummary", "hostmetrics", "filenr"}, config.Service.Pipelines["metrics/native"].Receivers)
}

// Disabling a group removes exactly its rows, from the native allowlist and from the pod-spec pipeline.
func TestNodeCollectorMetricGroupDisabled(t *testing.T) {
	for group, names := range nodeCollectorTier2 {
		t.Run(group, func(t *testing.T) {
			config, _ := renderNodeCollectorGroups(t, group)
			kept := contractAllowlist(t, config)
			drops := podSpecGroupDrops(t, config)
			if len(names) == 0 {
				assert.Nil(t, drops)
			}
			for _, name := range nodeCollectorTier1 {
				assert.True(t, kept.MatchString(name), name)
			}
			for other, otherNames := range nodeCollectorTier2 {
				for _, name := range otherNames {
					assert.Equal(t, other != group, kept.MatchString(name), other+": "+name)
					if drops != nil {
						assert.Equal(t, other == group, drops.MatchString(name), other+": "+name)
					}
				}
			}
		})
	}
}

// Tier-1 rows survive every group being disabled; collection that feeds only disabled groups stops.
func TestNodeCollectorMetricGroupsAllDisabled(t *testing.T) {
	var groups []string
	for group := range nodeCollectorTier2 {
		groups = append(groups, group)
	}
	config, configData := renderNodeCollectorGroups(t, groups...)
	kept := contractAllowlist(t, config)
	drops := podSpecGroupDrops(t, config)
	require.NotNil(t, drops)
	for _, name := range nodeCollectorTier1 {
		assert.True(t, kept.MatchString(name), name)
		assert.False(t, drops.MatchString(name), name)
	}
	for _, name := range nodeCollectorPodSpecTier1 {
		assert.False(t, drops.MatchString(name), name)
	}
	for _, names := range nodeCollectorTier2 {
		for _, name := range names {
			assert.False(t, kept.MatchString(name), name)
			assert.True(t, drops.MatchString(name), name)
		}
	}

	assert.Equal(t, []string{"kubeletstats", "prometheus/cadvisor", "hostmetrics", "filenr"}, config.Service.Pipelines["metrics/native"].Receivers)
	assert.NotContains(t, config.Service.Pipelines["metrics/native"].Processors, "transform/io-await")
	assert.NotContains(t, config.Service.Pipelines["metrics/native"].Processors, "metricsgeneration/io-await")
	for _, receiver := range []string{"prometheus/kubelet", "prometheus/probes", "prometheus/slis", "kubeletsummary"} {
		assert.NotContains(t, config.Receivers, receiver)
	}
	assert.Contains(t, config.Receivers, "kubeletpodspec")
	assert.Equal(t, map[string]any{"k8s.pod.volume.usage": map[string]any{"enabled": true}}, config.Receivers["kubeletstats"].(map[string]any)["metrics"])
	scrapers := config.Receivers["hostmetrics"].(map[string]any)["scrapers"].(map[string]any)
	assert.NotContains(t, scrapers, "filesystem")
	assert.NotContains(t, scrapers, "system")
	for _, scraper := range []string{"cpu", "disk", "load", "memory", "paging"} {
		assert.Contains(t, scrapers, scraper)
	}
	assert.NotContains(t, configData, "kubelet_")
}

func TestNodeCollectorMetricGroupUnknown(t *testing.T) {
	_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml"},
		SetValues:   map[string]string{"otel.nodeCollector.metrics.network.enabled": "false"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "otel.nodeCollector.metrics.network is not a metric group. The groups are container, cpu, disk, io, kubelet, uptime.")
}

// Agent V2's file_handle, io await, image filesystem and image_id come from the collector's own components.
func TestNodeCollectorAgentV2Components(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	assert.Equal(t, "/hostfs", config.Receivers["filenr"].(map[string]any)["root_path"])

	podspec := config.Receivers["kubeletpodspec"].(map[string]any)
	for _, component := range []map[string]any{config.Receivers["kubeletsummary"].(map[string]any), config.Processors["k8simageid"].(map[string]any)} {
		for _, key := range []string{"endpoint", "auth_type", "insecure_skip_verify", "ca_file"} {
			assert.Equal(t, podspec[key], component[key], key)
		}
	}
	assert.NotContains(t, config.Processors["k8simageid"], "wait_for_metadata")

	deltas := config.Processors["cumulativetodelta"].(map[string]any)["include"].(map[string]any)["metrics"].([]any)
	rates := config.Processors["deltatorate"].(map[string]any)["metrics"].([]any)
	assert.Contains(t, deltas, "system.disk.operation_time")
	assert.NotContains(t, rates, "system.disk.operation_time")
	processors := config.Service.Pipelines["metrics/native"].Processors
	assert.Less(t, indexOf(processors, "cumulativetodelta"), indexOf(processors, "transform/io-await"))
	assert.Less(t, indexOf(processors, "transform/io-await"), indexOf(processors, "metricsgeneration/io-await"))
	assert.Less(t, indexOf(processors, "metricsgeneration/io-await"), indexOf(processors, "deltatorate"))
	var generated []string
	for _, rule := range config.Processors["metricsgeneration/io-await"].(map[string]any)["rules"].([]any) {
		r := rule.(map[string]any)
		assert.Equal(t, "divide", r["operation"])
		generated = append(generated, r["name"].(string))
	}
	assert.Equal(t, []string{"system.io.await", "system.io.r_await", "system.io.w_await"}, generated)
	assert.Contains(t, transformStatements(config, "transform/io-await"), `set(value_int, 1) where IsMatch(metric.name, "^sts[.]io[.].+[.]ops$") and value_int == 0`)

	kept := contractAllowlist(t, config)
	host := hostSeriesPattern(t, config)
	for _, name := range []string{"system.fs.file_handles.used", "system.fs.file_handles.max", "kubernetes.node.image.filesystem.usage", "kubernetes.node.image.filesystem.usage_pct", "system.io.await"} {
		assert.True(t, kept.MatchString(name), name)
		assert.True(t, host.MatchString(name), name)
	}
	for _, name := range []string{"system.fs.file_handles.allocated", "system.fs.file_handles.allocated_unused", "system.fs.file_handles.in_use"} {
		assert.False(t, kept.MatchString(name), name)
	}
}
