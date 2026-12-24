package test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
)

func TestPullSecret(t *testing.T) {
	t.Parallel()

	output := helmtestutil.RenderHelmTemplate(t, "suse-observability", "values/full.yaml")
	resources := helmtestutil.NewKubernetesResources(t, output)

	CheckPullSecret(t, resources, "suse-observability-pull-secret", "test", "secret", "my.registry.com")
}

func TestPullSecretGlobal(t *testing.T) {
	t.Parallel()

	output := helmtestutil.RenderHelmTemplate(t, "suse-observability", "values/pull_secret_global.yaml")
	resources := helmtestutil.NewKubernetesResources(t, output)

	CheckPullSecret(t, resources, "suse-observability-pull-secret", "test", "secret", "my.registry.com")
}

func TestPullSecretGlobalNamed(t *testing.T) {
	t.Parallel()

	output := helmtestutil.RenderHelmTemplate(t, "suse-observability", "values/pull_secret_global_named.yaml", "values/replication_checker_enabled.yaml")
	resources := helmtestutil.NewKubernetesResources(t, output)
	deploymentsToCheck := []string{"api", "checks", "correlate", "initializer", "receiver-base", "receiver-logs", "receiver-process-agent", "slicing", "state", "sync", "e2es", "replication-checker"}

	CheckDeploymentsForPullSecret(t, resources, deploymentsToCheck, "my-existing-secret")
	for _, secret := range resources.Secrets {
		if secret.Name == "my-existing-secret" {
			assert.Fail(t, "Expected that no dockerconfigjson is being created")
		}
	}
}

func CheckDeploymentsForPullSecret(t *testing.T, resources helmtestutil.KubernetesResources, deploymentsToCheck []string, pullSecretName ...string) {
	checked := []string{}
	for _, deployment := range resources.Deployments {
		for _, name := range deploymentsToCheck {
			if ("suse-observability-" + name) == deployment.Name {
				checked = append(checked, name)
				assert.Len(t, deployment.Spec.Template.Spec.ImagePullSecrets, len(pullSecretName))
				for _, secret := range deployment.Spec.Template.Spec.ImagePullSecrets {
					assert.Contains(t, pullSecretName, secret.Name)
				}
			}
		}
	}

	assert.ElementsMatch(t, checked, deploymentsToCheck)
}

func CheckPullSecret(t *testing.T, resources helmtestutil.KubernetesResources, secretName string, user string, password string, registry string) {
	for _, secret := range resources.Secrets {
		if secret.Type == "kubernetes.io/dockerconfigjson" && secret.Name == secretName {
			assert.Len(t, secret.Data, 1)

			assert.Contains(t, secret.Data, ".dockerconfigjson")
			dockerConfigJson := secret.Data[".dockerconfigjson"]
			var dockerConfig struct {
				Auths map[string]struct {
					Auth string `json:"auth"`
				} `json:"auths"`
			}
			require.NoError(t, json.Unmarshal(dockerConfigJson, &dockerConfig))
			auth, ok := dockerConfig.Auths[registry]
			require.True(t, ok, "missing auth for registry %q", registry)
			decodedBytes, err := base64.StdEncoding.DecodeString(auth.Auth)
			require.NoError(t, err)

			assert.Equal(t, fmt.Sprintf("%s:%s", user, password), string(decodedBytes))
			return
		}
	}
	assert.Fail(t, "No pull secret found")
}
