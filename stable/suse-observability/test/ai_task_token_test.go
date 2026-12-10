package test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
)

const (
	taskTokenSecret    = "suse-observability-ai-task-token"
	taskTokenKeys      = "suse-observability-ai-task-token-keys"
	taskTokenMountPath = "/opt/stackstate/task-token"
)

var taskTokenPlatformKeys = []string{"private-key.pem", "active-kid", "jwks.json"}

func renderTaskToken(t *testing.T, setValues map[string]string) helmtestutil.KubernetesResources {
	t.Helper()
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability", &helm.Options{
		ValuesFiles: []string{"values/full.yaml"},
		SetValues:   setValues,
	})
	return helmtestutil.NewKubernetesResources(t, output)
}

func taskTokenKeysJob(resources helmtestutil.KubernetesResources) *batchv1.Job {
	for _, job := range resources.Jobs {
		if job.Labels["app.kubernetes.io/component"] == "ai-task-token" {
			return &job
		}
	}
	return nil
}

func taskTokenVolume(spec corev1.PodSpec) *corev1.Volume {
	for i := range spec.Volumes {
		if spec.Volumes[i].Name == "ai-task-token" {
			return &spec.Volumes[i]
		}
	}
	return nil
}

func taskTokenVolumeKeys(t *testing.T, volume *corev1.Volume) []string {
	t.Helper()
	require.NotNil(t, volume.Secret, "task token volume should be a secret volume")
	keys := make([]string, 0, len(volume.Secret.Items))
	for _, item := range volume.Secret.Items {
		assert.Equal(t, item.Key, item.Path)
		keys = append(keys, item.Key)
	}
	return keys
}

func assertTaskTokenMount(t *testing.T, container corev1.Container) {
	t.Helper()
	assert.Contains(t, container.VolumeMounts, corev1.VolumeMount{Name: "ai-task-token", MountPath: taskTokenMountPath, ReadOnly: true})
}

func assertPlatformTaskTokenConfig(t *testing.T, spec corev1.PodSpec, secretName, operationTimeout string) {
	t.Helper()
	volume := taskTokenVolume(spec)
	require.NotNil(t, volume, "platform pod should mount the task token secret")
	assert.Equal(t, secretName, volume.Secret.SecretName)
	assert.False(t, volume.Secret.Optional != nil && *volume.Secret.Optional, "the pod waits until the Secret exists")
	assert.ElementsMatch(t, taskTokenPlatformKeys, taskTokenVolumeKeys(t, volume))
	for _, item := range volume.Secret.Items {
		if item.Key == "private-key.pem" {
			require.NotNil(t, item.Mode, "private key should have an explicit file mode")
			assert.Equal(t, int32(0o440), *item.Mode)
		} else {
			assert.Nil(t, item.Mode, "%s is public and keeps the default file mode", item.Key)
		}
	}
	require.NotNil(t, spec.SecurityContext, "platform pod should set a security context")
	require.NotNil(t, spec.SecurityContext.FSGroup, "fsGroup is required to read the private key")

	container := spec.Containers[0]
	assertTaskTokenMount(t, container)
	for _, env := range []corev1.EnvVar{
		{Name: "CONFIG_FORCE_stackstate_ai_taskToken_privateKeyFile", Value: taskTokenMountPath + "/private-key.pem"},
		{Name: "CONFIG_FORCE_stackstate_ai_taskToken_activeKidFile", Value: taskTokenMountPath + "/active-kid"},
		{Name: "CONFIG_FORCE_stackstate_ai_taskToken_jwksFile", Value: taskTokenMountPath + "/jwks.json"},
		{Name: "CONFIG_FORCE_stackstate_ai_taskToken_operationTimeout", Value: operationTimeout},
	} {
		assert.Contains(t, container.Env, env)
	}
	assert.Nil(t, envVarByName(container.Env, "CONFIG_FORCE_stackstate_ai_taskToken_issuanceEnabled"), "the platform has no issuance switch")
}

func borgPodSpec(t *testing.T, resources helmtestutil.KubernetesResources) corev1.PodSpec {
	t.Helper()
	statefulSet, ok := resources.Statefulsets["suse-observability-ai-assistant"]
	require.True(t, ok, "AI Assistant StatefulSet should exist")
	return statefulSet.Spec.Template.Spec
}

