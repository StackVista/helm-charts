package test

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	k8syaml "k8s.io/apimachinery/pkg/util/yaml"
)

// desiredSpecsChecksum changes with every desired spec, so comparisons that
// rename a resource referenced by a StatefulSet ignore it.
const desiredSpecsChecksum = "checksum/desired-specs"

// allowDesiredSpecsChecksum accepts the migration controller's new checksum and
// StatefulSet list when a comparison renames something its desired specs reference.
func allowDesiredSpecsChecksum(expected *corev1.PodTemplateSpec, actual corev1.PodTemplateSpec) {
	if _, ok := expected.Annotations[desiredSpecsChecksum]; !ok {
		return
	}
	expected.Annotations[desiredSpecsChecksum] = actual.Annotations[desiredSpecsChecksum]
	for i := range expected.Spec.Containers {
		for j, e := range expected.Spec.Containers[i].Env {
			if e.Name != "STATEFULSETS" || i >= len(actual.Spec.Containers) {
				continue
			}
			for _, a := range actual.Spec.Containers[i].Env {
				if a.Name == e.Name {
					expected.Spec.Containers[i].Env[j].Value = a.Value
				}
			}
		}
	}
}

// renameScopedStatefulSets applies StatefulSet renames to the migration
// controller Role, which lists the StatefulSets it may write by name.
func renameScopedStatefulSets(object map[string]interface{}, renames map[string]string) {
	rules, _, _ := unstructured.NestedSlice(object, "rules")
	for i, r := range rules {
		rule, _ := r.(map[string]interface{})
		resources, _, _ := unstructured.NestedStringSlice(rule, "resources")
		names, _, _ := unstructured.NestedStringSlice(rule, "resourceNames")
		if len(resources) == 0 || resources[0] != "statefulsets" || len(names) == 0 {
			continue
		}
		for j, name := range names {
			if replacement, ok := renames["StatefulSet/"+name]; ok {
				names[j] = replacement
			}
		}
		sort.Strings(names)
		_ = unstructured.SetNestedStringSlice(rule, names, "resourceNames")
		rules[i] = rule
	}
	_ = unstructured.SetNestedSlice(object, rules, "rules")
}

// renameManagedStatefulSets applies StatefulSet renames to the migration
// controller's STATEFULSETS env, which lists the same names as its Role.
func renameManagedStatefulSets(object map[string]interface{}, renames map[string]string) {
	containers, _, _ := unstructured.NestedSlice(object, "spec", "template", "spec", "containers")
	for i, c := range containers {
		container, _ := c.(map[string]interface{})
		env, _, _ := unstructured.NestedSlice(container, "env")
		for j, e := range env {
			v, _ := e.(map[string]interface{})
			value, _ := v["value"].(string)
			if v["name"] != "STATEFULSETS" || value == "" {
				continue
			}
			names := strings.Split(value, ",")
			for k, name := range names {
				if replacement, ok := renames["StatefulSet/"+name]; ok {
					names[k] = replacement
				}
			}
			sort.Strings(names)
			v["value"] = strings.Join(names, ",")
			env[j] = v
		}
		_ = unstructured.SetNestedSlice(container, env, "env")
		containers[i] = container
	}
	_ = unstructured.SetNestedSlice(object, containers, "spec", "template", "spec", "containers")
}

// unwrapDesiredSpec returns the StatefulSet a desired-spec ConfigMap holds, so
// comparisons see the StatefulSet the migration controller applies.
func unwrapDesiredSpec(t *testing.T, object unstructured.Unstructured) unstructured.Unstructured {
	t.Helper()
	if object.GetKind() != "ConfigMap" || object.GetLabels()[helmtestutil.DesiredSpecLabel] != "true" {
		return object
	}
	spec, _, err := unstructured.NestedString(object.Object, "data", "statefulset.yaml")
	require.NoError(t, err)
	var sts unstructured.Unstructured
	require.NoError(t, k8syaml.Unmarshal([]byte(spec), &sts.Object))
	return sts
}
