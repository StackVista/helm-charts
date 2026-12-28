package test

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/gruntwork-io/terratest/modules/k8s"
	"github.com/gruntwork-io/terratest/modules/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
)

const namingBaselineCommit = "fb9ac7bdd"

// Fields are stored independently so a failure identifies the resource and field,
// rather than printing a diff of every rendered manifest.
type namingUpgradeContract map[string]map[string]interface{}

func TestResourceNamingUpgradeCompatibility(t *testing.T) {
	for _, scenario := range []struct {
		name, release, legacyPrefix, hbaseLegacyPrefix, legacyClusterPrefix string
		backupLegacyName, operatorLegacyName                                string
		values                                                              map[string]string
	}{
		{name: "default", release: "suse-observability", legacyPrefix: "suse-observability", hbaseLegacyPrefix: "suse-observability-hbase", legacyClusterPrefix: "observability-suse-observability",
			backupLegacyName: "suse-observability-backup-sts-hbase-backup", operatorLegacyName: "suse-observability-kafkaup-operator-kafkaup-config"},
		{name: "nightly", release: "nightly", legacyPrefix: "nightly-suse-observability", hbaseLegacyPrefix: "nightly-hbase", legacyClusterPrefix: "observability-nightly-suse-observability",
			backupLegacyName: "nightly-backup-sts-hbase-backup", operatorLegacyName: "nightly-kafkaup-operator-kafkaup-config"},
		{
			name: "override-mono", release: "nightly", legacyPrefix: "existing-installation", hbaseLegacyPrefix: "nightly-hbase",
			legacyClusterPrefix: "existing-installation",
			backupLegacyName:    "nightly-backup-sts-hbase-backup", operatorLegacyName: "nightly-kafkaup-operator-kafkaup-config",
			values: map[string]string{
				"fullnameOverride":                        "existing-installation",
				"global.suseObservability.sizing.profile": "10-nonha",
				"hbase.deployment.mode":                   "Mono",
				"stackstate.features.server.split":        "false",
			},
		},
		{
			name: "prefix-suffix", release: "suse-observability", legacyPrefix: "global-team-suse-observability-prod-end",
			hbaseLegacyPrefix:   "global-suse-observability-hbase-end",
			legacyClusterPrefix: "global-team-observability-suse-observability-prod-end",
			backupLegacyName:    "global-suse-observability-backup-end-sts-hbase-backup", operatorLegacyName: "global-suse-observability-kafkaup-operator-end-kafkaup-config",
			values: map[string]string{
				"global.fullnamePrefix": "global-", "fullnamePrefix": "team-",
				"fullnameSuffix": "-prod", "global.fullnameSuffix": "-end",
			},
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			setValues := map[string]string{
				"stackstate.features.server.split":                         "true",
				"stackstate.components.receiver.split.enabled":             "null",
				"stackstate.components.replicationChecker.enabled":         "true",
				"stackstate.components.ui.extraEnv.secret.TEST_SECRET":     "example",
				"stackstate.components.all.metrics.servicemonitor.enabled": "true",
				// The baseline cannot render S3Proxy monitoring (missing helper).
				// TestResourceNamingStatelessComponents covers the corrected monitor.
				"s3proxy.metrics.servicemonitor.enabled": "false",
			}
			for key, value := range scenario.values {
				setValues[key] = value
			}
			chartPath, err := filepath.Abs("..")
			require.NoError(t, err)
			// Explicit fixture generation only; normal tests need no old checkout
			// or Git history. See testdata/resource-naming-upgrade/README.md.
			baselineChart := os.Getenv("RESOURCE_NAMING_BASELINE_CHART")
			if baselineChart != "" {
				chartPath = baselineChart
			}
			output, err := helm.RenderTemplateE(t, &helm.Options{
				ValuesFiles:    []string{filepath.Join(chartPath, "test/values/full.yaml")},
				SetValues:      setValues,
				KubectlOptions: &k8s.KubectlOptions{Namespace: "observability"},
				Logger:         logger.Discard,
			}, chartPath, scenario.release, nil, "--kube-version", "1.31.0")
			require.NoError(t, err)
			actual := resourceNamingUpgradeContract(t, output)
			fixturePath := filepath.Join("testdata/resource-naming-upgrade", scenario.name+".json")
			if baselineChart != "" {
				data, err := json.MarshalIndent(actual, "", "  ")
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(fixturePath, append(data, '\n'), 0644))
				t.Logf("Wrote baseline from %s; source must be commit %s", baselineChart, namingBaselineCommit)
				return
			}
			data, err := os.ReadFile(fixturePath)
			require.NoError(t, err)
			var expected namingUpgradeContract
			require.NoError(t, json.Unmarshal(data, &expected))
			allowResourceNamingMigration(t, expected, scenario.legacyPrefix, scenario.release, scenario.hbaseLegacyPrefix, scenario.legacyClusterPrefix, scenario.backupLegacyName, scenario.operatorLegacyName)
			for _, component := range []string{
				"api", "authorization-sync", "checks", "correlate", "e2es", "health-sync",
				"mcp", "notification", "receiver", "router", "server", "state", "sync",
				"ui", "vmagent", "workload-observer",
			} {
				if fields, found := expected["PodDisruptionBudget/suse-observability-"+component]; found {
					spec, ok := fields["spec"].(map[string]interface{})
					require.True(t, ok)
					require.NotContains(t, spec, "unhealthyPodEvictionPolicy")
					spec["unhealthyPodEvictionPolicy"] = "AlwaysAllow"
				}
			}

			allowSplitReceiverMonitors(t, expected, actual)
			allowAiTaskToken(t, expected)
			allowMigrationController(t, expected, actual)
			for resource, fields := range expected {
				actualFields, found := actual[resource]
				if assert.True(t, found, "resource removed: %s", resource) {
					assert.Equal(t, fields, actualFields, "%s upgrade contract changed", resource)
				}
			}
			for resource := range actual {
				_, found := expected[resource]
				assert.True(t, found, "resource added: %s", resource)
			}
		})
	}
}