// podsReferencingSecret returns the workloads that mount or read the given secret.
func podsReferencingSecret(resources helmtestutil.KubernetesResources, secretName string) []string {
	var names []string
	for _, ref := range helmtestutil.CollectPodSpecs(resources) {
		referenced := false
		for _, volume := range ref.Spec.Volumes {
			if volume.Secret != nil && volume.Secret.SecretName == secretName {
				referenced = true
			}
			if volume.Projected != nil {
				for _, source := range volume.Projected.Sources {
					if source.Secret != nil && source.Secret.Name == secretName {
						referenced = true
					}
				}
			}
		}
		for _, container := range append(ref.Spec.InitContainers, ref.Spec.Containers...) {
			for _, env := range container.Env {
				if env.ValueFrom != nil && env.ValueFrom.SecretKeyRef != nil && env.ValueFrom.SecretKeyRef.Name == secretName {
					referenced = true
				}
			}
			for _, envFrom := range container.EnvFrom {
				if envFrom.SecretRef != nil && envFrom.SecretRef.Name == secretName {
					referenced = true
				}
			}
		}
		if referenced {
			names = append(names, ref.Kind+"/"+ref.Name)
		}
	}
	return names
}

func TestAiTaskTokenSecretIsNotRendered(t *testing.T) {
	t.Parallel()

	resources := renderTaskToken(t, nil)

	assert.NotContains(t, resources.Secrets, taskTokenSecret, "the key secret is created by the Job, never rendered")
}

func TestAiTaskTokenKeysJobRenderedByDefault(t *testing.T) {
	t.Parallel()

	resources := renderTaskToken(t, nil)

	job := taskTokenKeysJob(resources)
	require.NotNil(t, job, "key Job should exist")
	assert.Regexp(t, "^"+taskTokenKeys+"-[0-9]{2}t[0-9]{6}$", job.Name, "a new name per release, because the Job spec is immutable")
	assert.LessOrEqual(t, len(job.Name), 63)
	assert.Empty(t, job.GenerateName)
	assert.Empty(t, job.Annotations, "a normal resource, not a Helm hook")
	require.NotNil(t, job.Spec.TTLSecondsAfterFinished)
	assert.Equal(t, int32(3600), *job.Spec.TTLSecondsAfterFinished)

	spec := job.Spec.Template.Spec
	assert.Equal(t, taskTokenKeys, spec.ServiceAccountName)
	require.Len(t, spec.Containers, 1)
	container := spec.Containers[0]
	assert.Contains(t, container.Image, "stackstate/container-tools:")
	assert.Contains(t, container.Env, corev1.EnvVar{Name: "SECRET_NAME", Value: taskTokenSecret})
	assert.Contains(t, container.Env, corev1.EnvVar{Name: "NAMESPACE", Value: "default"})
	require.Len(t, container.Command, 3)
	script := container.Command[2]
	assert.Contains(t, script, "openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-384")
	assert.Contains(t, script, "--ignore-not-found -o json")
	assert.NotContains(t, script, "NotFound)")
	assert.NotContains(t, script, "backup")
	assert.Contains(t, script, "Repair the Secret, or delete it so that the next helm upgrade creates new keys")
	require.NotNil(t, container.SecurityContext)
	require.NotNil(t, container.SecurityContext.ReadOnlyRootFilesystem)
	assert.True(t, *container.SecurityContext.ReadOnlyRootFilesystem)
	assert.Contains(t, container.VolumeMounts, corev1.VolumeMount{Name: "tmp", MountPath: "/tmp"})
	require.Len(t, job.Spec.Template.Spec.Volumes, 1)
	tmp := job.Spec.Template.Spec.Volumes[0]
	assert.Equal(t, "tmp", tmp.Name)
	require.NotNil(t, tmp.EmptyDir)
	assert.Equal(t, corev1.StorageMediumMemory, tmp.EmptyDir.Medium)
	require.NotNil(t, tmp.EmptyDir.SizeLimit)
	assert.Equal(t, "1Mi", tmp.EmptyDir.SizeLimit.String())

	role := assertTaskTokenKeysRBACNotHooks(t, resources)
	roleBinding := resources.RoleBindings[taskTokenKeys]
	assert.Equal(t, []rbacv1.PolicyRule{
		{APIGroups: []string{""}, Resources: []string{"secrets"}, ResourceNames: []string{taskTokenSecret}, Verbs: []string{"get"}},
		{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"create"}},
	}, role.Rules)
	assert.Equal(t, rbacv1.RoleRef{Kind: "Role", Name: taskTokenKeys, APIGroup: "rbac.authorization.k8s.io"}, roleBinding.RoleRef)
	assert.Equal(t, []rbacv1.Subject{{Kind: "ServiceAccount", Name: taskTokenKeys}}, roleBinding.Subjects)
}

