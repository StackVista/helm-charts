package test

import (
	"strings"
	"testing"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/builtin"
	"github.com/expr-lang/expr/vm"
	"github.com/gruntwork-io/terratest/modules/helm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/StackVista/DevOps/helm-charts/helmtestutil"
)

const annotationPodIP = "10.1.2.3"

// annotationExpressions compiles the receiver_creator rule and scrape_configs expressions as
// receivercreator v0.166.0 does (rules.go, template_functions.go, config_expansion.go).
func annotationExpressions(t *testing.T, config nodeCollectorConfig, collectorEnv ...string) (*vm.Program, *vm.Program) {
	t.Helper()
	template := config.Receivers["receiver_creator/ad"].(map[string]any)["receivers"].(map[string]any)["prometheus/ad"].(map[string]any)
	rule, err := expr.Compile(template["rule"].(string), expr.DisableBuiltin("type"),
		expr.Function("typeOf", func(p ...any) (any, error) { return builtin.Type(p[0]), nil }, new(func(any) string)))
	require.NoError(t, err)
	scrapeConfigs := template["config"].(map[string]any)["config"].(map[string]any)["scrape_configs"].(string)
	require.True(t, strings.HasPrefix(scrapeConfigs, "`") && strings.HasSuffix(scrapeConfigs, "`"), "scrape_configs must be one expression to keep its list type")
	// The collector expands ${env:NAME} in its config before receiver_creator sees the expression.
	scrapeConfigs = strings.NewReplacer(collectorEnv...).Replace(scrapeConfigs)
	program, err := expr.Compile(strings.Trim(scrapeConfigs, "`"),
		expr.Function("joinHostPort", func(p ...any) (any, error) { return nil, nil }, new(func(any, any) string)))
	require.NoError(t, err)
	return rule, program
}

// scrapeJobs evaluates the template for one pod.container endpoint; nil means the rule does not match.
func scrapeJobs(t *testing.T, rule, program *vm.Program, container string, annotations map[string]string) []map[string]any {
	t.Helper()
	env := map[string]any{
		"type": "pod.container", "endpoint": annotationPodIP, "id": "id",
		"container_name": container, "container_id": "cid", "container_image": "registry.example.com/app:1.0",
		"pod": map[string]any{"uid": "uid", "name": "app-0", "namespace": "obs", "labels": map[string]string{}, "annotations": annotations},
	}
	matched, err := expr.Run(rule, env)
	require.NoError(t, err)
	if matched != true {
		return nil
	}
	out, err := expr.Run(program, env)
	require.NoError(t, err)
	var jobs []map[string]any
	for _, job := range out.([]any) {
		jobs = append(jobs, job.(map[string]any))
	}
	return jobs
}

func v1Check(container, checkNames, instances string) map[string]string {
	prefix := "ad.stackstate.com/" + container
	return map[string]string{prefix + ".check_names": checkNames, prefix + ".init_configs": `[{}]`, prefix + ".instances": instances}
}

func merge(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func jobLabels(job map[string]any) map[string]any {
	return job["static_configs"].([]any)[0].(map[string]any)["labels"].(map[string]any)
}

func keepRegex(job map[string]any) string {
	return job["metric_relabel_configs"].([]any)[0].(map[string]any)["regex"].(string)
}

func TestNodeCollectorAnnotationChecksPipeline(t *testing.T) {
	config := nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml"))
	assert.Contains(t, config.Service.Extensions, "k8s_observer")
	assert.Equal(t, "${env:KUBE_NODE_NAME}", config.Extensions["k8s_observer"].(map[string]any)["node"])
	pipeline := config.Service.Pipelines["metrics/annotation-checks"]
	assert.Equal(t, []string{"receiver_creator/ad"}, pipeline.Receivers)
	assert.Equal(t, []string{"memory_limiter", "filter/ad-internal", "groupbyattrs/ad", "transform/ad-pre", "k8simageid", "k8sattributes", "transform/node-identity", "transform/ad-shape", "filter/ad-originals", "transform/agent-v2-labels", "transform/ad-labels", "batch"}, pipeline.Processors)
	assert.NotContains(t, pipeline.Processors, "filter/contract")
}

func TestNodeCollectorAnnotationChecksDisabled(t *testing.T) {
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml"},
		SetValues:   map[string]string{"otel.nodeCollector.annotationChecks.enabled": "false"},
	})
	config := nodeCollectorConfigFrom(t, helmtestutil.NewKubernetesResources(t, output))
	assert.NotContains(t, config.Receivers, "receiver_creator/ad")
	assert.NotContains(t, config.Extensions, "k8s_observer")
	assert.NotContains(t, config.Service.Extensions, "k8s_observer")
	assert.NotContains(t, config.Service.Pipelines, "metrics/annotation-checks")
}