func resourceNamingUpgradeContract(t *testing.T, output string) namingUpgradeContract {
	t.Helper()
	contract := namingUpgradeContract{}
	decoder := k8syaml.NewYAMLOrJSONDecoder(strings.NewReader(output), 4096)
	jobTimestamp := regexp.MustCompile(`[0-9]{2}t[0-9]{6}$`)
	testPodRandomSuffix := regexp.MustCompile(`-[a-z]{5}-test$`)
	for {
		var object unstructured.Unstructured
		err := decoder.Decode(&object)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		if object.GetKind() == "" {
			continue
		}
		object = unwrapDesiredSpec(t, object)
		name := object.GetName()
		if name == "" && object.GetGenerateName() != "" {
			name = object.GetGenerateName() + "<generated>"
		}
		if object.GetKind() == "Job" {
			name = jobTimestamp.ReplaceAllString(name, "<timestamp>")
		}
		if object.GetKind() == "Pod" && object.GetAnnotations()["helm.sh/hook"] == "test-success" {
			name = testPodRandomSuffix.ReplaceAllString(name, "-<random>-test")
		}
		key := object.GetKind() + "/" + name
		// A chart can render the same Secret as both a regular resource and a
		// hook. Keep both entries, including their separate lifecycle identities.
		if hook := object.GetAnnotations()["helm.sh/hook"]; hook != "" {
			key += " [hook=" + hook + "]"
		}
		_, exists := contract[key]
		require.False(t, exists, "duplicate resource identity: %s", key)
		fields := map[string]interface{}{"namespace": object.GetNamespace()}
		capture := func(label string, path ...string) {
			value, found, err := unstructured.NestedFieldNoCopy(object.Object, path...)
			require.NoError(t, err)
			if found {
				fields[label] = value
			}
		}
		capture("selector", "spec", "selector")
		capture("roleRef", "roleRef")
		capture("subjects", "subjects")
		switch object.GetKind() {
		case "StatefulSet":
			capture("serviceName", "spec", "serviceName")
			capture("volumeClaimTemplates", "spec", "volumeClaimTemplates")
		case "PersistentVolumeClaim", "PodDisruptionBudget":
			capture("spec", "spec")
		case "Service":
			capture("ports", "spec", "ports")
			capture("clusterIP", "spec", "clusterIP")
		case "Secret":
			capture("type", "type")
			// Freeze credential Secret identities and keys, not random values or
			// salted hashes. Runtime lookup reuse needs a separate upgrade test.
			for _, field := range []string{"data", "stringData"} {
				if object.Object[field] == nil {
					continue
				}
				values, found, err := unstructured.NestedMap(object.Object, field)
				require.NoError(t, err)
				if found {
					keys := make([]string, 0, len(values))
					for key := range values {
						keys = append(keys, key)
					}
					sort.Strings(keys)
					fields[field+"Keys"] = keys
				}
			}
		}
		podPath := []string{"spec", "template", "spec"}
		if object.GetKind() == "CronJob" {
			podPath = []string{"spec", "jobTemplate", "spec", "template", "spec"}
		} else if object.GetKind() == "Pod" {
			podPath = []string{"spec"}
		}
		for _, field := range []string{"serviceAccountName", "imagePullSecrets", "volumes"} {
			capture(field, append(podPath, field)...)
		}
		for _, containerType := range []string{"containers", "initContainers"} {
			value, _, err := unstructured.NestedFieldNoCopy(object.Object, append(podPath, containerType)...)
			require.NoError(t, err)
			if value == nil {
				continue
			}
			containers, ok := value.([]interface{})
			require.True(t, ok, "%s must be a container list", containerType)
			for _, rawContainer := range containers {
				container := rawContainer.(map[string]interface{})
				prefix := containerType + "/" + container["name"].(string)
				if envFrom, found := container["envFrom"]; found {
					fields[prefix+"/envFrom"] = envFrom
				}
				if container["env"] == nil {
					continue
				}
				env, _, err := unstructured.NestedSlice(container, "env")
				require.NoError(t, err)
				for _, rawVariable := range env {
					variable := rawVariable.(map[string]interface{})
					if valueFrom, found := variable["valueFrom"]; found {
						fields[prefix+"/env/"+variable["name"].(string)] = valueFrom
					}
				}
			}
		}
		contract[key] = fields
	}
	// Canonical JSON types keep fresh renders and deserialized fixtures equal.
	data, err := json.Marshal(contract)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &contract))
	return contract
}