// assertTaskTokenKeysRBACNotHooks checks that the key Job RBAC exists as normal resources and returns the Role.
func assertTaskTokenKeysRBACNotHooks(t *testing.T, resources helmtestutil.KubernetesResources) rbacv1.Role {
	t.Helper()
	serviceAccount, ok := resources.ServiceAccounts[taskTokenKeys]
	require.True(t, ok, "key Job ServiceAccount should exist")
	role, ok := resources.Roles[taskTokenKeys]
	require.True(t, ok, "key Job Role should exist")
	roleBinding, ok := resources.RoleBindings[taskTokenKeys]
	require.True(t, ok, "key Job RoleBinding should exist")
	for name, annotations := range map[string]map[string]string{
		"ServiceAccount": serviceAccount.Annotations,
		"Role":           role.Annotations,
		"RoleBinding":    roleBinding.Annotations,
	} {
		assert.Empty(t, annotations, "%s is a normal resource, not a hook", name)
	}
	return role
}

func TestAiTaskTokenKeysJobArgoCD(t *testing.T) {
	t.Parallel()

	argoCD := map[string]string{"deployment.compatibleWithArgoCD": "true"}
	resources := renderTaskToken(t, argoCD)

	// Jobs with a generateName have no name, so they collide in resources.Jobs: render only the key Job.
	jobOutput := helmtestutil.RenderHelmTemplateOptsNoErrorWithArgs(t, "suse-observability",
		&helm.Options{ValuesFiles: []string{"values/full.yaml"}, SetValues: argoCD},
		"--show-only", "templates/ai-assistant/job-ai-task-token-keys.yaml")
	job := taskTokenKeysJob(helmtestutil.NewKubernetesResources(t, jobOutput))
	require.NotNil(t, job, "key Job should exist")
	assert.Empty(t, job.Name)
	assert.Equal(t, "ai-task-token-keys-", job.GenerateName)
	assert.Equal(t, map[string]string{"argocd.argoproj.io/hook": "Sync"}, job.Annotations)
	require.NotNil(t, job.Spec.TTLSecondsAfterFinished)
	assert.Equal(t, int32(86400), *job.Spec.TTLSecondsAfterFinished)
	// In one sync wave Argo CD applies ServiceAccounts, Roles and RoleBindings before Jobs.
	assertTaskTokenKeysRBACNotHooks(t, resources)
	assert.NotContains(t, resources.Secrets, taskTokenSecret)
}

func TestAiTaskTokenExternalSecretDisablesJob(t *testing.T) {
	t.Parallel()

	resources := renderTaskToken(t, map[string]string{"ai.assistant.taskToken.fromExternalSecret.name": "my-task-token-keys"})

	assert.Nil(t, taskTokenKeysJob(resources))
	assert.NotContains(t, resources.ServiceAccounts, taskTokenKeys)
	assert.NotContains(t, resources.Roles, taskTokenKeys)
	assert.NotContains(t, resources.RoleBindings, taskTokenKeys)
	assert.NotContains(t, resources.Secrets, taskTokenSecret)
	assert.NotContains(t, resources.Secrets, "my-task-token-keys")

	api, ok := resources.Deployments["suse-observability-api"]
	require.True(t, ok, "API deployment should exist")
	assertPlatformTaskTokenConfig(t, api.Spec.Template.Spec, "my-task-token-keys", "30 minutes")
	borg := taskTokenVolume(borgPodSpec(t, resources))
	require.NotNil(t, borg)
	assert.Equal(t, "my-task-token-keys", borg.Secret.SecretName)
	assert.Empty(t, podsReferencingSecret(resources, taskTokenSecret))
}

