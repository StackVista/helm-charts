package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

const migrationControllerName = "suse-observability-migration-controller"

var nonHAOwned = []string{
	"suse-observability-ai-assistant",
	"suse-observability-clickhouse-shard0",
	"suse-observability-elasticsearch-master",
	"suse-observability-hbase-stackgraph",
	"suse-observability-hbase-tephra-mono",
	"suse-observability-kafka",
	"suse-observability-victoria-metrics-0",
	"suse-observability-vmagent",
	"suse-observability-workload-observer",
	"suse-observability-zookeeper",
}

var haOwned = []string{
	"suse-observability-ai-assistant",
	"suse-observability-clickhouse-shard0",
	"suse-observability-elasticsearch-master",
	"suse-observability-hbase-hdfs-dn",
	"suse-observability-hbase-hdfs-nn",
	"suse-observability-hbase-hdfs-snn",
	"suse-observability-kafka",
	"suse-observability-victoria-metrics-0",
	"suse-observability-victoria-metrics-1",
	"suse-observability-vmagent",
	"suse-observability-workload-observer",
	"suse-observability-zookeeper",
}

var migrationProfiles = []struct {
	name       string
	valuesFile string
	owned      []string
	helmOwned  []string
}{
	{"trial", "values/global_sizing_trial.yaml", nonHAOwned, []string{"suse-observability-otel-collector"}},
	{"10-nonha", "values/global_sizing_10_nonha.yaml", nonHAOwned, []string{"suse-observability-otel-collector"}},
	{"20-nonha", "values/global_sizing_20_nonha.yaml", nonHAOwned, []string{"suse-observability-otel-collector"}},
	{"50-nonha", "values/global_sizing_50_nonha.yaml", nonHAOwned, []string{"suse-observability-otel-collector"}},
	{"100-nonha", "values/global_sizing_100_nonha.yaml", nonHAOwned, []string{"suse-observability-otel-collector"}},
	{"150-ha", "values/global_sizing_150_ha.yaml", haOwned, haHelmOwned},
	{"250-ha", "values/global_sizing_250_ha.yaml", haOwned, haHelmOwned},
	{"500-ha", "values/global_sizing_500_ha.yaml", haOwned, haHelmOwned},
	{"4000-ha", "values/global_sizing_4000_ha.yaml", haOwned, haHelmOwned},
}

var haHelmOwned = []string{
	"suse-observability-hbase-hbase-master",
	"suse-observability-hbase-hbase-rs",
	"suse-observability-hbase-tephra",
	"suse-observability-otel-collector",
}

func renderMigrationController(t *testing.T, valuesFile string) (string, helmtestutil.KubernetesResources) {
	t.Helper()
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability", &helm.Options{
		ValuesFiles: []string{valuesFile},
	})
	return output, helmtestutil.NewKubernetesResources(t, output)
}

// renderedStatefulSets are the StatefulSets Helm itself applies, as opposed to
// KubernetesResources.Statefulsets, which also holds the desired specs.
func renderedStatefulSets(t *testing.T, output string) map[string]appsv1.StatefulSet {
	t.Helper()
	sts := map[string]appsv1.StatefulSet{}
	for _, doc := range strings.Split(output, "\n---\n") {
		var s appsv1.StatefulSet
		if yaml.Unmarshal([]byte(doc), &s) == nil && s.Kind == "StatefulSet" {
			sts[s.Name] = s
		}
	}
	return sts
}

func desiredSpecs(t *testing.T, resources helmtestutil.KubernetesResources) map[string]appsv1.StatefulSet {
	t.Helper()
	specs := map[string]appsv1.StatefulSet{}
	for name, cm := range resources.DesiredSpecs {
		var sts appsv1.StatefulSet
		require.NoError(t, yaml.UnmarshalStrict([]byte(cm.Data["statefulset.yaml"]), &sts), name)
		require.Equal(t, sts.Name+"-desired-spec", name)
		specs[sts.Name] = sts
	}
	return specs
}