// Annotations as the platform chart sets them, plus the customer forms Agent V2 accepts.
func TestNodeCollectorAnnotationChecksTemplate(t *testing.T) {
	rule, program := annotationExpressions(t, nodeCollectorConfigFrom(t, renderNodeCollector(t, "values/node-collector-enabled.yaml")))

	t.Run("platform server", func(t *testing.T) {
		jobs := scrapeJobs(t, rule, program, "server", v1Check("server", `["openmetrics"]`,
			`[ { "prometheus_url": "http://%%host%%:9404/metrics", "namespace": "stackstate", "metrics": ["jvm*", "stackstate*", "pekko_http_requests_active"] } ]`))
		require.Len(t, jobs, 1)
		job := jobs[0]
		assert.Equal(t, "ad/obs/app-0/server/0", job["job_name"])
		assert.Equal(t, "40s", job["scrape_interval"])
		assert.Equal(t, "http", job["scheme"])
		assert.Equal(t, "/metrics", job["metrics_path"])
		assert.Equal(t, []any{annotationPodIP + ":9404"}, job["static_configs"].([]any)[0].(map[string]any)["targets"])
		assert.Equal(t, map[string]any{"sts_ad_namespace": "stackstate", "sts_ad_renames": "{}", "sts_ad_type_overrides": "{}"}, jobLabels(job))
		assert.Equal(t, "(?:jvm.*|stackstate.*|pekko_http_requests_active)(?:_total|_bucket|_sum|_count)?", keepRegex(job))
		assert.Equal(t, "$${1}:bucket", job["metric_relabel_configs"].([]any)[1].(map[string]any)["replacement"])
	})

	t.Run("each container gets its own annotations", func(t *testing.T) {
		annotations := merge(
			v1Check("victoria-metrics-0-server", `["openmetrics"]`, `[ { "prometheus_url": "http://%%host%%:8428/metrics", "namespace": "stackstate", "metrics": ["vm*"] } ]`),
			v1Check("vmbackup", `["openmetrics"]`, `[ { "prometheus_url": "http://%%host%%:9746/metrics", "namespace": "stackstate", "metrics": ["supercronic_*"] } ]`),
		)
		server := scrapeJobs(t, rule, program, "victoria-metrics-0-server", annotations)
		backup := scrapeJobs(t, rule, program, "vmbackup", annotations)
		require.Len(t, server, 1)
		require.Len(t, backup, 1)
		assert.Equal(t, []any{annotationPodIP + ":8428"}, server[0]["static_configs"].([]any)[0].(map[string]any)["targets"])
		assert.Equal(t, []any{annotationPodIP + ":9746"}, backup[0]["static_configs"].([]any)[0].(map[string]any)["targets"])
		assert.Nil(t, scrapeJobs(t, rule, program, "sidecar", annotations))
	})

	t.Run("type overrides travel as a label", func(t *testing.T) {
		jobs := scrapeJobs(t, rule, program, "jmx-exporter", v1Check("jmx-exporter", `["openmetrics"]`,
			`[ { "prometheus_url": "http://%%host%%:5556/metrics", "namespace": "stackstate", "metrics": ["*"], "type_overrides": {"kafka_partitions_value": "gauge"} } ]`))
		require.Len(t, jobs, 1)
		assert.Equal(t, `{"kafka_partitions_value":"gauge"}`, jobLabels(jobs[0])["sts_ad_type_overrides"])
		assert.Equal(t, "(?:.*)(?:_total|_bucket|_sum|_count)?", keepRegex(jobs[0]))
	})

	t.Run("nested instances list", func(t *testing.T) {
		jobs := scrapeJobs(t, rule, program, "multi", v1Check("multi", `["openmetrics"]`,
			`[[ { "prometheus_url": "http://%%host%%:9100/metrics", "namespace": "a", "metrics": ["app_*"] }, { "prometheus_url": "https://%%host%%:9443/internal/metrics", "namespace": "b" } ]]`))
		require.Len(t, jobs, 2)
		assert.Equal(t, "ad/obs/app-0/multi/1", jobs[1]["job_name"])
		assert.Equal(t, "https", jobs[1]["scheme"])
		assert.Equal(t, "/internal/metrics", jobs[1]["metrics_path"])
		assert.Equal(t, "(?:.*)(?:_total|_bucket|_sum|_count)?", keepRegex(jobs[1]))
	})

	t.Run("only the openmetrics entries of several checks", func(t *testing.T) {
		jobs := scrapeJobs(t, rule, program, "app", v1Check("app", `["redisdb", "openmetrics"]`,
			`[ { "host": "%%host%%", "port": 6379 }, { "prometheus_url": "http://%%host%%:9121/metrics", "namespace": "redis" } ]`))
		require.Len(t, jobs, 1)
		assert.Equal(t, "redis", jobLabels(jobs[0])["sts_ad_namespace"])
	})

	t.Run("checks annotation with a rename", func(t *testing.T) {
		jobs := scrapeJobs(t, rule, program, "app", map[string]string{"ad.stackstate.com/app.checks": `{"openmetrics": {"init_config": {}, "instances": [ { "prometheus_url": "http://%%host%%:9200/metrics", "namespace": "app", "metrics": ["app_*", {"other_metric": "renamed_metric"}] } ]}}`})
		require.Len(t, jobs, 1)
		assert.Equal(t, `{"other_metric":"renamed_metric"}`, jobLabels(jobs[0])["sts_ad_renames"])
		assert.Equal(t, "(?:app_.*|other_metric)(?:_total|_bucket|_sum|_count)?", keepRegex(jobs[0]))
	})

	t.Run("not run", func(t *testing.T) {
		for name, annotations := range map[string]map[string]string{
			"openmetrics_endpoint, which Agent V2 rejects": v1Check("app", `["openmetrics"]`, `[ { "openmetrics_endpoint": "http://%%host%%:9100/metrics", "namespace": "app" } ]`),
			"another check":     v1Check("app", `["redisdb"]`, `[ { "host": "%%host%%", "port": 6379 } ]`),
			"another container": v1Check("other", `["openmetrics"]`, `[ { "prometheus_url": "http://%%host%%:9100/metrics" } ]`),
			"no annotations":    {},
		} {
			assert.Nil(t, scrapeJobs(t, rule, program, "app", annotations), name)
		}
	})
}