func TestAiTaskTokenSplitApiMountsPrivateKey(t *testing.T) {
	t.Parallel()

	resources := renderTaskToken(t, map[string]string{"stackstate.features.server.split": "true"})

	require.NotContains(t, resources.Deployments, "suse-observability-server")
	api, ok := resources.Deployments["suse-observability-api"]
	require.True(t, ok, "API deployment should exist")
	assertPlatformTaskTokenConfig(t, api.Spec.Template.Spec, taskTokenSecret, "30 minutes")

	assert.ElementsMatch(t, []string{
		"Deployment/suse-observability-api",
		"StatefulSet/suse-observability-ai-assistant",
	}, podsReferencingSecret(resources, taskTokenSecret))
}

func TestAiTaskTokenNonSplitServerMountsPrivateKey(t *testing.T) {
	t.Parallel()

	resources := renderTaskToken(t, map[string]string{"stackstate.features.server.split": "false"})

	require.NotContains(t, resources.Deployments, "suse-observability-api")
	server, ok := resources.Deployments["suse-observability-server"]
	require.True(t, ok, "server deployment should exist")
	assertPlatformTaskTokenConfig(t, server.Spec.Template.Spec, taskTokenSecret, "30 minutes")

	assert.ElementsMatch(t, []string{
		"Deployment/suse-observability-server",
		"StatefulSet/suse-observability-ai-assistant",
	}, podsReferencingSecret(resources, taskTokenSecret))
}

func TestAiTaskTokenBorgMountsOnlyJwks(t *testing.T) {
	t.Parallel()

	spec := borgPodSpec(t, renderTaskToken(t, nil))

	volume := taskTokenVolume(spec)
	require.NotNil(t, volume, "Borg should mount the task token secret")
	assert.Equal(t, taskTokenSecret, volume.Secret.SecretName)
	assert.False(t, volume.Secret.Optional != nil && *volume.Secret.Optional, "the pod waits until the Secret exists")
	assert.Equal(t, []string{"jwks.json"}, taskTokenVolumeKeys(t, volume))

	container := spec.Containers[0]
	assertTaskTokenMount(t, container)
	assert.Contains(t, container.Env, corev1.EnvVar{Name: "TASK_TOKEN_JWKS_FILE", Value: taskTokenMountPath + "/jwks.json"})
	assert.Contains(t, container.Env, corev1.EnvVar{Name: "OPERATION_TIMEOUT", Value: "1800s"})
}

func TestAiTaskTokenMcpMountsNothing(t *testing.T) {
	t.Parallel()

	resources := renderTaskToken(t, nil)

	mcp, ok := resources.Deployments["suse-observability-mcp"]
	require.True(t, ok, "MCP deployment should exist")
	spec := mcp.Spec.Template.Spec
	assert.Nil(t, taskTokenVolume(spec))
	for _, container := range spec.Containers {
		for _, mount := range container.VolumeMounts {
			assert.NotEqual(t, taskTokenMountPath, mount.MountPath)
		}
		assert.Nil(t, envVarByName(container.Env, "TASK_TOKEN_JWKS_FILE"))
	}
}

func TestAiTaskTokenOperationTimeout(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		value, platform, borg string
	}{
		{"45m", "45 minutes", "2700s"},
		{"1h30m", "90 minutes", "5400s"},
		{"2h", "120 minutes", "7200s"},
		{"90s", "90 seconds", "90s"},
		{"1m30s", "90 seconds", "90s"},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Parallel()

			resources := renderTaskToken(t, map[string]string{"ai.assistant.taskToken.operationTimeout": tc.value})

			api, ok := resources.Deployments["suse-observability-api"]
			require.True(t, ok, "API deployment should exist")
			assert.Contains(t, api.Spec.Template.Spec.Containers[0].Env,
				corev1.EnvVar{Name: "CONFIG_FORCE_stackstate_ai_taskToken_operationTimeout", Value: tc.platform})
			assert.Contains(t, borgPodSpec(t, resources).Containers[0].Env, corev1.EnvVar{Name: "OPERATION_TIMEOUT", Value: tc.borg})
		})
	}
}