func names[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestMigrationControllerOwnership(t *testing.T) {
	t.Parallel()
	for _, profile := range migrationProfiles {
		t.Run(profile.name, func(t *testing.T) {
			t.Parallel()
			output, resources := renderMigrationController(t, profile.valuesFile)

			rendered := renderedStatefulSets(t, output)
			require.Equal(t, profile.helmOwned, names(rendered))
			for name, sts := range rendered {
				assert.Empty(t, sts.Spec.VolumeClaimTemplates, "Helm-owned %s", name)
			}
			require.Equal(t, profile.owned, names(desiredSpecs(t, resources)))
			require.Contains(t, resources.Deployments, migrationControllerName)

			role := resources.Roles[migrationControllerName]
			require.Equal(t, profile.owned, scopedStatefulSetNames(role))
			for _, e := range resources.Deployments[migrationControllerName].Spec.Template.Spec.Containers[0].Env {
				if e.Name == "STATEFULSETS" {
					require.Equal(t, strings.Join(profile.owned, ","), e.Value)
				}
			}
		})
	}
}

func scopedStatefulSetNames(role rbacv1.Role) []string {
	for _, rule := range role.Rules {
		if len(rule.ResourceNames) > 0 && rule.Resources[0] == "statefulsets" {
			return rule.ResourceNames
		}
	}
	return nil
}

func TestMigrationControllerDeployment(t *testing.T) {
	t.Parallel()
	_, resources := renderMigrationController(t, "values/global_sizing_150_ha.yaml")

	deployment, ok := resources.Deployments[migrationControllerName]
	require.True(t, ok)
	require.Equal(t, int32(1), *deployment.Spec.Replicas)
	require.Equal(t, appsv1.RecreateDeploymentStrategyType, deployment.Spec.Strategy.Type)
	require.NotEmpty(t, deployment.Spec.Template.Annotations["checksum/desired-specs"])

	pod := deployment.Spec.Template.Spec
	require.Equal(t, migrationControllerName, pod.ServiceAccountName)
	require.Equal(t, []corev1.LocalObjectReference{{Name: "suse-observability-pull-secret"}}, pod.ImagePullSecrets)
	require.Len(t, pod.Containers, 1)
	container := pod.Containers[0]
	require.Equal(t, "my.registry.com/stackstate/suse-observability-migration-controller", strings.Split(container.Image, ":")[0])
	require.Equal(t, []string{"run"}, container.Args)
	require.Equal(t, "/readyz", container.ReadinessProbe.HTTPGet.Path)
	require.Equal(t, "/healthz", container.LivenessProbe.HTTPGet.Path)
	require.True(t, *container.SecurityContext.ReadOnlyRootFilesystem)
	helmtestutil.AssertRestrictedSecurityContext(t, helmtestutil.KubernetesResources{
		Deployments: map[string]appsv1.Deployment{migrationControllerName: deployment},
	}, nil)

	env := map[string]corev1.EnvVar{}
	for _, e := range container.Env {
		env[e.Name] = e
	}
	require.Equal(t, "metadata.namespace", env["NAMESPACE"].ValueFrom.FieldRef.FieldPath)
	require.Equal(t, "metadata.name", env["POD_NAME"].ValueFrom.FieldRef.FieldPath)
	require.Equal(t, "true", env["STORAGECLASS_CHECK"].Value)
	require.Equal(t, "600", env["NO_PROGRESS_TIMEOUT"].Value)
	require.Equal(t, "120", env["FS_RESTART_AFTER"].Value)
	require.Contains(t, env, "STATEFULSETS")

	require.NotContains(t, resources.Pdbs, migrationControllerName)
	require.Contains(t, resources.ServiceAccounts, migrationControllerName)
	require.Contains(t, resources.RoleBindings, migrationControllerName)
	require.Equal(t, []rbacv1.PolicyRule{{
		APIGroups: []string{"storage.k8s.io"}, Resources: []string{"storageclasses"}, Verbs: []string{"get"},
	}}, resources.ClusterRoles["suse-observability-default-migration-controller"].Rules)
	require.Contains(t, resources.ClusterRoleBindings, "suse-observability-default-migration-controller")
}

func TestMigrationControllerSettings(t *testing.T) {
	t.Parallel()
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability", &helm.Options{
		ValuesFiles: []string{"values/global_sizing_10_nonha.yaml"},
		SetValues: map[string]string{
			"global.suseObservability.migrationController.offlineStorageClasses":       "{a,b}",
			"global.suseObservability.migrationController.storageClassCheck":           "false",
			"global.suseObservability.migrationController.noProgressTimeoutSeconds":    "30",
			"global.suseObservability.migrationController.fsResizeRestartAfterSeconds": "60",
		},
	})
	deployment := helmtestutil.NewKubernetesResources(t, output).Deployments[migrationControllerName]
	env := map[string]string{}
	for _, e := range deployment.Spec.Template.Spec.Containers[0].Env {
		env[e.Name] = e.Value
	}
	require.Equal(t, "a,b", env["OFFLINE_STORAGE_CLASSES"])
	require.Equal(t, "false", env["STORAGECLASS_CHECK"])
	require.Equal(t, "30", env["NO_PROGRESS_TIMEOUT"])
	require.Equal(t, "60", env["FS_RESTART_AFTER"])
}

