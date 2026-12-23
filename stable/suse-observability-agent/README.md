# suse-observability-agent

Helm chart for the SUSE observability Agent.

Current chart version is `1.9.24`

**Homepage:** <https://github.com/StackVista/suse-observability-agent>

## Requirements

| Repository | Name | Version |
|------------|------|---------|
| file://../../local/http-header-injector/ | httpHeaderInjectorWebhook(http-header-injector) | * |
| file://../../local/kubernetes-rbac-agent/ | kubernetes-rbac-agent | * |

## Node draining

On Kubernetes 1.27 and newer, all agent PodDisruptionBudgets default to
`unhealthyPodEvictionPolicy: AlwaysAllow`. Node drains can evict running, unready
pods while ready pods remain subject to the existing budget. The field is
omitted on older Kubernetes versions.

Each component exposes `podDisruptionBudget.unhealthyPodEvictionPolicy` under
`clusterAgent`, `checksAgent`, `otel.k8sResourceCollector`,
`otel.prometheusScraping.collector`, `otel.prometheusScraping.targetAllocator`
or `otel.telemetryGateway`. Set it to `IfHealthyBudget` to retain recovery
protection, or `null` to omit the field. Existing PDB creation conditions,
budgets and selectors are preserved.

## Node collector

The experimental native node collector is enabled with `otel.enabled=true` and
`global.features.experimentalOtelNodeCollector=true`. It replaces the node
agent's core agent container, so the node agent and the native pipeline never
both store metrics; the process agent keeps running. It runs as the image's
non-root user, mounts the host root read-only, and sends to the same OTLP
endpoint as the other OTel components.

## Required Values

Provide the following values directly, or use existing Secrets as described below:

* `stackstate.apiKey`
* `stackstate.cluster.name`
* `stackstate.url`

The parameter `stackstate.cluster.name` is entered when installing the Cluster Agent StackPack.

### Configuration from an existing Secret

For Fleet or other GitOps deployments, provide the API key, cluster name and URL
through a Secret in the agent's namespace instead of literal Helm values:

```yaml
global:
  apiKey:
    fromSecret: observability-agent-config
  clusterName:
    fromSecret: observability-agent-config
  url:
    fromSecret: observability-agent-config
```

The Secret must contain `STS_API_KEY`, `STS_CLUSTER_NAME` and `STS_URL`.
Each setting may reference a different Secret; Secret names support Helm templates.
`global.clusterName.fromSecret` takes precedence over `stackstate.cluster.name`,
and `global.url.fromSecret` takes precedence over `stackstate.url`. Either setting
can also be used independently with the remaining literal values.

Use the same cluster-name format as `stackstate.cluster.name` (lowercase letters,
digits, dots and dashes, starting and ending with a letter or digit). `STS_URL`
must be an HTTP(S) receiver URL without a trailing slash. Logs and OTel endpoints
are derived from it at runtime; explicit `otel.platformHttpOtlpEndpoint` and
`otel.platformGrpcOtlpEndpoint` overrides still take precedence.

The chart references the Secret without reading it during rendering, so Fleet
does not need access to its contents. Provision the Secret before the agent pods
start. Secret contents cannot be validated by Helm; restart agent workloads after
updating the Secret to refresh their environment variables.

### Installation with literal values

The recommended namespace for this chart is `suse-observability-agent`.

Install them on the command line on Helm with the following command:

```shell
helm install \
--namespace suse-observability-agent \
--create-namespace \
--set-string 'stackstate.apiKey'='<your-api-key>' \
--set-string 'stackstate.cluster.name'='<your-cluster-name>' \
--set-string 'stackstate.url'='<your-stackstate-url>' \
stackstate/suse-observability-agent
```

## Recommended Values

It is also recommended that you set a value for `stackstate.cluster.authToken`. If it is not provided, a value will be generated for you, but the value will change each time an upgrade is performed.

The command for **also** installing with a set token would be:

```shell
helm install \
--namespace suse-observability-agent \
--create-namespace \
--set-string 'stackstate.apiKey'='<your-api-key>' \
--set-string 'stackstate.cluster.name'='<your-cluster-name>' \
--set-string 'stackstate.cluster.authToken'='<your-cluster-token>' \
--set-string 'stackstate.url'='<your-stackstate-url>' \
stackstate/suse-observability-agent
```

## Custom CA certificates

Every agent component mounts custom CA certificates at `/etc/pki/tls/certs`, alongside system trust.

## Container runtime sockets

The agents do not mount the Docker, containerd or CRI-O sockets. Container
metrics, process-to-container mapping and pod metadata come from cgroups, `/proc`
and the kubelet. The former `nodeAgent.containerRuntime.customSocketPath` and
`nodeAgent.containerRuntime.mountDefaultSockets` values are ignored.

Upgrading does not remove directories that previous chart versions left at the
default socket paths on the nodes.

## Telemetry gateway trace sampling

Configure `otel.telemetryGateway.traceSampling.decisionWait` with a positive
duration, `numTraces` with a positive trace-entry capacity, and
`decisionCache.sampledCacheSize` / `decisionCache.nonSampledCacheSize` with
nonnegative counts of remembered keep / drop decisions. Cache sizes of zero
disable the caches. The defaults preserve the existing 10-second wait, 50,000
trace entries per pod, and disabled decision caches. Larger buffers, caches,
or waiting periods require more memory.

Keep `otel.telemetryGateway.replicaCount` at `1`; horizontal scaling with correct
tail sampling is currently unsupported. The gateway Service does not route by
trace ID, so multiple replicas can produce inconsistent sampling decisions.
A PodDisruptionBudget does not prevent this.

## OpenTelemetry pod logs

The logs Collector requires capability discovery, native export and the delivery
and shutdown fixes. Before this chart can be merged or released, the selected
Collector release must be published and qualified, a compatible released RBAC image
adopted, and full bundle validation and product acceptance completed.

Upgrade note: the RBAC agent's updated capability client rejects Receiver
redirects. Configure the final Receiver ingest URL in `stackstate.url` or its
backing Secret before adopting the updated RBAC image.

`global.features.experimentalOtelLogsAgent: true` allows the OpenTelemetry logs
collector. The flag is false by default. `logsAgent.enabled` controls Promtail;
`otelLogsAgent.enabled` controls OpenTelemetry once the flag is set. Both enable
settings default to true, so setting only the flag runs both collectors side by
side; set `logsAgent.enabled: false` to replace Promtail. The OTel collector uses
its own `<release>-otel-logs-agent` DaemonSet, ConfigMap, ServiceAccount and RBAC.
Both are independent of `otel.enabled`.

Configure each collector through its own values section, including resources,
scheduling, Pod labels/annotations and ServiceAccount annotations. With the default
`otelLogsAgent.exportMode: auto`, the OTel collector queries the Receiver's
authenticated `/features` endpoint at startup and selects Promtail-compatible
Kubernetes logs or native OTLP export. A stable capability change requests a
drained container restart; it does not switch routes within the running process.
`exportMode: promtail` or `native` fixes the destination and never queries
`/features`.

Use an ingest URL ending in `/stsAgent` for `stackstate.url`. The native endpoint
uses `otel.platformHttpOtlpEndpoint`, then `otel.platformGrpcOtlpEndpoint`, or the
ingest URL plus `/otel`. These overrides do not change discovery or Promtail-compatible export.
The HTTP exporter appends `/v1/logs`. All clients use `global.proxy.url`, custom
certificates and the combined global/`otelLogsAgent` TLS verification setting. gRPC
uses `HTTPS_PROXY` with an `http://` CONNECT proxy; use HTTP OTLP export when the
proxy itself requires TLS (`https://`). Enable `global.customCertificates` with
inline `pemData` or an existing `configMapName`. All certificate files from the
ConfigMap are mounted read-only at `/etc/pki/tls/certs`, alongside system trust;
inline PEM is stored as `tls.pem`. Restart the pods after changing an external CA
ConfigMap; external changes do not trigger a chart checksum or live trust reload.

Checkpoints and restart metadata use an `emptyDir`. Container restart preserves
it; Pod replacement, switching from Promtail, rollback and re-enablement can replay
available logs. Promtail offsets are not converted. The collector reads existing
files from the beginning when checkpoints are absent. Export retries can also
produce duplicates. Collection excludes the logs agent's own container.

The Filelog container uses Promtail's existing root, unprivileged SELinux context
and read-only host mounts. Its memory limiter uses two-thirds of
`otelLogsAgent.resources.limits.memory`, with one-sixth reserved for spikes. A memory
limit is required. Health probes distinguish readiness from liveness so export
outages do not trigger liveness restarts. Metrics use the existing OpenMetrics
scrape annotations, independently of other OTel workloads.

The Collector fixes capability-query bounds, polling jitter, stable observations
and restart cooldown internally. Filelog and export bounds are fixed in
`templates/otel/logsagent/configmap.yaml` for this experimental iteration. Export
is synchronous, with both exporter queues disabled and no asynchronous batch
processor. The connector owns delivery admission and drain for both routes. The
fixed pod termination grace allows in-flight exports to finish.

Select its image through `otelLogsAgent.image` and configure pull secrets through
`otelLogsAgent.image.pullSecretName` or `global.imagePullSecrets`;
`logsAgent.image` remains the Promtail image.
The installation image scripts enumerate both modes and accept
additional Helm arguments after `--`, including separate image overrides.

## Integration overlays

The `integrations/` directory contains opt-in values overlays that pre-configure the `k8sResourceCollector` for individual SUSE stackpacks. Each overlay enables the API groups consumed by that stackpack's component- and relation-mappings under both `crdDiscovery.apiGroupFilters.include` and `rbac.crdApiGroups` (the latter only matters when `rbac.useWildcard: false`).

Available overlays:

* `integrations/suse-runtime-enforcer.yaml`
* `integrations/suse-admission-controller.yaml`
* `integrations/suse-virtualization.yaml`
* `integrations/suse-sbom-scanner.yaml`
* `integrations/suse-bundle.yaml` — convenience overlay combining all of the above

Apply one or more with `-f`:

```shell
helm install \
--namespace suse-observability-agent \
--create-namespace \
--set-string 'stackstate.apiKey'='<your-api-key>' \
--set-string 'stackstate.cluster.name'='<your-cluster-name>' \
--set-string 'stackstate.url'='<your-stackstate-url>' \
-f integrations/suse-runtime-enforcer.yaml \
-f integrations/suse-admission-controller.yaml \
stackstate/suse-observability-agent
```

Overlays use map-shaped values, so combining multiple overlays (or layering them on top of your own `apiGroupFilters` / `crdApiGroups` entries) is additive. Listing an API group on a cluster that does not have the corresponding CRDs installed is harmless — the receiver only watches resources that actually exist.

## CollectionDeclaration declarations