func TestAiTaskTokenOperationTimeoutInvalid(t *testing.T) {
	t.Parallel()

	for value, message := range map[string]string{
		"2h1m": "must be more than 0 and at most `2h`",
		"3h":   "must be more than 0 and at most `2h`",
		"0m":   "must be more than 0 and at most `2h`",
		"abc":  "must be a duration such as `30m` or `1h30m`",
		"30":   "must be a duration such as `30m` or `1h30m`",
		"10ms": "must be a duration such as `30m` or `1h30m`",
	} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()

			_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability", &helm.Options{
				ValuesFiles:  []string{"values/full.yaml"},
				SetStrValues: map[string]string{"ai.assistant.taskToken.operationTimeout": value},
			})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "ai.assistant.taskToken.operationTimeout "+message)
		})
	}
}

func assertTaskTokenMaxBytes(t *testing.T, resources helmtestutil.KubernetesResources, platformDeployment, expected string) {
	t.Helper()
	platform, ok := resources.Deployments[platformDeployment]
	require.True(t, ok, "%s deployment should exist", platformDeployment)
	assert.Contains(t, platform.Spec.Template.Spec.Containers[0].Env,
		corev1.EnvVar{Name: "CONFIG_FORCE_stackstate_ai_taskToken_maxTokenBytes", Value: expected})
	assert.Contains(t, borgPodSpec(t, resources).Containers[0].Env, corev1.EnvVar{Name: "TASK_TOKEN_MAX_BYTES", Value: expected})
}

func TestAiTaskTokenMaxTokenBytesDefault(t *testing.T) {
	t.Parallel()

	for split, platformDeployment := range map[string]string{"true": "suse-observability-api", "false": "suse-observability-server"} {
		t.Run("split="+split, func(t *testing.T) {
			t.Parallel()

			resources := renderTaskToken(t, map[string]string{"stackstate.features.server.split": split})
			assertTaskTokenMaxBytes(t, resources, platformDeployment, "8000")
		})
	}
}

func TestAiTaskTokenMaxTokenBytesOverride(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"1024", "16384", "32768"} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()

			resources := renderTaskToken(t, map[string]string{"ai.assistant.taskToken.maxTokenBytes": value})
			assertTaskTokenMaxBytes(t, resources, "suse-observability-api", value)
		})
	}
}

func TestAiTaskTokenMaxTokenBytesInvalid(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"1023", "0", "32769", "abc", "16k", "-1", "1.5"} {
		t.Run(value, func(t *testing.T) {
			t.Parallel()

			_, err := helmtestutil.RenderHelmTemplateOpts(t, "suse-observability", &helm.Options{
				ValuesFiles:  []string{"values/full.yaml"},
				SetStrValues: map[string]string{"ai.assistant.taskToken.maxTokenBytes": value},
			})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "ai.assistant.taskToken.maxTokenBytes must be an integer between 1024 and 32768")
		})
	}
}

func TestAiTaskTokenNothingRenderedWhenAssistantDisabled(t *testing.T) {
	t.Parallel()

	for _, split := range []string{"true", "false"} {
		t.Run("split="+split, func(t *testing.T) {
			t.Parallel()

			resources := renderTaskToken(t, map[string]string{
				"ai.assistant.enabled":                    "false",
				"stackstate.features.server.split":        split,
				"ai.assistant.taskToken.operationTimeout": "5h",
				"ai.assistant.taskToken.maxTokenBytes":    "1",
			})

			assert.Nil(t, taskTokenKeysJob(resources))
			assert.NotContains(t, resources.ServiceAccounts, taskTokenKeys)
			assert.NotContains(t, resources.Roles, taskTokenKeys)
			assert.NotContains(t, resources.RoleBindings, taskTokenKeys)
			assert.Empty(t, podsReferencingSecret(resources, taskTokenSecret))
			for _, ref := range helmtestutil.CollectPodSpecs(resources) {
				assert.Nil(t, taskTokenVolume(ref.Spec), "%s/%s task token volume", ref.Kind, ref.Name)
				for _, container := range ref.Spec.Containers {
					assert.Nil(t, envVarByName(container.Env, "CONFIG_FORCE_stackstate_ai_taskToken_privateKeyFile"), "%s/%s", ref.Kind, ref.Name)
					assert.Nil(t, envVarByName(container.Env, "TASK_TOKEN_JWKS_FILE"), "%s/%s", ref.Kind, ref.Name)
					assert.Nil(t, envVarByName(container.Env, "CONFIG_FORCE_stackstate_ai_taskToken_maxTokenBytes"), "%s/%s", ref.Kind, ref.Name)
					assert.Nil(t, envVarByName(container.Env, "TASK_TOKEN_MAX_BYTES"), "%s/%s", ref.Kind, ref.Name)
				}
			}
		})
	}
}