// %%env_<NAME>%% resolves from global.extraEnv, as Agent V2 resolved it from its own environment.
func TestNodeCollectorAnnotationChecksEnvironmentVariables(t *testing.T) {
	tricky := "a\"b\\c$d<e>`f"
	output := helmtestutil.RenderHelmTemplateOptsNoError(t, "suse-observability-agent", &helm.Options{
		ValuesFiles: []string{"values/minimal.yaml", "values/node-collector-enabled.yaml", "values/node-collector-extra-env.yaml"},
	})
	resources := helmtestutil.NewKubernetesResources(t, output)
	pod := resources.DaemonSets[nodeCollectorName].Spec.Template.Spec
	var secretVolume bool
	for _, v := range pod.Volumes {
		if v.Name == "extra-env" {
			secretVolume = true
			require.NotNil(t, v.Secret)
			require.Len(t, v.Secret.Items, 1, "only the global.extraEnv.secret keys")
			assert.Equal(t, "TOKEN", v.Secret.Items[0].Key)
		}
	}
	assert.True(t, secretVolume)

	config := nodeCollectorConfigFrom(t, resources)
	scrapeConfigs := config.Receivers["receiver_creator/ad"].(map[string]any)["receivers"].(map[string]any)["prometheus/ad"].(map[string]any)["config"].(map[string]any)["config"].(map[string]any)["scrape_configs"].(string)
	assert.NotContains(t, scrapeConfigs, "s3cret", "secret values stay out of the collector config")
	assert.NotContains(t, scrapeConfigs, "${env:", "values are not expanded into the expression at load")
	assert.Equal(t, 2, strings.Count(scrapeConfigs, "`"), "receiver_creator ends the expression at the first backtick")

	// The collector unescapes $$ when it loads the config.
	rule, program := annotationExpressions(t, config, "$$", "$")
	jobs := scrapeJobs(t, rule, program, "app", v1Check("app", `["openmetrics"]`,
		`[ { "prometheus_url": "https://%%host%%:443/metrics?tenant=%%env_TENANT%%&match[]=up&match[]=go", "namespace": "rancher", "extra_headers": { "Authorization": "Bearer %%env_TOKEN%%", "X-Tenant": "%%env_TENANT%%", "X-Tricky": "%%env_TRICKY%%" } } ]`))
	require.Len(t, jobs, 1)
	assert.Equal(t, "/metrics", jobs[0]["metrics_path"])
	assert.Equal(t, map[string]any{"tenant": []any{"acme"}, "match[]": []any{"up", "go"}}, jobs[0]["params"])
	assert.Equal(t, map[string]any{"type": "Bearer", "credentials_file": "/etc/extra-env/TOKEN"}, jobs[0]["authorization"])
	assert.Equal(t, map[string]any{
		"X-Tenant": map[string]any{"values": []any{"acme"}},
		"X-Tricky": map[string]any{"values": []any{tricky}},
	}, jobs[0]["http_headers"])

	jobs = scrapeJobs(t, rule, program, "app", v1Check("app", `["openmetrics"]`,
		`[ { "prometheus_url": "http://%%host%%:9100/metrics", "extra_headers": { "X-Api-Key": "%%env_TOKEN%%", "Authorization": "Token literal", "user-agent": "custom", "Host": "example.com" } } ]`))
	require.Len(t, jobs, 1)
	assert.Equal(t, map[string]any{"X-Api-Key": map[string]any{"files": []any{"/etc/extra-env/TOKEN"}}}, jobs[0]["http_headers"])
	assert.Equal(t, map[string]any{"type": "Token", "credentials": "literal"}, jobs[0]["authorization"])

	jobs = scrapeJobs(t, rule, program, "app", v1Check("app", `["openmetrics"]`,
		`[ { "prometheus_url": "http://%%host%%:9100/metrics", "extra_headers": { "Authorization": "Basic dXNlcjpwYTpzcw==" } } ]`))
	require.Len(t, jobs, 1)
	assert.Equal(t, map[string]any{"username": "user", "password": "pa:ss"}, jobs[0]["basic_auth"])
	assert.NotContains(t, jobs[0], "authorization")

	plain := scrapeJobs(t, rule, program, "app", v1Check("app", `["openmetrics"]`, `[ { "prometheus_url": "http://%%host%%:9100/metrics" } ]`))
	require.Len(t, plain, 1)
	for _, key := range []string{"authorization", "http_headers", "params"} {
		assert.NotContains(t, plain[0], key)
	}
}