Top-level `installCrds` controls installation of SUSE Observability CRDs when OTel
is enabled. It defaults to `true` and covers CollectionDeclaration and the agent's
capability marker, SUSEObservabilityAgent. The marker is installed only when
Prometheus scraping or the telemetry gateway is enabled; it has no keep flag.
Prometheus Operator CRDs have a separate
`otel.prometheusScraping.monitorCrds.enabled` opt-in. The collector retains
permission to read declarations and write status when `installCrds: false`, so
it can use an externally installed CRD.

With `rbac.useWildcard: false`, declarations do not grant access to their selected
types. An administrator must grant the collector's ServiceAccount `get`, `list`
and `watch` on those types. Separate Roles or ClusterRoles and bindings can be
managed as GitOps manifests; no additional chart is required. The
[upcoming customer guide](https://github.com/rancher/stackstate-product-docs/pull/496)
includes exact KubeVirt grants, namespace bindings and authorization checks.
API group includes also select baseline resources, so they are not a
permissions-only setting.

The default lifecycle settings are:

```yaml
installCrds: true
otel:
  k8sResourceCollector:
    collectionDeclarations:
      keep: true
```

`otel.k8sResourceCollector.collectionDeclarations.keep: true` preserves the CRD
on uninstall or when disabling installation. It does not prevent schema upgrades.
If an existing release used `keep: false`, first upgrade it with `keep: true`,
then disable installation in a second upgrade. Helm uses the previous release's
keep annotation when removing the CRD.
Helm's `--skip-crds` does not skip this CRD because it is installed as a template.
For an externally managed CRD or another agent release, set top-level
`installCrds: false`.
Declaration reads and status writes remain granted. One release should own the
cluster-wide CRD.

To move ownership of a retained or manually installed CRD, first verify that its
schema is compatible and that the previous owning release no longer manages it.
Then assign the intended release name and namespace before installing:

```shell
kubectl label crd collectiondeclarations.observability.suse.com \
  app.kubernetes.io/managed-by=Helm --overwrite
kubectl annotate crd collectiondeclarations.observability.suse.com \
  meta.helm.sh/release-name=<release-name> \
  meta.helm.sh/release-namespace=<release-namespace> --overwrite
```

Setting `otel.k8sResourceCollector.collectionDeclarations.keep: false` allows Helm to delete the CRD and
all its declarations, including those created by integration charts.

### Upgrade permissions

Upgrading with OTel enabled now installs the CollectionDeclaration CRD by default.
The installer needs cluster-scoped CRD permissions. Helm checks whether the CRD
already exists, so an installer without read permissions receives:

```text
customresourcedefinitions.apiextensions.k8s.io "collectiondeclarations.observability.suse.com" is forbidden: User "<installer>" cannot get resource "customresourcedefinitions" in API group "apiextensions.k8s.io" at the cluster scope
```

Ask a cluster administrator to grant the installer CRD permissions, or upgrade
with `--set installCrds=false` and have the administrator manage the CRD separately.
The collector retains declaration read/status permissions and existing YAML
collection. Prometheus Operator CRDs remain a separate opt-in.

## OTel Prometheus scraping

When `otel.enabled=true` (default=false) and `otel.prometheusScraping.enabled=true` (default=true), the chart deploys an OpenTelemetry Collector based metrics scraper plus a Target Allocator that discovers `ServiceMonitor`, `PodMonitor` and `Probe` resources and distributes their scrape targets across collector pods. `Probe` resources need a separately deployed blackbox exporter; the chart does not ship one.

### Opting monitors in

By default the Target Allocator only picks up monitors that carry the `observability.suse.com/agent: scrape` label. Customize via `otel.prometheusScraping.targetAllocator.prometheusCR.serviceMonitorSelector`, `podMonitorSelector` and `probeSelector`.

### Endpoint auth (basicAuth, bearerTokenSecret, oauth2, tlsConfig)

The Target Allocator has no cluster-wide secrets access. When a `ServiceMonitor` or `PodMonitor` references an endpoint auth secret, you must:

1. List the secret's namespace in `otel.prometheusScraping.targetAllocator.prometheusCR.secretNamespaces`.
2. Deploy a `Role` and `RoleBinding` in that namespace granting the Target Allocator's `ServiceAccount` (which lives in the chart's release namespace) read access to secrets.

#### Securing credentials in transit (mTLS)

By default, `otel.prometheusScraping.targetAllocator.allowInsecureAuthSecrets=false` and `otel.prometheusScraping.targetAllocator.mtlsEnabled=false`. In this state the Target Allocator will not serve auth secrets to collectors at all, so ServiceMonitors and PodMonitors that reference secrets require one of the two options below.

**Option 1 — mTLS (recommended):** Enable mTLS so secrets are served over a mutually authenticated TLS connection. Requires cert-manager.

```yaml
otel:
  prometheusScraping:
    targetAllocator:
      mtlsEnabled: true
      allowInsecureAuthSecrets: false  # default, explicit for clarity
```

**Option 2 — plain HTTP (only for isolated clusters):** Allow secrets to be served over plain HTTP by setting `allowInsecureAuthSecrets=true`. Credentials will travel unencrypted between pods.

```yaml
otel:
  prometheusScraping:
    targetAllocator:
      allowInsecureAuthSecrets: true
```

#### Full example (without mTLS)

Assume the chart is installed as release `suse-observability-agent` in namespace `suse-observability-agent`, and you want to scrape an application in namespace `payments` whose `/metrics` endpoint requires a bearer token:

```yaml
# Helm values
otel:
  prometheusScraping:
    enabled: true
    targetAllocator:
      prometheusCR:
        secretNamespaces:
          - payments
```

```yaml
# Resources you apply in the payments namespace
apiVersion: v1
kind: Secret
metadata:
  name: payments-metrics-auth
  namespace: payments
type: Opaque
stringData:
  token: <bearer-token>
---
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: payments-api
  namespace: payments
  labels:
    observability.suse.com/agent: scrape
spec:
  selector:
    matchLabels:
      app: payments-api
  endpoints:
    - port: metrics
      path: /metrics
      bearerTokenSecret:
        name: payments-metrics-auth
        key: token
---
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: suse-observability-agent-otel-target-allocator-secrets
  namespace: payments
rules:
  - apiGroups: [""]
    resources: ["secrets"]
    verbs: ["get", "list", "watch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata:
  name: suse-observability-agent-otel-target-allocator-secrets
  namespace: payments
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: Role
  name: suse-observability-agent-otel-target-allocator-secrets
subjects:
  - kind: ServiceAccount
    name: suse-observability-agent-otel-target-allocator
    namespace: suse-observability-agent
```