const fakeKubectl = `#!/usr/bin/env bash
printf "%s\n" "$*" >> "$FAKE_KUBECTL_LOG"
case "$1 $FAKE_KUBECTL_GET" in
  "get missing") exit 0 ;;
  "get error") echo "Error from server (Forbidden): secrets is forbidden" >&2; exit 1 ;;
  get*) printf "%s" "$FAKE_KUBECTL_SECRET"; exit 0 ;;
esac
if [[ "$*" == *--dry-run=client* ]]; then
  for arg in "$@"; do
    if [[ "$arg" == --from-file=* ]]; then
      spec=${arg#--from-file=}
      cp "${spec#*=}" "$FAKE_KUBECTL_OUT/${spec%%=*}"
    fi
  done
  echo "{\"kind\":\"Secret\",\"metadata\":{}}"
fi
`

func taskTokenSecretJSON(activeKid, jwks string) string {
	b64 := func(value string) string { return base64.StdEncoding.EncodeToString([]byte(value)) }
	return `{"data":{"private-key.pem":"` + b64("key") + `","jwks.json":"` + b64(jwks) + `","active-kid":"` + b64(activeKid) + `"}}`
}

// The script runs in the container-tools image; this checks its control flow against a fake kubectl.
func TestAiTaskTokenKeysScript(t *testing.T) {
	for _, tool := range []string{"jq", "openssl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not available", tool)
		}
	}

	for _, tc := range []struct {
		name, get, secret, stderr string
		gnuTools, fails, creates  bool
	}{
		{name: "secret missing", get: "missing", gnuTools: true, creates: true},
		{name: "secret valid", get: "present", secret: taskTokenSecretJSON("k1", p384JWKS)},
		{name: "secret without key", get: "present", secret: `{"data":{}}`, fails: true, stderr: "Repair the Secret, or delete it so that the next helm upgrade creates new keys"},
		{name: "active kid not in jwks", get: "present", secret: taskTokenSecretJSON("k2", p384JWKS), fails: true, stderr: "Repair the Secret, or delete it so that the next helm upgrade creates new keys"},
		{
			name: "jwks key is P-256", get: "present", fails: true, stderr: "not an EC P-384 key with alg ES384. Repair the Secret, or delete it so that the next helm upgrade creates new keys",
			secret: taskTokenSecretJSON("k1", `{"keys":[{"kty":"EC","crv":"P-256","kid":"k1","alg":"ES256"}]}`),
		},
		{
			name: "second jwks key is ES256", get: "present", fails: true, stderr: "not an EC P-384 key with alg ES384",
			secret: taskTokenSecretJSON("k1", `{"keys":[{"kty":"EC","crv":"P-384","kid":"k1","alg":"ES384"},{"kty":"EC","crv":"P-384","kid":"k2","alg":"ES256"}]}`),
		},
		{name: "kubectl fails", get: "error", fails: true, stderr: "Forbidden"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The key generation uses GNU base64 and stat, as in the container-tools image.
			if tc.gnuTools && (exec.Command("base64", "-w0").Run() != nil || exec.Command("stat", "-c", "%s", ".").Run() != nil) {
				t.Skip("GNU base64 and stat are not available")
			}
			binDir := t.TempDir()
			logFile := filepath.Join(binDir, "kubectl.log")
			outDir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(binDir, "kubectl"), []byte(fakeKubectl), 0o755))

			cmd := exec.Command("bash", "../scripts/job-ai-task-token-keys.sh")
			cmd.Env = append(os.Environ(),
				"PATH="+binDir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"SECRET_NAME="+taskTokenSecret,
				"NAMESPACE=test",
				"FAKE_KUBECTL_LOG="+logFile,
				"FAKE_KUBECTL_GET="+tc.get,
				"FAKE_KUBECTL_SECRET="+tc.secret,
				"FAKE_KUBECTL_OUT="+outDir,
			)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			err := cmd.Run()
			if tc.fails {
				require.Error(t, err)
			} else {
				require.NoError(t, err, stderr.String())
			}
			assert.Contains(t, stderr.String(), tc.stderr)
			assert.NotContains(t, stderr.String(), "backup")

			calls, err := os.ReadFile(logFile)
			require.NoError(t, err)
			assert.Contains(t, string(calls), "get secret "+taskTokenSecret+" -n test --ignore-not-found -o json")
			assert.Equal(t, tc.creates, strings.Contains(string(calls), "create -f "), "kubectl create -f called")
			if tc.creates {
				assertGeneratedTaskTokenKeys(t, outDir)
			}
		})
	}
}