func allowResourceNamingMigration(t *testing.T, contract namingUpgradeContract, legacyPrefix, release, hbaseLegacyPrefix, legacyClusterPrefix, backupLegacyName, operatorLegacyName string) {
	t.Helper()
	const canonical = "suse-observability"
	// HBase probe script maps move with only their two StatefulSet volume
	// references. Persistent identities, credentials and script contents stay fixed.
	for _, component := range []string{"hbase-rs", "hdfs-dn"} {
		old, target := hbaseLegacyPrefix+"-"+component+"-scripts", canonical+"-"+component+"-scripts"
		if fields, found := contract["ConfigMap/"+old]; found {
			require.NotContains(t, contract, "ConfigMap/"+target)
			contract["ConfigMap/"+target] = fields
			delete(contract, "ConfigMap/"+old)
			for _, raw := range contract["StatefulSet/"+hbaseLegacyPrefix+"-"+component]["volumes"].([]interface{}) {
				if ref, ok := raw.(map[string]interface{})["configMap"].(map[string]interface{}); ok && ref["name"] == old {
					ref["name"] = target
				}
			}
		}
	}
	for _, component := range []string{"hbase-master", "hbase-rs", "hdfs-nn", "hdfs-snn", "hdfs-dn", "tephra"} {
		old, target := "ServiceMonitor/"+hbaseLegacyPrefix+"-"+component, "ServiceMonitor/"+canonical+"-"+component
		if fields, found := contract[old]; found {
			require.NotContains(t, contract, target)
			contract[target] = fields
			delete(contract, old)
		}
	}
	// Only the bundled operator's internal Role/binding and its exact roleRef
	// change. Account, Deployment, configuration and Kafka selection stay frozen.
	operatorRole := strings.TrimSuffix(operatorLegacyName, "-config")
	for _, kind := range []string{"Role", "RoleBinding"} {
		oldName, targetName := operatorRole, canonical+"-kafkaup"
		if kind == "RoleBinding" {
			oldName += "-binding"
			targetName += "-binding"
		}
		old, target := kind+"/"+oldName, kind+"/"+targetName
		require.Contains(t, contract, old)
		require.NotContains(t, contract, target)
		fields := contract[old]
		if kind == "RoleBinding" {
			ref := fields["roleRef"].(map[string]interface{})
			require.Equal(t, operatorRole, ref["name"])
			ref["name"] = canonical + "-kafkaup"
		}
		contract[target] = fields
		delete(contract, old)
	}
	// Generated component ConfigMaps move independently of their environment
	// Secrets, controllers and endpoints. Only exact ConfigMap references change.
	configRenames := map[string]string{}
	for _, component := range []string{
		"api", "checks", "notification", "health-sync", "authorization-sync",
		"state", "sync", "slicing", "server", "receiver", "correlate", "initializer", "e2es",
	} {
		for _, suffix := range []string{"", "-log"} {
			old, target := legacyPrefix+"-"+component+suffix, canonical+"-"+component+suffix
			if old == target {
				continue
			}
			if fields, found := contract["ConfigMap/"+old]; found {
				require.NotContains(t, contract, "ConfigMap/"+target)
				contract["ConfigMap/"+target] = fields
				delete(contract, "ConfigMap/"+old)
				configRenames[old] = target
			}
		}
	}
	for old, target := range map[string]string{
		legacyPrefix + "-router":             canonical + "-router",
		legacyPrefix + "-stackpacks-scripts": canonical + "-stackpacks-scripts",
		release + "-rbac-agent-url":          canonical + "-rbac-agent-url",
		release + "-rbac-agent-cluster-name": canonical + "-rbac-agent-cluster-name",
		operatorLegacyName:                   canonical + "-kafkaup-config",
		backupLegacyName:                     canonical + "-hbase-backup",
	} {
		if old == target {
			continue
		}
		if fields, found := contract["ConfigMap/"+old]; found {
			require.NotContains(t, contract, "ConfigMap/"+target)
			contract["ConfigMap/"+target] = fields
			delete(contract, "ConfigMap/"+old)
			configRenames[old] = target
		}
	}
	for _, fields := range contract {
		volumes, _ := fields["volumes"].([]interface{})
		for _, raw := range volumes {
			volume := raw.(map[string]interface{})
			if ref, ok := volume["configMap"].(map[string]interface{}); ok {
				if target, found := configRenames[ref["name"].(string)]; found {
					ref["name"] = target
				}
			}
		}
		for key, value := range fields {
			if strings.HasSuffix(key, "/envFrom") {
				refs, _ := value.([]interface{})
				for _, raw := range refs {
					if ref, ok := raw.(map[string]interface{})["configMapRef"].(map[string]interface{}); ok {
						if target, found := configRenames[ref["name"].(string)]; found {
							ref["name"] = target
						}
					}
				}
			}
		}
	}
	for _, kind := range []string{"ServiceMonitor", "PodMonitor", "PrometheusRule"} {
		old := kind + "/" + release + "-prometheus-elasticsearch-exporter"
		target := kind + "/" + canonical + "-prometheus-elasticsearch-exporter"
		if old != target {
			if fields, found := contract[old]; found {
				require.NotContains(t, contract, target)
				contract[target] = fields
				delete(contract, old)
			}
		}
	}
	// These fixtures render in namespace observability. Only authentication
	// changes identity; authorization stays tied to its legacy ClusterRole.
	for _, purpose := range []string{"authentication"} {
		old := "ClusterRoleBinding/" + legacyClusterPrefix + "-" + purpose
		target := "ClusterRoleBinding/" + canonical + "-observability-" + purpose
		require.Contains(t, contract, old)
		require.NotContains(t, contract, target)
		contract[target] = contract[old]
		delete(contract, old)
	}
	// HBase's legacy prefix differs from its parent. Allow only PDB metadata
	// names; persistent controllers, Services and credentials retain identities.
	for _, component := range []string{"hbase-master", "hbase-rs", "hdfs-nn", "hdfs-snn", "hdfs-dn", "tephra"} {
		old := "PodDisruptionBudget/" + hbaseLegacyPrefix + "-" + component
		if fields, found := contract[old]; found {
			target := "PodDisruptionBudget/" + canonical + "-" + component
			require.NotContains(t, contract, target)
			contract[target] = fields
			delete(contract, old)
		}
	}
	// The exporter used its subchart fullname, independent of the parent's
	// fullname settings. Only its Deployment identity changes.
	oldExporter := "Deployment/" + release + "-prometheus-elasticsearch-exporter"
	newExporter := "Deployment/" + canonical + "-prometheus-elasticsearch-exporter"
	if oldExporter != newExporter {
		if fields, found := contract[oldExporter]; found {
			require.NotContains(t, contract, newExporter)
			contract[newExporter] = fields
			delete(contract, oldExporter)
		}
	}
	if legacyPrefix == canonical {
		return
	}
	// Router Service DNS, credentials, accounts and dynamic mode names stay
	// unchanged. The bootstrap ConfigMap was allowed separately above.
	oldRouter := "Deployment/" + legacyPrefix + "-router"
	newRouter := "Deployment/" + canonical + "-router"
	require.Contains(t, contract, oldRouter)
	require.NotContains(t, contract, newRouter)
	contract[newRouter] = contract[oldRouter]
	delete(contract, oldRouter)
	// PDBs always adopt canonical identities, including with legacy fullname
	// settings. Only metadata.name changes for these budgets.
	for _, component := range []string{
		"ai-assistant", "api", "authorization-sync", "checks", "correlate",
		"e2es", "victoriametrics", "health-sync", "mcp", "notification",
		"receiver", "router", "server", "state", "sync", "ui", "vmagent", "workload-observer",
	} {
		oldKey := "PodDisruptionBudget/" + legacyPrefix + "-" + component
		if fields, found := contract[oldKey]; found {
			newKey := "PodDisruptionBudget/" + canonical + "-" + component
			require.NotContains(t, contract, newKey)
			contract[newKey] = fields
			delete(contract, oldKey)
		}
	}
	// Exact resource allowlist: do not globally rewrite the old prefix, since
	// that would conceal accidental renames of storage or credential resources.
	// UI/S3Proxy monitors are already canonical in the current baseline; the
	// historical UI migration remains in its existing allowlist below.
	for _, component := range []string{
		"api", "authorization-sync", "checks", "correlate", "correlate-connection",
		"correlate-http-tracing", "correlate-aggregator", "e2es", "health-sync",
		"initializer", "notification", "receiver", "receiver-base", "receiver-logs",
		"receiver-process-agent", "router", "server", "slicing", "state", "sync",
	} {
		oldKey := "ServiceMonitor/" + legacyPrefix + "-" + component
		if fields, found := contract[oldKey]; found {
			newKey := "ServiceMonitor/" + canonical + "-" + component
			require.NotContains(t, contract, newKey)
			contract[newKey] = fields
			delete(contract, oldKey)
		}
	}
	for component, kinds := range map[string][]string{
		"ui":                  {"Deployment", "Service", "Secret", "ServiceMonitor"},
		"replication-checker": {"Deployment", "ServiceAccount", "Role", "RoleBinding"},
		"vmagent":             {"ConfigMap"},
	} {
		for _, kind := range kinds {
			oldKey := kind + "/" + legacyPrefix + "-" + component
			newKey := kind + "/" + canonical + "-" + component
			require.Contains(t, contract, oldKey)
			require.NotContains(t, contract, newKey)
			contract[newKey] = contract[oldKey]
			delete(contract, oldKey)
		}
	}
	// Only these fields may change their reference to a renamed resource.
	for resource, fields := range map[string][]string{
		"Deployment/suse-observability-ui":                   {"containers/ui/env/TEST_SECRET"},
		"Deployment/suse-observability-replication-checker":  {"serviceAccountName"},
		"RoleBinding/suse-observability-replication-checker": {"roleRef", "subjects"},
		"StatefulSet/suse-observability-vmagent":             {"volumes"},
	} {
		for _, field := range fields {
			require.Contains(t, contract[resource], field)
			data, err := json.Marshal(contract[resource][field])
			require.NoError(t, err)
			for _, component := range []string{"ui", "replication-checker", "vmagent"} {
				data = []byte(strings.ReplaceAll(string(data),
					`"`+legacyPrefix+"-"+component+`"`, `"`+canonical+"-"+component+`"`))
			}
			var value interface{}
			require.NoError(t, json.Unmarshal(data, &value))
			contract[resource][field] = value
		}
	}
}