Repeat the `Role`+`RoleBinding` per namespace listed in `secretNamespaces`. The `ServiceAccount` subject always lives in the chart's release namespace; only the `Role`/`RoleBinding` move to the secret's namespace.

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| all.fullPrivilegesMode.enabled | bool | `false` | All agent pods run in full privileges mode (mainly used for debugging). |
| all.image.registry | string | `nil` | The image registry to use. |
| checksAgent.affinity | object | `{}` | Affinity settings for pod assignment. |
| checksAgent.checksTagCardinality | string | `"orchestrator"` | low, orchestrator or high. Orchestrator level adds pod_name, high adds display_container_name |
| checksAgent.config | object | `{"override":[]}` |  |
| checksAgent.config.override | list | `[]` | A list of objects containing three keys `name`, `path` and `data`, specifying filenames at specific paths which need to be (potentially) overridden using a mounted configmap |
| checksAgent.enabled | bool | `false` | Enable the checks agent, a separately deployed pod that runs the checks in `checksAgent.config.override`. |
| checksAgent.image.pullPolicy | string | `"IfNotPresent"` | Default container image pull policy. |
| checksAgent.image.repository | string | `"stackstate/stackstate-k8s-agent"` | Base container image repository. |
| checksAgent.image.tag | string | `"5ba1950f"` | Default container image tag. |
| checksAgent.livenessProbe.enabled | bool | `true` | Enable use of livenessProbe check. |
| checksAgent.livenessProbe.failureThreshold | int | `3` | `failureThreshold` for the liveness probe. |
| checksAgent.livenessProbe.initialDelaySeconds | int | `15` | `initialDelaySeconds` for the liveness probe. |
| checksAgent.livenessProbe.periodSeconds | int | `15` | `periodSeconds` for the liveness probe. |
| checksAgent.livenessProbe.successThreshold | int | `1` | `successThreshold` for the liveness probe. |
| checksAgent.livenessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the liveness probe. |
| checksAgent.logLevel | string | `"INFO"` | Logging level for checks agent processes. |
| checksAgent.nodeSelector | object | `{}` | Node labels for pod assignment. |
| checksAgent.podAnnotations | object | `{}` | Additional annotations on the checks agent pods. |
| checksAgent.podDisruptionBudget.unhealthyPodEvictionPolicy | string | `"AlwaysAllow"` |  |
| checksAgent.podLabels | object | `{}` | Additional labels on the checks agent pods. |
| checksAgent.priorityClassName | string | `""` | Priority class for checks agent pods. |
| checksAgent.readinessProbe.enabled | bool | `true` | Enable use of readinessProbe check. |
| checksAgent.readinessProbe.failureThreshold | int | `3` | `failureThreshold` for the readiness probe. |
| checksAgent.readinessProbe.initialDelaySeconds | int | `15` | `initialDelaySeconds` for the readiness probe. |
| checksAgent.readinessProbe.periodSeconds | int | `15` | `periodSeconds` for the readiness probe. |
| checksAgent.readinessProbe.successThreshold | int | `1` | `successThreshold` for the readiness probe. |
| checksAgent.readinessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the readiness probe. |
| checksAgent.replicas | int | `1` | Number of checks agent pods to schedule |
| checksAgent.resources.limits.cpu | string | `"400m"` | CPU resource limits. |
| checksAgent.resources.limits.memory | string | `"600Mi"` | Memory resource limits. |
| checksAgent.resources.requests.cpu | string | `"20m"` | CPU resource requests. |
| checksAgent.resources.requests.memory | string | `"512Mi"` | Memory resource requests. |
| checksAgent.serviceaccount.annotations | object | `{}` | Annotations for the service account for the checks agent pods |
| checksAgent.skipSslValidation | bool | `false` | Set to true if self signed certificates are used. |
| checksAgent.strategy | object | `{"type":"RollingUpdate"}` | The strategy for the Deployment object. |
| checksAgent.tolerations | list | `[]` | Toleration labels for pod assignment. |
| clusterAgent.affinity | object | `{}` | Affinity settings for pod assignment. |
| clusterAgent.collection.kubeStateMetrics.annotationsAsTags | object | `{}` | Extra annotations to collect from resources and to turn into tags. |
| clusterAgent.collection.kubeStateMetrics.enabled | bool | `true` | Enable / disable the cluster agent kube-state-metrics collection. |
| clusterAgent.collection.kubeStateMetrics.labelsAsTags | object | `{}` | Extra labels to collect from resources and to turn into StackState tag. # It has the following structure: # labelsAsTags: #   <resource1>:        # can be pod, deployment, node, etc. #     <label1>: <tag1>  # where <label1> is the kubernetes label and <tag1> is the StackState tag #     <label2>: <tag2> #   <resource2>: #     <label3>: <tag3> # # Warning: the label must match the transformation done by kube-state-metrics, # for example tags.example/version becomes tags_example_version. |
| clusterAgent.collection.kubernetesEvents | bool | `true` | Enable / disable the cluster agent events collection. |
| clusterAgent.collection.kubernetesMetrics | bool | `true` | Enable / disable the cluster agent metrics collection. |
| clusterAgent.collection.kubernetesResources.configmaps | bool | `true` | Enable / disable collection of ConfigMaps. |
| clusterAgent.collection.kubernetesResources.cronjobs | bool | `true` | Enable / disable collection of CronJobs. |
| clusterAgent.collection.kubernetesResources.daemonsets | bool | `true` | Enable / disable collection of DaemonSets. |
| clusterAgent.collection.kubernetesResources.deployments | bool | `true` | Enable / disable collection of Deployments. |
| clusterAgent.collection.kubernetesResources.endpoints | bool | `true` | Enable / disable collection of Endpoints. If endpoints are disabled it is not possible to connect a Service to Pods that serving it |
| clusterAgent.collection.kubernetesResources.horizontalpodautoscalers | bool | `true` | Enable / disable collection of HorizontalPodAutoscalers. |
| clusterAgent.collection.kubernetesResources.ingresses | bool | `true` | Enable / disable collection of Ingresses. |
| clusterAgent.collection.kubernetesResources.jobs | bool | `true` | Enable / disable collection of Jobs. |
| clusterAgent.collection.kubernetesResources.limitranges | bool | `true` | Enable / disable collection of LimitRanges. |
| clusterAgent.collection.kubernetesResources.namespaces | bool | `true` | Enable / disable collection of Namespaces. |
| clusterAgent.collection.kubernetesResources.persistentvolumeclaims | bool | `true` | Enable / disable collection of PersistentVolumeClaims. Disabling these makes it impossible to create relations between PersistentVolumes and pods |
| clusterAgent.collection.kubernetesResources.persistentvolumes | bool | `true` | Enable / disable collection of PersistentVolumes. |
| clusterAgent.collection.kubernetesResources.poddisruptionbudgets | bool | `true` | Enable / disable collection of PodDisruptionBudgets. |
| clusterAgent.collection.kubernetesResources.replicasets | bool | `true` | Enable / disable collection of ReplicaSets. |
| clusterAgent.collection.kubernetesResources.replicationcontrollers | bool | `true` | Enable / disable collection of ReplicationControllers. |
| clusterAgent.collection.kubernetesResources.resourcequotas | bool | `true` | Enable / disable collection of ResourceQuotas. |
| clusterAgent.collection.kubernetesResources.secrets | bool | `true` | Enable / disable collection of Secrets. |
| clusterAgent.collection.kubernetesResources.statefulsets | bool | `true` | Enable / disable collection of StatefulSets. |
| clusterAgent.collection.kubernetesResources.storageclasses | bool | `true` | Enable / disable collection of StorageClasses. |
| clusterAgent.collection.kubernetesResources.volumeattachments | bool | `true` | Enable / disable collection of Volume Attachments. Used to bind Nodes to Persistent Volumes. |
| clusterAgent.collection.kubernetesTimeout | int | `10` | Default timeout (in seconds) when obtaining information from the Kubernetes API. |
| clusterAgent.collection.kubernetesTopology | bool | `true` | Enable / disable the cluster agent topology collection. |
| clusterAgent.config | object | `{"configMap":{"maxDataSize":null},"events":{"categories":{}},"override":[],"topology":{"collectionInterval":90}}` |  |
| clusterAgent.config.configMap.maxDataSize | string | `nil` | Maximum amount of characters for the data property of a ConfigMap collected by the kubernetes topology check |
| clusterAgent.config.events.categories | object | `{}` | Custom mapping from Kubernetes event reason to StackState event category. Categories allowed: Alerts, Activities, Changes, Others |
| clusterAgent.config.override | list | `[]` | A list of objects containing three keys `name`, `path` and `data`, specifying filenames at specific paths which need to be (potentially) overridden using a mounted configmap |
| clusterAgent.config.topology.collectionInterval | int | `90` | Interval for running topology collection, in seconds |
| clusterAgent.enabled | bool | `true` | Enable / disable the cluster agent. The node agent depends on it, so disabling it also requires nodeAgent.enabled=false. |
| clusterAgent.image.pullPolicy | string | `"IfNotPresent"` | Default container image pull policy. |
| clusterAgent.image.repository | string | `"stackstate/stackstate-k8s-cluster-agent"` | Base container image repository. |
| clusterAgent.image.tag | string | `"5ba1950f"` | Default container image tag. |
| clusterAgent.livenessProbe.enabled | bool | `true` | Enable use of livenessProbe check. |
| clusterAgent.livenessProbe.failureThreshold | int | `3` | `failureThreshold` for the liveness probe. |
| clusterAgent.livenessProbe.initialDelaySeconds | int | `15` | `initialDelaySeconds` for the liveness probe. |
| clusterAgent.livenessProbe.periodSeconds | int | `15` | `periodSeconds` for the liveness probe. |
| clusterAgent.livenessProbe.successThreshold | int | `1` | `successThreshold` for the liveness probe. |
| clusterAgent.livenessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the liveness probe. |
| clusterAgent.logLevel | string | `"INFO"` | Logging level for stackstate-k8s-agent processes. |
| clusterAgent.nodeSelector | object | `{}` | Node labels for pod assignment. |
| clusterAgent.podAnnotations | object | `{}` | Additional annotations on the cluster agent pods. |
| clusterAgent.podDisruptionBudget.unhealthyPodEvictionPolicy | string | `"AlwaysAllow"` |  |
| clusterAgent.podLabels | object | `{}` | Additional labels on the cluster agent pods. |
| clusterAgent.priorityClassName | string | `""` | Priority class for stackstate-k8s-agent pods. |
| clusterAgent.readinessProbe.enabled | bool | `true` | Enable use of readinessProbe check. |
| clusterAgent.readinessProbe.failureThreshold | int | `3` | `failureThreshold` for the readiness probe. |
| clusterAgent.readinessProbe.initialDelaySeconds | int | `15` | `initialDelaySeconds` for the readiness probe. |
| clusterAgent.readinessProbe.periodSeconds | int | `15` | `periodSeconds` for the readiness probe. |
| clusterAgent.readinessProbe.successThreshold | int | `1` | `successThreshold` for the readiness probe. |
| clusterAgent.readinessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the readiness probe. |
| clusterAgent.replicaCount | int | `1` | Number of replicas of the cluster agent to deploy. |
| clusterAgent.resources.limits.cpu | string | `"400m"` | CPU resource limits. |
| clusterAgent.resources.limits.memory | string | `"800Mi"` | Memory resource limits. |
| clusterAgent.resources.requests.cpu | string | `"70m"` | CPU resource requests. |
| clusterAgent.resources.requests.memory | string | `"512Mi"` | Memory resource requests. |
| clusterAgent.service.port | int | `5005` | Change the Cluster Agent service port |
| clusterAgent.service.targetPort | int | `5005` | Change the Cluster Agent service targetPort |
| clusterAgent.serviceaccount.annotations | object | `{}` | Annotations for the service account for the cluster agent pods |
| clusterAgent.skipSslValidation | bool | `false` | If true, ignores the server certificate being signed by an unknown authority. |
| clusterAgent.strategy | object | `{"type":"RollingUpdate"}` | The strategy for the Deployment object. |
| clusterAgent.tolerations | list | `[]` | Toleration labels for pod assignment. |
| fullnameOverride | string | `""` | Override the fullname of the chart. |
| global.apiKey.fromSecret | string | `"{{ include \"stackstate-k8s-agent.secret.internal.name\" . }}"` | The secret from which the receiver api key is taken. Will execute as a template. Overriding this will allow setting the api key from an externally provided secret. The api key will be picked form the STS_API_KEY value |
| global.clusterAgentAuthToken.fromSecret | string | `"{{ include \"stackstate-k8s-agent.secret.internal.name\" . }}"` | The secret from from which the token for authenticating between node and cluster agent will be taken. Overriding this will allow setting the api key from an externally provided secret. The api key will be picked form the STS_CLUSTER_AGENT_AUTH_TOKEN value |
| global.clusterName.fromSecret | string | `""` | Name of an existing Secret containing STS_CLUSTER_NAME. Supports Helm templating. When set, takes precedence over stackstate.cluster.name. |
| global.customCertificates | object | `{"configMapName":"","enabled":false,"pemData":""}` | Custom certificates for HTTPS endpoints |
| global.customCertificates.configMapName | string | `""` | Name of existing ConfigMap containing certificates (exclusive with pemData) |
| global.customCertificates.enabled | bool | `false` | Enable custom certificate injection |
| global.customCertificates.pemData | string | `""` | PEM-encoded certificate data (exclusive with configMapName), will be stored as tls.pem |
| global.extraAnnotations | object | `{}` | Extra annotations added ta all resources created by the helm chart |
| global.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods. The node collector's Pod-annotation checks can send them to an annotated endpoint through `%%env_<NAME>%%`. |
| global.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object. The node collector's Pod-annotation checks can send them to an annotated endpoint through `%%env_<NAME>%%`. |
| global.extraLabels | object | `{}` | Extra labels added ta all resources created by the helm chart |
| global.features.experimentalOtelKubernetesClusterAgent | bool | `false` | Move the cluster agent's Kubernetes work to the OTel cluster collector, which sends it in the cluster agent's format through the Receiver intake. Disables the cluster agent's topology, events and kube-state-metrics checks. Requires otel.enabled, otel.k8sResourceCollector.enabled with leader election, and a stackstate.url ending in /stsAgent. Topology: always sends legacy topology without consulting /features. Adds cluster-wide watches for the collected kinds and disables the object payload budget. Sanitizes ConfigMaps and Secrets on ingestion: Secret data is replaced by its hash, and ConfigMap data is truncated as by the cluster agent, per clusterAgent.config.configMap.maxDataSize. Adds 512Mi to the cluster collector's memory limit. Events: watches Events and Pods (for OOM events) from the moment the collector leads; events while no collector leads are not sent. Uses clusterAgent.config.events.categories and otel.k8sResourceCollector.kubernetesTopology.clusterType. After turning it off, the platform accepts the cluster agent's topology again once the agent is its only recent producer, which can take several collection intervals. Kube-state-metrics: when clusterAgent.collection.kubeStateMetrics.enabled is true, the collector's stsksm receiver sends the kubernetes_state metrics over OTLP to the platform while it leads, for the same collectors and with OTel attributes alongside the existing labels, and adds another 512Mi to the cluster collector's memory limit. |
| global.features.experimentalOtelLogsAgent | bool | `false` | Allow the experimental OTel pod-log collector; it runs when otelLogsAgent.enabled is true, independently of logsAgent.enabled. |
| global.features.experimentalOtelNodeCollector | bool | `false` | Replace the node agent's kubelet, container and system checks with the experimental OTel node collector; it runs when otel.enabled and otel.nodeCollector.enabled are true. The process agent keeps running. |
| global.imagePullCredentials | object | `{}` | Globally define credentials for pulling images. |
| global.imagePullSecrets | list | `[]` | Secrets / credentials needed for container image registry. |
| global.imageRegistry | string | `"quay.io"` | The image registry to use. |
| global.proxy.url | string | `""` | Proxy for all traffic to stackstate |
| global.skipSslValidation | bool | `false` | Enable tls validation from client |
| global.url.fromSecret | string | `""` | Name of an existing Secret containing STS_URL. Supports Helm templating. When set, takes precedence over stackstate.url. |
| httpHeaderInjectorWebhook.certificatePrehook.image.repository | string | `"stackstate/container-tools"` |  |
| httpHeaderInjectorWebhook.certificatePrehook.image.tag | string | `"1.8.6-so85"` |  |
| httpHeaderInjectorWebhook.enabled | bool | `false` | Enable the webhook for injection http header injection sidecar proxy |
| httpHeaderInjectorWebhook.proxy.image.repository | string | `"stackstate/http-header-injector-proxy"` |  |
| httpHeaderInjectorWebhook.proxy.image.tag | string | `"1.39.6-so12"` |  |
| httpHeaderInjectorWebhook.proxyInit.image.repository | string | `"stackstate/http-header-injector-proxy-init"` |  |
| httpHeaderInjectorWebhook.proxyInit.image.tag | string | `"1.0.0-so25"` |  |
| httpHeaderInjectorWebhook.sidecarInjector.image.repository | string | `"stackstate/generic-sidecar-injector"` |  |
| httpHeaderInjectorWebhook.sidecarInjector.image.tag | string | `"9006bdaa-1215-release"` |  |
| installCrds | bool | `true` | Install SUSE Observability CRDs when OTel is enabled. Prometheus Operator CRDs remain controlled separately by otel.prometheusScraping.monitorCrds.enabled. |
| kubernetes-rbac-agent.clusterName.fromConfigMap | string | `"{{ include \"stackstate-k8s-agent.clusterName.configmap.internal.name\" . }}"` |  |
| kubernetes-rbac-agent.containers.rbacAgent.affinity | object | `{}` | Set affinity |
| kubernetes-rbac-agent.containers.rbacAgent.env | object | `{}` | Additional environment variables |
| kubernetes-rbac-agent.containers.rbacAgent.image.repository | string | `"stackstate/kubernetes-rbac-agent"` |  |
| kubernetes-rbac-agent.containers.rbacAgent.image.tag | string | `"e29a83cd-1204-release"` |  |
| kubernetes-rbac-agent.containers.rbacAgent.nodeSelector | object | `{}` | Set a nodeSelector |
| kubernetes-rbac-agent.containers.rbacAgent.podAnnotations | object | `{}` | Additional annotations on the pod |
| kubernetes-rbac-agent.containers.rbacAgent.podLabels | object | `{}` | Additional labels on the pod |
| kubernetes-rbac-agent.containers.rbacAgent.priorityClassName | string | `""` | Set priorityClassName |
| kubernetes-rbac-agent.containers.rbacAgent.resources.limits.memory | string | `"40Mi"` | Memory resource limits. |
| kubernetes-rbac-agent.containers.rbacAgent.resources.requests.memory | string | `"25Mi"` | Memory resource requests. |
| kubernetes-rbac-agent.containers.rbacAgent.tolerations | list | `[]` | Set tolerations |
| kubernetes-rbac-agent.enabled | bool | `true` |  |
| kubernetes-rbac-agent.roleType | string | `"scope"` |  |
| kubernetes-rbac-agent.url.fromConfigMap | string | `"{{ include \"stackstate-k8s-agent.url.configmap.internal.name\" . }}"` |  |
| logsAgent.affinity | object | `{}` | Affinity settings for pod assignment. |
| logsAgent.enabled | bool | `true` | Enable Promtail pod-log collection when the experimental OTel logs selector is false. |
| logsAgent.image.pullPolicy | string | `"IfNotPresent"` | Default container image pull policy. |
| logsAgent.image.repository | string | `"stackstate/promtail"` | Base container image repository. |
| logsAgent.image.tag | string | `"3.6.11-so57"` | Default container image tag. |
| logsAgent.nodeSelector | object | `{}` | Node labels for pod assignment. |
| logsAgent.podAnnotations | object | `{}` | Additional annotations on the logs agent pods. |
| logsAgent.podLabels | object | `{}` | Additional labels on the logs agent pods. |
| logsAgent.priorityClassName | string | `""` | Priority class for logsAgent pods. |
| logsAgent.resources.limits.cpu | string | `"200m"` | CPU resource limits. |
| logsAgent.resources.limits.memory | string | `"192Mi"` | Memory resource limits. |
| logsAgent.resources.requests.cpu | string | `"40m"` | CPU resource requests. |
| logsAgent.resources.requests.memory | string | `"100Mi"` | Memory resource requests. |
| logsAgent.serviceaccount.annotations | object | `{}` | Annotations for the service account for the daemonset pods |
| logsAgent.skipSslValidation | bool | `false` | If true, ignores the server certificate being signed by an unknown authority. |
| logsAgent.tolerations | list | `[]` | Toleration labels for pod assignment. |
| logsAgent.updateStrategy | object | `{"rollingUpdate":{"maxUnavailable":100},"type":"RollingUpdate"}` | The update strategy for the DaemonSet object. |
| nameOverride | string | `""` | Override the name of the chart. |
| nodeAgent.affinity | object | `{}` | Affinity settings for pod assignment. |
| nodeAgent.autoScalingEnabled | bool | `false` | Enable / disable autoscaling for the node agent pods. |
| nodeAgent.checksTagCardinality | string | `"orchestrator"` | low, orchestrator or high. Orchestrator level adds pod_name, high adds display_container_name |
| nodeAgent.config | object | `{"override":[]}` |  |
| nodeAgent.config.override | list | `[]` | A list of objects containing three keys `name`, `path` and `data`, specifying filenames at specific paths which need to be (potentially) overridden using a mounted configmap |
| nodeAgent.containerRuntime.hostProc | string | `"/proc"` |  |
| nodeAgent.containers.agent.env | object | `{}` | Additional environment variables for the agent container |
| nodeAgent.containers.agent.image.pullPolicy | string | `"IfNotPresent"` | Default container image pull policy. |
| nodeAgent.containers.agent.image.repository | string | `"stackstate/stackstate-k8s-agent"` | Base container image repository. |
| nodeAgent.containers.agent.image.tag | string | `"5ba1950f"` | Default container image tag. |
| nodeAgent.containers.agent.livenessProbe.enabled | bool | `true` | Enable use of livenessProbe check. |
| nodeAgent.containers.agent.livenessProbe.failureThreshold | int | `3` | `failureThreshold` for the liveness probe. |
| nodeAgent.containers.agent.livenessProbe.initialDelaySeconds | int | `15` | `initialDelaySeconds` for the liveness probe. |
| nodeAgent.containers.agent.livenessProbe.periodSeconds | int | `15` | `periodSeconds` for the liveness probe. |
| nodeAgent.containers.agent.livenessProbe.successThreshold | int | `1` | `successThreshold` for the liveness probe. |
| nodeAgent.containers.agent.livenessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the liveness probe. |
| nodeAgent.containers.agent.logLevel | string | `nil` | Set logging verbosity, valid log levels are: trace, debug, info, warn, error, critical, and off # If not set, fall back to the value of agent.logLevel. |
| nodeAgent.containers.agent.readinessProbe.enabled | bool | `true` | Enable use of readinessProbe check. |
| nodeAgent.containers.agent.readinessProbe.failureThreshold | int | `3` | `failureThreshold` for the readiness probe. |
| nodeAgent.containers.agent.readinessProbe.initialDelaySeconds | int | `15` | `initialDelaySeconds` for the readiness probe. |
| nodeAgent.containers.agent.readinessProbe.periodSeconds | int | `15` | `periodSeconds` for the readiness probe. |
| nodeAgent.containers.agent.readinessProbe.successThreshold | int | `1` | `successThreshold` for the readiness probe. |
| nodeAgent.containers.agent.readinessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the readiness probe. |
| nodeAgent.containers.agent.resources.limits.cpu | string | `"270m"` | CPU resource limits. |
| nodeAgent.containers.agent.resources.limits.memory | string | `"420Mi"` | Memory resource limits. |
| nodeAgent.containers.agent.resources.requests.cpu | string | `"20m"` | CPU resource requests. |
| nodeAgent.containers.agent.resources.requests.memory | string | `"180Mi"` | Memory resource requests. |
| nodeAgent.containers.processAgent.enabled | bool | `true` | Enable / disable the process agent container. |
| nodeAgent.containers.processAgent.env | object | `{}` | Additional environment variables for the process-agent container |
| nodeAgent.containers.processAgent.image.pullPolicy | string | `"IfNotPresent"` | Process-agent container image pull policy. |
| nodeAgent.containers.processAgent.image.registry | string | `nil` |  |
| nodeAgent.containers.processAgent.image.repository | string | `"stackstate/stackstate-k8s-process-agent"` | Process-agent container image repository. |
| nodeAgent.containers.processAgent.image.tag | string | `"671ba409"` | Default process-agent container image tag. |
| nodeAgent.containers.processAgent.logLevel | string | `nil` | Set logging verbosity, valid log levels are: trace, debug, info, warn, error, critical, and off # If not set, fall back to the value of agent.logLevel. |
| nodeAgent.containers.processAgent.procVolumeReadOnly | bool | `true` | Configure whether /host/proc is read only for the process agent container |
| nodeAgent.containers.processAgent.resources.limits.cpu | string | `"125m"` | CPU resource limits. |
| nodeAgent.containers.processAgent.resources.limits.memory | string | `"400Mi"` | Memory resource limits. |
| nodeAgent.containers.processAgent.resources.requests.cpu | string | `"25m"` | CPU resource requests. |
| nodeAgent.containers.processAgent.resources.requests.memory | string | `"128Mi"` | Memory resource requests. |
| nodeAgent.enabled | bool | `true` | Enable / disable the node agent. The cluster agent cannot be disabled while this is enabled, because the node agent then falls back to reading cluster-wide metadata from the API server itself. |
| nodeAgent.httpTracing.enabled | bool | `true` | Enable / disable the process-agent HTTP tracing. |
| nodeAgent.logLevel | string | `"INFO"` | Logging level for agent processes. |
| nodeAgent.nodeSelector | object | `{}` | Node labels for pod assignment. |
| nodeAgent.podAnnotations | object | `{}` | Additional annotations on the node agent pods. |
| nodeAgent.podLabels | object | `{}` | Additional labels on the node agent pods. |
| nodeAgent.priorityClassName | string | `""` | Priority class for nodeAgent pods. |
| nodeAgent.protocolInspection.enabled | bool | `true` | Enable / disable the nodeAgent protocol inspection. |
| nodeAgent.scaling.autoscalerLimits.agent.maximum.cpu | string | `"200m"` | Maximum CPU resource limits for main agent. |
| nodeAgent.scaling.autoscalerLimits.agent.maximum.memory | string | `"450Mi"` | Maximum memory resource limits for main agent. |
| nodeAgent.scaling.autoscalerLimits.agent.minimum.cpu | string | `"20m"` | Minimum CPU resource limits for main agent. |
| nodeAgent.scaling.autoscalerLimits.agent.minimum.memory | string | `"180Mi"` | Minimum memory resource limits for main agent. |
| nodeAgent.scaling.autoscalerLimits.processAgent.maximum.cpu | string | `"200m"` | Maximum CPU resource limits for process agent. |
| nodeAgent.scaling.autoscalerLimits.processAgent.maximum.memory | string | `"500Mi"` | Maximum memory resource limits for process agent. |
| nodeAgent.scaling.autoscalerLimits.processAgent.minimum.cpu | string | `"25m"` | Minimum CPU resource limits for process agent. |
| nodeAgent.scaling.autoscalerLimits.processAgent.minimum.memory | string | `"100Mi"` | Minimum memory resource limits for process agent. |
| nodeAgent.scc.enabled | bool | `false` | Enable / disable the installation of the SecurityContextConfiguration needed for installation on OpenShift. |
| nodeAgent.service | object | `{"annotations":{},"loadBalancerSourceRanges":["10.0.0.0/8"],"type":"ClusterIP"}` | The Kubernetes service for the agent |
| nodeAgent.service.annotations | object | `{}` | Annotations for the service |
| nodeAgent.service.loadBalancerSourceRanges | list | `["10.0.0.0/8"]` | The IP4 CIDR allowed to reach LoadBalancer for the service. For LoadBalancer type of service only. |
| nodeAgent.service.type | string | `"ClusterIP"` | Type of Kubernetes service: ClusterIP, LoadBalancer, NodePort |
| nodeAgent.serviceaccount.annotations | object | `{}` | Annotations for the service account for the agent daemonset pods |
| nodeAgent.skipKubeletTLSVerify | bool | `false` | Set to true if you want to skip kubelet tls verification. |
| nodeAgent.skipSslValidation | bool | `false` | Set to true if self signed certificates are used. |
| nodeAgent.tolerations | list | `[]` | Toleration labels for pod assignment. |
| nodeAgent.updateStrategy | object | `{"rollingUpdate":{"maxUnavailable":100},"type":"RollingUpdate"}` | The update strategy for the DaemonSet object. |
| nodeAgent.useHostNetwork | bool | `true` | Set to true if you want to deploy the node agent in the host network namespace. |
| nodeAgent.useHostPID | bool | `true` | Set to true if you want to deploy the node agent in the host PID namespace. |
| openShiftLogging.installSecret | bool | `false` | Install a secret for logging on openshift |
| otel.enabled | bool | `false` | Master switch for all OTel components. Set to true to activate OpenTelemetry based features. |
| otel.integrations.rancherAgent | bool | `false` | Enable Rancher Manager URL enrichment. When true, the collector reads the Rancher URL from a deployment in cattle-system and the cluster ID for the Harvester cluster from a secret.  Both are attached as resource attributes on all emitted log records. Defaults to false: on non-Rancher clusters the cattle-system namespace is absent so the necessary Role and RoleBinding cannot be created. |
| otel.integrations.suseAdmissionController | bool | `true` | Enable pre-configured API group filters for the SUSE Admission Controller (Kubewarden) stackpack. |
| otel.integrations.suseRuntimeEnforcer | bool | `true` | Enable pre-configured API group filters for the SUSE Runtime Enforcer stackpack. |
| otel.integrations.suseSbomScanner | bool | `false` | Enable pre-configured API group filters for the SUSE SBOM Scanner stackpack. |
| otel.integrations.suseVirtualization | bool | `true` | Enable pre-configured API group filters for the SUSE Virtualization (KubeVirt) stackpack. |
| otel.k8sResourceCollector.affinity | object | `{}` | Affinity settings for pod assignment. |
| otel.k8sResourceCollector.collectionDeclarations.keep | bool | `true` | Retain the installed CRD and declarations on uninstall or when disabling CRD installation. Only applies when installCrds=true. Setting false allows Helm to delete the CRD and all declarations, including those created by integration charts. |
| otel.k8sResourceCollector.crDiscovery.apiGroups.exclude | object | `{}` | Map of API group patterns (key) -> bool (enabled). Empty by default. |
| otel.k8sResourceCollector.crDiscovery.apiGroups.include | object | `{}` | Map of API group patterns (key) -> bool (enabled). Used for both CR filtering and restricted RBAC. Supports wildcards like "*.suse.com" for filtering, but restricted RBAC (rbac.useWildcard=false) can only render exact API groups or "*". Set a key to false in an override values file to disable a default. An empty include disables group-based baseline CR collection. Common SUSE integration API groups are added by the enabled integrations. |
| otel.k8sResourceCollector.crDiscovery.discoveryMode | string | `"api_groups"` | CR discovery mode: "api_groups" (filtered custom resources) or "all" (watch all custom resources). CRDs are always watched and forwarded. |
| otel.k8sResourceCollector.crDiscovery.snapshotInterval | string | `"5m"` | Interval for periodic snapshot emission from the informer cache (default: 5m, min: 1m) |
| otel.k8sResourceCollector.dataLimits.maxCrTotalDataSizeBytes | int | `10485760` | Total serialized payload budget, in bytes, for CR-discovered Custom Resources per collection cycle. Default: 10 MiB. CRs are considered smallest-first, then by stable identity; CRs that do not fit are dropped and counted in receiver metrics. |
| otel.k8sResourceCollector.dataLimits.maxObjectTotalDataSizeBytes | int | `10485760` | Total serialized payload budget, in bytes, for statically configured Kubernetes object watches per collection cycle. Default: 10 MiB. Objects are considered smallest-first, then by stable identity; objects that do not fit are dropped and counted in receiver metrics. |
| otel.k8sResourceCollector.debug | object | `{"enabled":false,"pipelines":["logs"],"verbosity":"basic"}` | Optional debug exporter for troubleshooting. When enabled, the upstream OTel `debug` exporter is wired into the listed pipelines so payloads are written to the collector log. Leave disabled in production. |
| otel.k8sResourceCollector.debug.enabled | bool | `false` | Enable the debug exporter for this collector. |
| otel.k8sResourceCollector.debug.pipelines | list | `["logs"]` | Pipelines (by signal) to attach the debug exporter to. Must be a subset of {traces, logs, metrics}. |
| otel.k8sResourceCollector.debug.verbosity | string | `"basic"` | Debug exporter verbosity: basic, normal, or detailed. |
| otel.k8sResourceCollector.deniedObjects | object | `{}` | Map of exact plural resource name -> API `group` to block collection across namespaces and versions, including automatic CR discovery and CollectionDeclaration declarations. Matching explicit `objects` entries fail validation. Use to block third-party resources with sensitive contents. Core Secrets and ConfigMaps are sanitized; with global.features.experimentalOtelKubernetesClusterAgent, use their clusterAgent.collection.kubernetesResources switches to disable them. |
| otel.k8sResourceCollector.enabled | bool | `true` | Enable / disable the OpenTelemetry cluster collector for CRD discovery. Requires otel.enabled=true. |
| otel.k8sResourceCollector.image.pullPolicy | string | `"IfNotPresent"` | Default container image pull policy. |
| otel.k8sResourceCollector.image.repository | string | `"stackstate/sts-opentelemetry-collector"` | Base container image repository. |
| otel.k8sResourceCollector.image.tag | string | `"v0.0.90-agent"` | Container image tag for 'opentelemetry-collector' containers. |
| otel.k8sResourceCollector.kubernetesTopology.clusterType | string | `nil` | Cluster type for topology tags and event identifiers when global.features.experimentalOtelKubernetesClusterAgent is true: kubernetes or openshift. Empty detects OpenShift from the quota.openshift.io API group, as the cluster agent does. |
| otel.k8sResourceCollector.leaderElection.enabled | bool | `true` | Enable the k8s_leader_elector extension and peer-to-peer cache sync. When enabled, only the leader actively watches CRDs/CRs, and cache state is synced to replicas for fast failover. |
| otel.k8sResourceCollector.leaderElection.leaseDuration | string | `"15s"` | Duration a leader holds the lease before it must renew. |
| otel.k8sResourceCollector.leaderElection.leaseName | string | `"k8sresourcereceiver"` | Name of the Lease object. Must be unique per collector deployment. |
| otel.k8sResourceCollector.leaderElection.renewDeadline | string | `"10s"` | Deadline for the leader to renew the lease. Must be less than leaseDuration. |
| otel.k8sResourceCollector.leaderElection.retryPeriod | string | `"2s"` | How often non-leaders retry acquiring the lease. Must be less than renewDeadline. |
| otel.k8sResourceCollector.livenessProbe.enabled | bool | `true` | Enable use of livenessProbe check. |
| otel.k8sResourceCollector.livenessProbe.failureThreshold | int | `3` | `failureThreshold` for the liveness probe. |
| otel.k8sResourceCollector.livenessProbe.initialDelaySeconds | int | `10` | `initialDelaySeconds` for the liveness probe. |
| otel.k8sResourceCollector.livenessProbe.periodSeconds | int | `10` | `periodSeconds` for the liveness probe. |
| otel.k8sResourceCollector.livenessProbe.successThreshold | int | `1` | `successThreshold` for the liveness probe. |
| otel.k8sResourceCollector.livenessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the liveness probe. |
| otel.k8sResourceCollector.logLevel | string | `"info"` | Logging level for OpenTelemetry collector (debug, info, warn, error) |
| otel.k8sResourceCollector.maxDeclarationWatches | int | `256` | Maximum distinct watches added by CollectionDeclaration declarations beyond YAML baseline collection. Exact shared watches count once. Excess resolved types report Blocked/WatchBudgetExceeded. Zero uses the collector default. This limits watch count, not cache bytes. |
| otel.k8sResourceCollector.nodeSelector | object | `{}` | Node labels for pod assignment. |
| otel.k8sResourceCollector.objects | object | `{}` | Map of resource name (plural, used as the key) -> spec for additional Kubernetes resources to watch alongside CRD-discovered custom resources. Spec fields: group (empty for core), version (preferred if empty), namespaces (cluster-wide if empty), labelSelector, fieldSelector. Set a value to null or false in an override values file to disable a default entry. Overlapping CRD discovery and object selections combine by union. When useWildcard=false, get/list/watch RBAC for each entry is auto-derived (deduped per group). |
| otel.k8sResourceCollector.peerSync.port | int | `4319` | Port for peer-to-peer cache sync HTTP server. Each replica serves its cache on this port. |
| otel.k8sResourceCollector.podAnnotations | object | `{}` | Additional annotations for cluster collector pods. |
| otel.k8sResourceCollector.podDisruptionBudget.unhealthyPodEvictionPolicy | string | `"AlwaysAllow"` |  |
| otel.k8sResourceCollector.podLabels | object | `{}` | Additional labels for cluster collector pods. |
| otel.k8sResourceCollector.pprof.enabled | bool | `true` | Enable the pprof extension for profiling/debugging. Opt-out: enabled by default. The pprof endpoint is reachable inside the pod (port 1777) via kubectl port-forward. |
| otel.k8sResourceCollector.priorityClassName | string | `""` | Priority class for cluster collector pods. |
| otel.k8sResourceCollector.rbac.useWildcard | bool | `true` | Use wildcard permissions for watching all custom resources. Set to false for restricted RBAC with specific API groups |
| otel.k8sResourceCollector.readinessProbe.enabled | bool | `true` | Enable use of readinessProbe check. |
| otel.k8sResourceCollector.readinessProbe.failureThreshold | int | `3` | `failureThreshold` for the readiness probe. |
| otel.k8sResourceCollector.readinessProbe.initialDelaySeconds | int | `5` | `initialDelaySeconds` for the readiness probe. |
| otel.k8sResourceCollector.readinessProbe.periodSeconds | int | `5` | `periodSeconds` for the readiness probe. |
| otel.k8sResourceCollector.readinessProbe.successThreshold | int | `1` | `successThreshold` for the readiness probe. |
| otel.k8sResourceCollector.readinessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the readiness probe. |
| otel.k8sResourceCollector.replicaCount | int | `2` | Number of cluster collector pods to schedule. Use 2+ with leaderElection for HA. |
| otel.k8sResourceCollector.resources.limits.cpu | string | `"500m"` | CPU resource limits. |
| otel.k8sResourceCollector.resources.limits.memory | string | `"512Mi"` | Memory resource limits. The collector's Go runtime gets a soft heap budget (GOMEMLIMIT) of 90% of the effective limit. |
| otel.k8sResourceCollector.resources.requests.cpu | string | `"100m"` | CPU resource requests. |
| otel.k8sResourceCollector.resources.requests.memory | string | `"128Mi"` | Memory resource requests. |
| otel.k8sResourceCollector.serviceaccount.annotations | object | `{}` | Annotations for the service account for the cluster collector pods |
| otel.k8sResourceCollector.skipSslValidation | bool | `false` | If true, ignores the server certificate being signed by an unknown authority. |
| otel.k8sResourceCollector.strategy | object | `{"rollingUpdate":{"maxSurge":1,"maxUnavailable":0},"type":"RollingUpdate"}` | The strategy for the Deployment object. |
| otel.k8sResourceCollector.tolerations | list | `[]` | Toleration labels for pod assignment. |
| otel.nodeCollector.affinity | object | `{}` | Affinity settings for pod assignment. |
| otel.nodeCollector.annotationChecks.enabled | bool | `true` | Run the OpenMetrics checks that Pods declare with `ad.stackstate.com/<container>.check_names`, `.init_configs` and `.instances` (or `.checks`) annotations, as the node agent did. Only `openmetrics` instances with a `prometheus_url` are run. `%%host%%` and `%%env_<NAME>%%` are substituted, and `extra_headers` are sent. `%%env_<NAME>%%` takes `global.extraEnv` values; a `global.extraEnv.secret` value works as a whole header value or as the credential of an `Authorization` header. Headers Prometheus reserves, such as `Host` and `User-Agent`, are not sent. Any Pod with these annotations can have those values sent to an endpoint it names. |
| otel.nodeCollector.collectionInterval | string | `"30s"` | Interval of the kubelet, cAdvisor and host collection. |
| otel.nodeCollector.debug.enabled | bool | `false` | Enable the debug exporter. Leave disabled in production. |
| otel.nodeCollector.debug.verbosity | string | `"basic"` | Debug exporter verbosity: basic, normal, or detailed. |
| otel.nodeCollector.enabled | bool | `true` | Enable the node collector when global.features.experimentalOtelNodeCollector is true. Requires otel.enabled=true. Replaces the node agent's core agent container, so its kubelet, container and system checks stop; the process agent keeps running. |
| otel.nodeCollector.image.pullPolicy | string | `"IfNotPresent"` | Container image pull policy. |
| otel.nodeCollector.image.pullSecretName | string | `nil` | Name of the secret to pull the image with. |
| otel.nodeCollector.image.repository | string | `"stackstate/sts-opentelemetry-collector"` | Base container image repository. |
| otel.nodeCollector.image.tag | string | `"v0.0.90-agent"` | Container image tag. Uses the strict agent collector BOM image. |
| otel.nodeCollector.kubeletCA.configMapName | string | `""` | Existing ConfigMap holding the CA that signs the kubelet serving certificates, for verification with skipKubeletTLSVerify false. Set one of configMapName, secretName and pemData; without one, the service account CA is used. |
| otel.nodeCollector.kubeletCA.key | string | `"ca.crt"` | Key of the PEM-encoded CA in the ConfigMap or Secret. |
| otel.nodeCollector.kubeletCA.pemData | string | `""` | PEM-encoded kubelet CA, instead of an existing ConfigMap or Secret. |
| otel.nodeCollector.kubeletCA.secretName | string | `""` | Existing Secret holding the kubelet CA, instead of a ConfigMap. |
| otel.nodeCollector.livenessProbe.enabled | bool | `true` | Enable the liveness probe. |
| otel.nodeCollector.livenessProbe.failureThreshold | int | `3` | `failureThreshold` for the liveness probe. |
| otel.nodeCollector.livenessProbe.initialDelaySeconds | int | `10` | `initialDelaySeconds` for the liveness probe. |
| otel.nodeCollector.livenessProbe.periodSeconds | int | `10` | `periodSeconds` for the liveness probe. |
| otel.nodeCollector.livenessProbe.successThreshold | int | `1` | `successThreshold` for the liveness probe. |
| otel.nodeCollector.livenessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the liveness probe. |
| otel.nodeCollector.logLevel | string | `"info"` | Logging level for the collector (debug, info, warn, error). |
| otel.nodeCollector.metrics.container.enabled | bool | `true` | Send the container check's metrics that no shipped content uses: container OOM events, working set, peak memory, CPU, memory and IO pressure stall time, open files and thread limit. Metrics used by shipped content are always sent. |
| otel.nodeCollector.metrics.cpu.enabled | bool | `true` | Send the cpu check's metrics that no shipped content uses: CPU steal time. |
| otel.nodeCollector.metrics.disk.enabled | bool | `true` | Send the disk check's metrics that no shipped content uses: filesystem space and inodes per device. Disabling the group turns off the hostmetrics filesystem scraper. |
| otel.nodeCollector.metrics.io.enabled | bool | `true` | Send the io check's metrics that no shipped content uses: IOPS, utilisation and queue size per device. |
| otel.nodeCollector.metrics.kubelet.enabled | bool | `true` | Send the kubelet check's metrics that no shipped content uses: Pod network and ephemeral storage, PVC free inodes, kubelet internals (PLEG and its relist latency, evictions, Pod start and worker latency, runtime operations, API server client requests and latency, client certificate expiry, Go runtime, kubelet and runtime CPU and memory), node filesystem usage, probe results, SLIs, container states and Pod counts. Disabling the group turns off the kubelet /metrics, /metrics/probes and /metrics/slis scrapes. |
| otel.nodeCollector.metrics.uptime.enabled | bool | `true` | Send the uptime check's metric, the host uptime. Disabling the group turns off the hostmetrics system scraper. |
| otel.nodeCollector.nodeSelector | object | `{"kubernetes.io/os":"linux"}` | Node labels for pod assignment. |
| otel.nodeCollector.podAnnotations | object | `{}` | Additional annotations for node collector pods. |
| otel.nodeCollector.podLabels | object | `{}` | Additional labels for node collector pods. |
| otel.nodeCollector.ports.health | int | `13134` | Health check port, which the kubelet probes. With the host network every port is a port on the node, so the defaults avoid the OpenTelemetry Collector's usual ports (13133, 8888, 8889, 1777). |
| otel.nodeCollector.ports.metrics | int | `18888` | Port of the collector's own metrics, on 127.0.0.1. Its self-metrics pipeline reads them and sends them over OTLP. |
| otel.nodeCollector.ports.pprof | int | `11777` | pprof port, on 127.0.0.1. |
| otel.nodeCollector.pprof.enabled | bool | `true` | Enable the pprof extension on 127.0.0.1, port `otel.nodeCollector.ports.pprof`. With the host network that is the node's loopback interface; use port-forwarding to reach it. |
| otel.nodeCollector.priorityClassName | string | `""` | Priority class for node collector pods. |
| otel.nodeCollector.readinessProbe.enabled | bool | `true` | Enable the readiness probe. |
| otel.nodeCollector.readinessProbe.failureThreshold | int | `3` | `failureThreshold` for the readiness probe. |
| otel.nodeCollector.readinessProbe.initialDelaySeconds | int | `5` | `initialDelaySeconds` for the readiness probe. |
| otel.nodeCollector.readinessProbe.periodSeconds | int | `5` | `periodSeconds` for the readiness probe. |
| otel.nodeCollector.readinessProbe.successThreshold | int | `1` | `successThreshold` for the readiness probe. |
| otel.nodeCollector.readinessProbe.timeoutSeconds | int | `5` | `timeoutSeconds` for the readiness probe. |
| otel.nodeCollector.resources.limits.cpu | string | `"500m"` | CPU resource limits. |
| otel.nodeCollector.resources.limits.memory | string | `"512Mi"` | Memory resource limits. |
| otel.nodeCollector.resources.requests.cpu | string | `"100m"` | CPU resource requests. |
| otel.nodeCollector.resources.requests.memory | string | `"256Mi"` | Memory resource requests. |
| otel.nodeCollector.scc.enabled | bool | `nil` | Install the OpenShift SecurityContextConstraints for the collector's host access. Defaults to nodeAgent.scc.enabled. |
| otel.nodeCollector.serviceaccount.annotations | object | `{}` | Annotations for the node collector service account. |
| otel.nodeCollector.skipKubeletTLSVerify | bool | `true` | Skip verification of the kubelet serving certificate. Defaults to true, unlike nodeAgent.skipKubeletTLSVerify, which does not apply to the collector: the node agent verifies and falls back to an unverified connection, which the collector cannot do. Set false only where kubelet certificates are signed by the cluster CA or the CA in kubeletCA. |
| otel.nodeCollector.skipSslValidation | bool | `false` | If true, ignores the server certificate being signed by an unknown authority when sending OTLP to the platform. |
| otel.nodeCollector.tolerations | list | `[]` | Tolerations for pod assignment. Defaults to none, as for the node agent. |
| otel.nodeCollector.updateStrategy | object | `{"rollingUpdate":{"maxUnavailable":1},"type":"RollingUpdate"}` | Update strategy for the DaemonSet. |
| otel.nodeCollector.useHostNetwork | bool | `true` | Run the collector in the host network namespace, as the node agent does by default. Pod-annotation checks then scrape from the node IP, which NetworkPolicies written for the node agent allow, and the kubelet is reached even where the Pod network cannot reach node port 10250. |
| otel.platformGrpcOtlpEndpoint | string | `""` | Override the OTLP endpoint with a gRPC OTLP endpoint (format must be `host:port`, no scheme) platformHttpOtlpEndpoint takes precedence when both overrides are defined. When empty, derived by appending /otel to stackstate.url. |
| otel.platformHttpOtlpEndpoint | string | `""` | Override the OTLP endpoint with an HTTP(S) OTLP endpoint (format must be `http(s)://<host>:<port>`), takes precedence over the platformGrpcOtlpEndpoint when both overrides are defined. When empty, derived by appending /otel to stackstate.url. |
| otel.prometheusScraping.collector.affinity | object | `{}` | Affinity settings for pod assignment. |
| otel.prometheusScraping.collector.debug | object | `{"enabled":false,"pipelines":["metrics"],"verbosity":"basic"}` | Optional debug exporter for troubleshooting. When enabled, the upstream OTel `debug` exporter is wired into the listed pipelines so payloads are written to the collector log. Leave disabled in production. |
| otel.prometheusScraping.collector.debug.enabled | bool | `false` | Enable the debug exporter for this collector. |
| otel.prometheusScraping.collector.debug.pipelines | list | `["metrics"]` | Pipelines (by signal) to attach the debug exporter to. Must be a subset of {traces, logs, metrics}. |
| otel.prometheusScraping.collector.debug.verbosity | string | `"basic"` | Debug exporter verbosity: basic, normal, or detailed. |
| otel.prometheusScraping.collector.image.pullPolicy | string | `"IfNotPresent"` | Container image pull policy for the Prometheus scraper collector. |
| otel.prometheusScraping.collector.image.repository | string | `"stackstate/sts-opentelemetry-collector"` | Base container image repository for the Prometheus scraper collector. Shares the SUSE Observability collector image with the k8sResourceCollector component but keeps its own tag/pullPolicy so the two can be overridden independently. |
| otel.prometheusScraping.collector.image.tag | string | `"v0.0.90-agent"` | Container image tag for the Prometheus scraper collector. Uses the strict agent collector BOM image (the "-agent" suffixed tag). |
| otel.prometheusScraping.collector.nodeSelector | object | `{}` | Node labels for pod assignment. |
| otel.prometheusScraping.collector.podAnnotations | object | `{}` | Additional annotations for Prometheus scraper collector pods. |
| otel.prometheusScraping.collector.podDisruptionBudget.unhealthyPodEvictionPolicy | string | `"AlwaysAllow"` |  |
| otel.prometheusScraping.collector.podLabels | object | `{}` | Additional labels for Prometheus scraper collector pods. |
| otel.prometheusScraping.collector.pprof.enabled | bool | `true` | Enable the pprof extension for profiling/debugging. Opt-out: enabled by default. The pprof endpoint is reachable inside the pod (port 1777) via kubectl port-forward. |
| otel.prometheusScraping.collector.priorityClassName | string | `nil` | Priority class for Prometheus scraper collector pods. |
| otel.prometheusScraping.collector.replicaCount | int | `1` | Number of Prometheus scraper collector pods to schedule. |
| otel.prometheusScraping.collector.resources.limits.cpu | string | `"500m"` | CPU resource limits. |
| otel.prometheusScraping.collector.resources.limits.memory | string | `"1Gi"` | Memory resource limits. A bit more headroom than k8sResourceCollector to absorb scrape batching from many targets. |
| otel.prometheusScraping.collector.resources.requests.cpu | string | `"100m"` | CPU resource requests. |
| otel.prometheusScraping.collector.resources.requests.memory | string | `"256Mi"` | Memory resource requests. |
| otel.prometheusScraping.collector.tolerations | list | `[]` | Toleration labels for pod assignment. |
| otel.prometheusScraping.enabled | bool | `true` | Enable / disable OpenTelemetry Collector based Prometheus scraping via ServiceMonitor and PodMonitor resources. Requires otel.enabled=true. |
| otel.prometheusScraping.monitorCrds.enabled | bool | `false` | Install and upgrade ServiceMonitor, PodMonitor and Probe CRDs when Prometheus scraping is enabled. |
| otel.prometheusScraping.monitorCrds.keep | bool | `true` | Annotate the installed ServiceMonitor, PodMonitor and Probe CRDs with `helm.sh/resource-policy: keep` so they (and any custom resources users have created against them) survive a `helm uninstall` of this chart. Only takes effect when `monitorCrds.enabled` is true. |
| otel.prometheusScraping.skipSslValidation | bool | `false` | If true, ignores the server certificate being signed by an unknown authority when sending OTLP to the platform. |
| otel.prometheusScraping.targetAllocator.affinity | object | `{}` | Affinity settings for pod assignment. |
| otel.prometheusScraping.targetAllocator.allocationStrategy | string | `"consistent-hashing"` | Target Allocator strategy for distributing scrape targets across collectors. |
| otel.prometheusScraping.targetAllocator.allowInsecureAuthSecrets | bool | `false` | Allow the Target Allocator to serve ServiceMonitor and PodMonitor auth secrets to collectors over plain HTTP. When false (default), auth secrets are not served; enable mTLS with mtlsEnabled=true to serve them securely, or set to true to allow serving over plain HTTP. |
| otel.prometheusScraping.targetAllocator.filterStrategy | string | `"relabel-config"` | Target Allocator filtering strategy for generated scrape configs. |
| otel.prometheusScraping.targetAllocator.image.pullPolicy | string | `"IfNotPresent"` | Container image pull policy for the Target Allocator. |
| otel.prometheusScraping.targetAllocator.image.registry | string | `nil` | Override registry for the Target Allocator image. Defaults to global.imageRegistry. |
| otel.prometheusScraping.targetAllocator.image.repository | string | `"stackstate/opentelemetry-target-allocator"` | SUSE Observability Target Allocator image repository, rebuilt from the OpenTelemetry Operator source on SUSE BCI so we can patch Go-stdlib and golang.org/x/* CVEs without waiting for an upstream operator release. |
| otel.prometheusScraping.targetAllocator.image.tag | string | `"0.161.0-so22"` | SUSE Observability Target Allocator image tag (<upstream-version>-so<release-increment>). |
| otel.prometheusScraping.targetAllocator.mtlsEnabled | bool | `false` | Enable mTLS between scraper collectors and the Target Allocator. When true, credentials referenced by ServiceMonitors and PodMonitors are fetched over a mutually authenticated TLS connection. Requires cert-manager to be installed. See the README for details. |
| otel.prometheusScraping.targetAllocator.nodeSelector | object | `{}` | Node labels for pod assignment. |
| otel.prometheusScraping.targetAllocator.podAnnotations | object | `{}` | Additional annotations for Target Allocator pods. |
| otel.prometheusScraping.targetAllocator.podDisruptionBudget.unhealthyPodEvictionPolicy | string | `"AlwaysAllow"` |  |
| otel.prometheusScraping.targetAllocator.podLabels | object | `{}` | Additional labels for Target Allocator pods. |
| otel.prometheusScraping.targetAllocator.priorityClassName | string | `nil` | Priority class for Target Allocator pods. |
| otel.prometheusScraping.targetAllocator.prometheusCR.allowNamespaces | list | `[]` | Namespaces where monitor resources are allowed. Mutually exclusive with denyNamespaces. |
| otel.prometheusScraping.targetAllocator.prometheusCR.denyFSAccessThroughSMs | bool | `true` | Drop monitor endpoints that reference arbitrary files on the collector filesystem. |
| otel.prometheusScraping.targetAllocator.prometheusCR.denyNamespaces | list | `[]` | Namespaces where monitor resources are denied. Mutually exclusive with allowNamespaces. |
| otel.prometheusScraping.targetAllocator.prometheusCR.podMonitorNamespaceSelector | object | `{}` | Labels or full LabelSelector selecting PodMonitor namespaces. |
| otel.prometheusScraping.targetAllocator.prometheusCR.podMonitorSelector | object | `{"observability.suse.com/agent":"scrape"}` | Labels or full LabelSelector selecting PodMonitor resources to scrape. |
| otel.prometheusScraping.targetAllocator.prometheusCR.probeNamespaceSelector | object | `{}` | Labels or full LabelSelector selecting Probe namespaces. |
| otel.prometheusScraping.targetAllocator.prometheusCR.probeSelector | object | `{"observability.suse.com/agent":"scrape"}` | Labels or full LabelSelector selecting Probe resources to scrape. Probes need a separately deployed blackbox exporter. |
| otel.prometheusScraping.targetAllocator.prometheusCR.secretNamespaces | list | `[]` | Namespaces where referenced monitor auth secrets can be read. |
| otel.prometheusScraping.targetAllocator.prometheusCR.serviceMonitorNamespaceSelector | object | `{}` | Labels or full LabelSelector selecting ServiceMonitor namespaces. |
| otel.prometheusScraping.targetAllocator.prometheusCR.serviceMonitorSelector | object | `{"observability.suse.com/agent":"scrape"}` | Labels or full LabelSelector selecting ServiceMonitor resources to scrape. |
| otel.prometheusScraping.targetAllocator.replicaCount | int | `1` | Number of Target Allocator pods to schedule. |
| otel.prometheusScraping.targetAllocator.resources.limits.cpu | string | `"200m"` | CPU resource limits. The allocator only watches monitor CRDs and distributes targets across collectors, so this can stay small. |
| otel.prometheusScraping.targetAllocator.resources.limits.memory | string | `"256Mi"` | Memory resource limits. |
| otel.prometheusScraping.targetAllocator.resources.requests.cpu | string | `"50m"` | CPU resource requests. |
| otel.prometheusScraping.targetAllocator.resources.requests.memory | string | `"64Mi"` | Memory resource requests. |
| otel.prometheusScraping.targetAllocator.tolerations | list | `[]` | Toleration labels for pod assignment. |
| otel.telemetryGateway.affinity | object | `{}` | Affinity settings for pod assignment. |
| otel.telemetryGateway.debug | object | `{"enabled":false,"pipelines":["traces","logs","metrics"],"verbosity":"basic"}` | Optional debug exporter for troubleshooting. When enabled, the upstream OTel `debug` exporter is wired into the listed pipelines so payloads are written to the collector log. Leave disabled in production. |
| otel.telemetryGateway.debug.enabled | bool | `false` | Enable the debug exporter for this collector. |
| otel.telemetryGateway.debug.pipelines | list | `["traces","logs","metrics"]` | Pipelines (by signal) to attach the debug exporter to. Must be a subset of {traces, logs, metrics}. |
| otel.telemetryGateway.debug.verbosity | string | `"basic"` | Debug exporter verbosity: basic, normal, or detailed. |
| otel.telemetryGateway.enabled | bool | `false` | Enable the telemetry gateway for OTLP push-based telemetry. Metrics and traces are forwarded to SUSE Observability; log signals are accepted for debug visibility only and written to the gateway pod logs. Requires otel.enabled=true. |
| otel.telemetryGateway.image.pullPolicy | string | `"IfNotPresent"` | Default container image pull policy. |
| otel.telemetryGateway.image.repository | string | `"stackstate/sts-opentelemetry-collector"` | Base container image repository. |
| otel.telemetryGateway.image.tag | string | `"v0.0.90-agent"` | Container image tag for the telemetry gateway. Uses the strict agent collector BOM image (the "-agent" suffixed tag). |
| otel.telemetryGateway.nodeSelector | object | `{}` | Node labels for pod assignment. |
| otel.telemetryGateway.podAnnotations | object | `{}` | Additional annotations for gateway pods. |
| otel.telemetryGateway.podDisruptionBudget.unhealthyPodEvictionPolicy | string | `"AlwaysAllow"` |  |
| otel.telemetryGateway.podLabels | object | `{}` | Additional labels for gateway pods. |
| otel.telemetryGateway.pprof.enabled | bool | `true` | Enable the pprof extension for profiling/debugging. Opt-out: enabled by default. The pprof endpoint is reachable inside the pod (port 1777) via kubectl port-forward. |
| otel.telemetryGateway.priorityClassName | string | `""` | Priority class for gateway pods. |
| otel.telemetryGateway.replicaCount | int | `1` | Number of gateway pods. Keep at 1 for correct tail sampling; multiple replicas can split traces across samplers. |
| otel.telemetryGateway.resources.limits.cpu | string | `"1"` | CPU resource limits. |
| otel.telemetryGateway.resources.limits.memory | string | `"2Gi"` | Memory resource limits. |
| otel.telemetryGateway.resources.requests.cpu | string | `"250m"` | CPU resource requests. |
| otel.telemetryGateway.resources.requests.memory | string | `"1Gi"` | Memory resource requests. |
| otel.telemetryGateway.service.annotations | object | `{}` | Annotations for the ClusterIP Service. |
| otel.telemetryGateway.serviceaccount.annotations | object | `{}` | Annotations for the service account for the gateway pods. |
| otel.telemetryGateway.skipSslValidation | bool | `false` | Skip TLS validation when exporting to the platform. |
| otel.telemetryGateway.spanMetrics.aggregationCardinalityLimit | int | `5000` | Maximum number of unique span-metric aggregation series held by the gateway. Prevents high-cardinality spans from exhausting memory. |
| otel.telemetryGateway.strategy | object | `{"rollingUpdate":{"maxSurge":1,"maxUnavailable":0},"type":"RollingUpdate"}` | The strategy for the Deployment object. |
| otel.telemetryGateway.tolerations | list | `[]` | Toleration labels for pod assignment. |
| otel.telemetryGateway.traceSampling.decisionCache.nonSampledCacheSize | int | `0` | Number of trace IDs with drop decisions remembered for late spans; 0 disables the cache. |
| otel.telemetryGateway.traceSampling.decisionCache.sampledCacheSize | int | `0` | Number of trace IDs with keep decisions remembered for late spans; 0 disables the cache. |
| otel.telemetryGateway.traceSampling.decisionWait | string | `"10s"` | Time to wait after first receiving a trace before making a sampling decision. |
| otel.telemetryGateway.traceSampling.maxTotalSpansPerSecond | int | `500` | Maximum traces spans per second exported by the gateway. |
| otel.telemetryGateway.traceSampling.numTraces | int | `50000` | Maximum number of trace entries held per gateway pod (not spans or bytes). |
| otelLogsAgent.affinity | object | `{}` | Affinity settings for pod assignment. |
| otelLogsAgent.enabled | bool | `true` | Enable OTel pod-log collection when global.features.experimentalOtelLogsAgent is true. |
| otelLogsAgent.exportMode | string | `"auto"` | `auto` selects the destination from the Receiver's /features endpoint; `promtail` or `native` fixes it without querying /features. |
| otelLogsAgent.image.pullPolicy | string | `"IfNotPresent"` | Container image pull policy. |
| otelLogsAgent.image.pullSecretName | string | `nil` | Name of ImagePullSecret to use for the logs Collector image. |
| otelLogsAgent.image.repository | string | `"stackstate/sts-opentelemetry-collector"` | Container image repository for the logs Collector. |
| otelLogsAgent.image.tag | string | `"v0.0.90-agent"` | Collector agent image tag for capability discovery and native pod-log export. |
| otelLogsAgent.nodeSelector | object | `{}` | Node labels for pod assignment. |
| otelLogsAgent.podAnnotations | object | `{}` | Additional annotations on the logs agent pods. |
| otelLogsAgent.podLabels | object | `{}` | Additional labels on the logs agent pods. |
| otelLogsAgent.priorityClassName | string | `""` | Priority class for otelLogsAgent pods. |
| otelLogsAgent.resources.limits.cpu | string | `"200m"` | CPU resource limits. |
| otelLogsAgent.resources.limits.memory | string | `"192Mi"` | Memory resource limits. |
| otelLogsAgent.resources.requests.cpu | string | `"40m"` | CPU resource requests. |
| otelLogsAgent.resources.requests.memory | string | `"100Mi"` | Memory resource requests. |
| otelLogsAgent.serviceaccount.annotations | object | `{}` | Annotations for the service account for the daemonset pods |
| otelLogsAgent.skipSslValidation | bool | `false` | If true, ignores the server certificate being signed by an unknown authority. |
| otelLogsAgent.tolerations | list | `[]` | Toleration labels for pod assignment. |
| otelLogsAgent.updateStrategy | object | `{"rollingUpdate":{"maxUnavailable":100},"type":"RollingUpdate"}` | The update strategy for the DaemonSet object. |
| otelLogsAgent.updateStrategy.rollingUpdate.maxUnavailable | int | `100` | Maximum unavailable logs-agent pods during a rolling update, as a count or percentage. |
| otelLogsAgent.updateStrategy.type | string | `"RollingUpdate"` | DaemonSet update strategy type. |
| processAgent.checkIntervals.connections | int | `30` | Override the default value of the connections check interval in seconds. |
| processAgent.checkIntervals.process | int | `32` | Override the default value of the process check interval in seconds. |
| processAgent.disabledProtocols | list | `[]` | List of protocols to disable for protocol inspection. Supported protocols are http, http2, mongo, amqp, postgres, tls. If nothing is provided all protocols will be enabled. |
| processAgent.podCorrelation.attributes | list | `[]` | The attributes to be added to all exported metrics. If nothing is provided a default set will be used. |
| processAgent.podCorrelation.enabled | bool | `false` | [Experimental] Enable / disable pod correlation. |
| processAgent.podCorrelation.exporter.endpoint | string | `""` | Override the default endpoint to which the exporter will send metrics (e.g. "otel-collector-service:4317"). |
| processAgent.podCorrelation.exporter.interval | int | `30` | The interval at which the exporter will send metrics (in seconds). |
| processAgent.podCorrelation.exporter.type | string | `""` | The type of the exporter to use for metrics. Possible values ("otlp", "stdout") |
| processAgent.podCorrelation.partialCorrelation | bool | `false` | Enable / disable partial pod correlation. if false the agent will export only pod<->pod metrics. Both extremities of the connection must be pods. |
| processAgent.podCorrelation.protocolMetrics | bool | `false` | Enable / disable exporting protocol metrics. If false the agent will export only metrics for network connections. |
| processAgent.softMemoryLimit.goMemLimit | string | `"340MiB"` | Soft-limit for golang heap allocation, for sanity, must be around 85% of nodeAgent.containers.processAgent.resources.limits.cpu. |
| processAgent.softMemoryLimit.httpObservationsBufferSize | int | `40000` | Sets a maximum for the number of http observations to keep in memory between check runs, to use 40k requires around ~400Mib of memory. |
| processAgent.softMemoryLimit.httpStatsBufferSize | int | `40000` | Sets a maximum for the number of http stats to keep in memory between check runs, to use 40k requires around ~400Mib of memory. |
| stackstate.apiKey | string | `nil` | **PROVIDE YOUR API KEY HERE** API key to be used by the agent. |
| stackstate.cluster.authToken | string | `""` | Provide a token to enable secure communication between the agent and the cluster agent. |
| stackstate.cluster.name | string | `nil` | **PROVIDE KUBERNETES CLUSTER NAME HERE** Name of the Kubernetes cluster where the agent will be installed. |
| stackstate.customApiKeySecretKey | string | `"sts-api-key"` | Key in the secret containing the receiver API key. |
| stackstate.customClusterAuthTokenSecretKey | string | `"sts-cluster-auth-token"` | Key in the secret containing the cluster auth token. |
| stackstate.customSecretName | string | `""` | Name of the secret containing the receiver API key. |
| stackstate.manageOwnSecrets | bool | `false` | Set to true if you don't want this helm chart to create secrets for you. |
| stackstate.url | string | `nil` | **PROVIDE STACKSTATE URL HERE** URL of the StackState installation to receive data from the agent. |
| targetSystem | string | `"linux"` | Target OS for this deployment (possible values: linux) |