func TestMigrationControllerChecksumFollowsDesiredSpecs(t *testing.T) {
	t.Parallel()
	checksum := func(values map[string]string) string {
		output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability", &helm.Options{
			ValuesFiles: []string{"values/global_sizing_150_ha.yaml"},
			SetValues:   values,
		})
		deployment := helmtestutil.NewKubernetesResources(t, output).Deployments[migrationControllerName]
		return deployment.Spec.Template.Annotations["checksum/desired-specs"]
	}
	base := checksum(map[string]string{})
	require.Equal(t, base, checksum(map[string]string{"stackstate.components.api.replicaCount": "3"}))
	for _, key := range []string{
		"kafka.persistence.size",
		"victoria-metrics-1.server.persistentVolume.size",
		"hbase.hdfs.datanode.persistence.size",
		"stackstate.components.vmagent.persistence.size",
	} {
		require.NotEqual(t, base, checksum(map[string]string{key: "999Gi"}), key)
	}
}

func TestMigrationControllerConfigMapsAvoidArgoForceReplace(t *testing.T) {
	t.Parallel()
	for _, profile := range migrationProfiles {
		_, resources := renderMigrationController(t, profile.valuesFile)
		for name, cm := range resources.DesiredSpecs {
			assert.NotContains(t, cm.Annotations["argocd.argoproj.io/sync-options"], "Force=true", "%s/%s", profile.name, name)
		}
	}
}

func TestMigrationControllerRefusesPVCDeletion(t *testing.T) {
	t.Parallel()
	chartDir := t.TempDir()
	require.NoError(t, exec.Command("cp", "-a", "..", filepath.Join(chartDir, "chart")).Run())
	chart := filepath.Join(chartDir, "chart")
	path := filepath.Join(chart, "templates", "workload-observer", "statefulset-workload-observer.yaml")
	template, err := os.ReadFile(path)
	require.NoError(t, err)
	patched := strings.Replace(string(template), "spec:\n  replicas: 1\n",
		"spec:\n  persistentVolumeClaimRetentionPolicy:\n    whenDeleted: Delete\n  replicas: 1\n", 1)
	require.NotEqual(t, string(template), patched)
	require.NoError(t, os.WriteFile(path, []byte(patched), 0o644))

	out, err := exec.Command("helm", "template", "suse-observability", chart,
		"-f", filepath.Join(chart, "test", "values", "global_sizing_10_nonha.yaml")).CombinedOutput()
	require.Error(t, err)
	err = &renderError{string(out)}
	require.Contains(t, err.Error(), "suse-observability-workload-observer sets persistentVolumeClaimRetentionPolicy.whenDeleted to Delete")
}

type renderError struct{ output string }

func (e *renderError) Error() string { return e.output }