const p384JWKS = `{"keys":[{"kty":"EC","crv":"P-384","kid":"k1","alg":"ES384","use":"sig"}]}`

// assertGeneratedTaskTokenKeys checks that the generated JWKS holds the public key of the generated private key.
func assertGeneratedTaskTokenKeys(t *testing.T, dir string) {
	t.Helper()
	var jwks struct {
		Keys []map[string]string `json:"keys"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "jwks.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &jwks))
	require.Len(t, jwks.Keys, 1)
	jwk := jwks.Keys[0]
	assert.Equal(t, map[string]string{"kty": "EC", "crv": "P-384", "alg": "ES384", "use": "sig"},
		map[string]string{"kty": jwk["kty"], "crv": jwk["crv"], "alg": jwk["alg"], "use": jwk["use"]})
	x, err := base64.RawURLEncoding.DecodeString(jwk["x"])
	require.NoError(t, err)
	y, err := base64.RawURLEncoding.DecodeString(jwk["y"])
	require.NoError(t, err)
	require.Len(t, x, 48)
	require.Len(t, y, 48)

	thumbprint := sha256.Sum256([]byte(`{"crv":"P-384","kty":"EC","x":"` + jwk["x"] + `","y":"` + jwk["y"] + `"}`))
	assert.Equal(t, base64.RawURLEncoding.EncodeToString(thumbprint[:]), jwk["kid"])
	activeKid, err := os.ReadFile(filepath.Join(dir, "active-kid"))
	require.NoError(t, err)
	assert.Equal(t, jwk["kid"], string(activeKid))

	pemData, err := os.ReadFile(filepath.Join(dir, "private-key.pem"))
	require.NoError(t, err)
	block, _ := pem.Decode(pemData)
	require.NotNil(t, block)
	require.Equal(t, "PRIVATE KEY", block.Type)
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	require.NoError(t, err)
	privateKey, ok := parsed.(*ecdsa.PrivateKey)
	require.True(t, ok, "private key is an EC key")
	require.Equal(t, elliptic.P384(), privateKey.Curve)

	// The SPKI of the private key with X || Y replaced by the JWK coordinates.
	spki, err := x509.MarshalPKIXPublicKey(privateKey.Public())
	require.NoError(t, err)
	fromJWK := append(append(append([]byte{}, spki[:len(spki)-96]...), x...), y...)
	publicKey, err := x509.ParsePKIXPublicKey(fromJWK)
	require.NoError(t, err)
	digest := sha512.Sum384([]byte("task-token-key-check"))
	signature, err := ecdsa.SignASN1(rand.Reader, privateKey, digest[:])
	require.NoError(t, err)
	assert.True(t, ecdsa.VerifyASN1(publicKey.(*ecdsa.PublicKey), digest[:], signature), "the JWKS key verifies an ES384 signature of the private key")
}