// The baseline rendered one receiver monitor while a profile split the receiver;
// monitors now follow the effective split. Selectors are checked in place.
func allowSplitReceiverMonitors(t *testing.T, expected, actual namingUpgradeContract) {
	t.Helper()
	const unsplit = "ServiceMonitor/suse-observability-receiver"
	fields, found := expected[unsplit]
	_, unsplitRendered := actual[unsplit]
	splitRendered := false
	for resource := range actual {
		splitRendered = splitRendered || (strings.HasPrefix(resource, "Deployment/") && strings.HasSuffix(resource, "-receiver-base"))
	}
	if !found || unsplitRendered || !splitRendered {
		return
	}
	delete(expected, unsplit)
	for _, part := range []string{"base", "logs", "process-agent"} {
		monitor := "ServiceMonitor/suse-observability-receiver-" + part
		require.Contains(t, actual, monitor)
		selector := fields["selector"].(map[string]interface{})["matchLabels"].(map[string]interface{})
		split := map[string]interface{}{}
		for key, value := range selector {
			split[key] = value
		}
		split["app.kubernetes.io/component"] = "receiver-" + part
		expected[monitor] = map[string]interface{}{"namespace": fields["namespace"], "selector": map[string]interface{}{"matchLabels": split}}
	}
}

// The AI task token (stackstate#1285) adds a key Job with its RBAC, and a key volume on
// the AI proxy pod (api or server) and the AI Assistant. No existing resource is renamed.
func allowAiTaskToken(t *testing.T, expected namingUpgradeContract) {
	t.Helper()
	const name = "suse-observability-ai-task-token-keys"
	secretVolume := func(keys ...string) map[string]interface{} {
		items := []interface{}{}
		for _, key := range keys {
			item := map[string]interface{}{"key": key, "path": key}
			if key == "private-key.pem" {
				item["mode"] = float64(0440)
			}
			items = append(items, item)
		}
		return map[string]interface{}{
			"name":   "ai-task-token",
			"secret": map[string]interface{}{"items": items, "secretName": "suse-observability-ai-task-token"},
		}
	}
	volumes := map[string]map[string]interface{}{
		"Deployment/api":           secretVolume("private-key.pem", "active-kid", "jwks.json"),
		"Deployment/server":        secretVolume("private-key.pem", "active-kid", "jwks.json"),
		"StatefulSet/ai-assistant": secretVolume("jwks.json"),
	}
	patched := 0
	for resource, fields := range expected {
		selector, _ := fields["selector"].(map[string]interface{})
		labels, _ := selector["matchLabels"].(map[string]interface{})
		component, _ := labels["app.kubernetes.io/component"].(string)
		volume, found := volumes[strings.SplitN(resource, "/", 2)[0]+"/"+component]
		if !found {
			continue
		}
		existing, _ := fields["volumes"].([]interface{})
		fields["volumes"] = append(existing, volume)
		patched++
	}
	require.Equal(t, 2, patched, "the AI proxy pod and the AI Assistant should get the task token volume")

	expected["ServiceAccount/"+name] = map[string]interface{}{"namespace": "observability"}
	expected["Role/"+name] = map[string]interface{}{"namespace": "observability"}
	expected["RoleBinding/"+name] = map[string]interface{}{
		"namespace": "observability",
		"roleRef":   map[string]interface{}{"apiGroup": "rbac.authorization.k8s.io", "kind": "Role", "name": name},
		"subjects":  []interface{}{map[string]interface{}{"kind": "ServiceAccount", "name": name}},
	}
	expected["Job/"+name+"-<timestamp>"] = map[string]interface{}{
		"namespace":          "",
		"serviceAccountName": name,
		"volumes": []interface{}{map[string]interface{}{
			"emptyDir": map[string]interface{}{"medium": "Memory", "sizeLimit": "1Mi"},
			"name":     "tmp",
		}},
	}
}

// allowMigrationController adds the migration controller and its RBAC. The
// StatefulSets it owns keep their contracts: the comparison reads them from
// their desired-spec ConfigMaps.
func allowMigrationController(t *testing.T, expected, actual namingUpgradeContract) {
	t.Helper()
	added := 0
	for resource, fields := range actual {
		if strings.HasSuffix(resource, "-migration-controller") {
			require.NotContains(t, expected, resource)
			expected[resource] = fields
			added++
		}
	}
	require.Equal(t, 6, added, "Deployment, ServiceAccount, Role, RoleBinding, ClusterRole and ClusterRoleBinding")
}
