# hbase

Internal dependency of the suse-observability chart; not supported as a standalone chart.

Current chart version is `0.2.160`

**Homepage:** <https://gitlab.com/stackvista/devops/helm-charts.git>

## Requirements

| Repository | Name | Version |
|------------|------|---------|
| file://../common/ | common | * |
| file://../suse-observability-sizing | suse-observability-sizing | * |

## PDB naming and upgrades

HBase PodDisruptionBudgets use canonical product names from `_names.tpl`:

| Component | PDB name |
| --- | --- |
| HBase master | `suse-observability-hbase-master` |
| HBase region server | `suse-observability-hbase-rs` |
| HDFS NameNode | `suse-observability-hdfs-nn` |
| HDFS secondary NameNode | `suse-observability-hdfs-snn` |
| HDFS DataNode | `suse-observability-hdfs-dn` |
| Tephra | `suse-observability-tephra` |

Release names and fullname overrides, prefixes and suffixes no longer affect
these PDB names. Existing selectors, `maxUnavailable: 1`, labels, annotations
and creation conditions are preserved. Distributed mode creates the HBase/HDFS
budgets, with the secondary NameNode budget conditional on its enabled setting;
Tephra's budget remains present in both Mono and Distributed modes.
Budgets belong to the release namespace, so identically named releases in
different namespaces have separate objects.

The PDB rename preserves StatefulSet and PVC identities, governing Services,
claim templates, Pod configuration and checksums, configuration/credential
objects and RBAC. It requires no data or storage migration.

Helm creates replacement budgets before deleting old ones. Overlapping budgets
selecting the same Pod block evictions with HTTP 500 until the obsolete budget
is removed. Argo CD must prune obsolete budgets; a failed Helm operation can
also leave stale objects. After an interrupted upgrade or rollback, compare the
intended revision's rendered PDB inventory with actual objects and release
ownership. Remove only obsolete budgets belonging to this installation and
complete the chosen operation. Do not delete by shared labels or remove
workloads, storage, configuration or credentials.

## ServiceMonitor and probe-script naming

HBase's six ServiceMonitors use the same canonical component names listed above
when stored in the release namespace. Release names and fullname settings do
not affect those names. Monitor selectors, labels, scrape endpoints, namespace
selection and creation conditions are unchanged. HBase/HDFS monitors remain
Distributed-only; Tephra's monitor retains its existing condition in both modes.
The secondary NameNode monitor retains its existing creation condition even
when that workload is disabled.

An explicit `servicemonitor.namespace` or `common.servicemonitor.namespace` that
places monitors outside the release namespace retains the previous names.
This preserves distinct identities for installations using a shared monitoring
namespace. As before, legacy names must be distinct within the shared namespace.
Explicitly selecting the release namespace still uses canonical
names; direct values retain precedence over common defaults.

The probe-script ConfigMaps now use `suse-observability-hbase-rs-scripts` and
`suse-observability-hdfs-dn-scripts`, from `_names.tpl`. Both their declarations
and StatefulSet volume references use those helpers. Script contents, executable
file modes, mount paths, readiness/liveness probes and creation conditions are
unchanged. They are generated only in Distributed mode.

An ordinary upgrade changes the script volume reference in each existing
region-server and DataNode StatefulSet, triggering its normal rolling update
when the previous name differs. This also occurs with default product naming.
StatefulSet names, selectors, governing Services, replica counts, data mounts,
claim templates, PVCs, images, credentials, accounts and permissions are preserved.
No data copy or migration script is added. Temporary unavailability while storage
Pods restart is possible; no recovery-time bound is asserted.

This batch works independently after the name-helper extraction baseline.
Repeated upgrades retain the new names; rollback restores the old ConfigMaps and
volume references through the existing StatefulSets. Other renamed families are
not needed for these consumers to resolve their scripts or monitoring targets.

Argo CD must prune obsolete objects. `PruneLast=true` with pruning enabled can
defer deletion until updated workloads are healthy. Monitor overlap can cause
duplicate scraping until old monitors are removed. After an interrupted
upgrade, rollback or sync without pruning, finish or restore the intended
revision and compare its ConfigMap/monitor inventory with actual owned objects.
Keep old script maps while any Pod or controller still references them; remove
only obsolete objects belonging to this installation after consumers converge.
Preserve storage and credential objects throughout cleanup. Update external
automation selecting old metadata names and verify probe readiness and scrape
targets afterwards. Local rendering and patch checks do not establish actual
Pod recovery or Prometheus reconciliation.

## Pod metadata

Pod annotations and labels can be set through `all.podAnnotations` and
`all.podLabels`. Component values under `console`, `stackgraph`, `tephra`,
`hbase.master`, `hbase.regionserver`, `hdfs.datanode`, `hdfs.namenode` and
`hdfs.secondarynamenode` take precedence over the shared values.
The integrity CronJob uses the console values. Pod labels also inherit
`global.commonLabels`; component and shared pod labels take precedence over
other custom labels. The chart's `app.kubernetes.io/component`,
`app.kubernetes.io/instance` and `app.kubernetes.io/name` selector labels are
preserved. The integrity CronJob reserves only `app.kubernetes.io/component`.
Metrics annotations are preserved unless overridden explicitly.
Values are rendered literally, with numbers and booleans converted to strings.

## Values

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| all.affinity | object | `{}` | Affinity settings for pod assignment on all components. |
| all.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods for all components. |
| all.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object for all components. |
| all.image.pullSecretName | string | `nil` | Name of ImagePullSecret to use for all pods. |
| all.image.pullSecretPassword | string | `nil` | Password used to log in to the registry to pull Docker images of all pods. |
| all.image.pullSecretUsername | string | `nil` | Username used to log in to the registry to pull Docker images of all pods. |
| all.image.registry | string | `"quay.io"` | Base container image registry for all containers, except for the wait container |
| all.metrics.agentAnnotationsEnabled | bool | `true` |  |
| all.metrics.enabled | bool | `true` | Enable metrics port. |
| all.metrics.servicemonitor.additionalLabels | object | `{}` | Additional labels for targeting Prometheus operator instances. |
| all.metrics.servicemonitor.enabled | bool | `false` | Enable `ServiceMonitor` object; `all.metrics.enabled` *must* be enabled. |
| all.nodeSelector | object | `{}` | Node labels for pod assignment on all components. |
| all.podAnnotations | object | `{}` | Extra annotations for all HBase pods, including the integrity CronJob. Component annotations take precedence; metrics annotations can be overridden. |
| all.podLabels | object | `{}` | Extra labels for all HBase pods, including the integrity CronJob. Override global.commonLabels; component pod labels take precedence. Selector labels are preserved. |
| all.sizing | object | `{"baseMemoryConsumption":"125Mi","javaHeapMemoryFraction":"75"}` | Default memory sizing for JVMs in pods |
| all.tolerations | string | `nil` | Toleration labels for pod assignment on all components. |
| commonLabels | object | `{"app.kubernetes.io/part-of":"suse-observability"}` | Add additional labels to all resources created for all hbase resources |
| console.affinity | object | `{}` | Affinity settings for pod assignment. |
| console.enabled | bool | `true` | Enable / disable deployment of the stackgraph-console for debugging. |
| console.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods. |
| console.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object. |
| console.image.pullPolicy | string | `nil` | Pull policy for console pods, defaults to `stackgraph.image.pullPolicy` |
| console.image.repository | string | `"stackstate/stackgraph-console"` | Base container image repository for console pods. |
| console.image.tag | string | `nil` | Container image tag for console pods, defaults to `version`-`stackgraph.version` |
| console.integrity.enabled | bool | `false` | Enable / disable periodic integrity check to run though a cronjob. |
| console.integrity.schedule | string | `"*/30 * * * *"` | Schedule at which the integrity check runs |
| console.nodeSelector | object | `{}` | Node labels for pod assignment. |
| console.podAnnotations | object | `{}` | Extra annotations for console and integrity CronJob pods. Override all.podAnnotations and metrics annotations. |
| console.podLabels | object | `{}` | Extra labels for console and integrity CronJob pods. Override all.podLabels and global.commonLabels; selector labels are preserved. |
| console.replicaCount | int | `0` | Amount of console replicas to provision. Default of 0, |
| console.resources | object | `{}` | Resources to allocate for HDFS console. |
| console.securityContext.enabled | bool | `true` | Whether to explicitly set the UID/GID of the pod. |
| console.securityContext.runAsGroup | int | `65534` | GID of the Linux group to use for all pod. |
| console.securityContext.runAsUser | int | `65534` | UID of the Linux user to use for all pod. |
| console.strategy | object | `{"type":"RollingUpdate"}` | The strategy for the Deployment object. |
| console.tolerations | string | `nil` | Toleration labels for pod assignment. |
| deployment.mode | Distributed, Mono | `""` | Run a single stackgraph service or split in multiple sub services as hbase-master, hbase-rs .... When empty, the sizing profile decides. |
| global.commonLabels | object | `{}` | Labels to add to deployments, StatefulSets, and Pods managed by the chart. |
| global.storageClass | string | `nil` | StorageClass for all PVCs created by the chart. Can be overridden per PVC. |
| global.wait.image.pullPolicy | string | `""` | Image pull policy for wait containers. |
| global.wait.image.registry | string | `""` | Base container image registry for wait containers. |
| global.wait.image.repository | string | `""` | Base container image repository for wait containers. |
| global.wait.image.tag | string | `""` | Container image tag for wait containers. |
| hbase.master.affinity | object | `{}` | Affinity settings for pod assignment. |
| hbase.master.experimental.execLivenessProbe.enabled | bool | `true` | Whether to use a new scripted livenessProbe instead of the original HTTP check. Requires >= 4.11.5 version of the StackGraph docker images |
| hbase.master.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods. |
| hbase.master.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object. |
| hbase.master.image.pullPolicy | string | `nil` | Pull policy for HBase masters, defaults to `stackgraph.image.pullPolicy` |
| hbase.master.image.repository | string | `"stackstate/hbase-master"` | Base container image repository for HBase masters. |
| hbase.master.image.tag | string | `nil` | Container image tag for HBase masters, defaults to `version`-`stackgraph.version` |
| hbase.master.nodeSelector | object | `{}` | Node labels for pod assignment. |
| hbase.master.podAnnotations | object | `{}` | Extra annotations for hbase.master pods. Override all.podAnnotations and metrics annotations. |
| hbase.master.podLabels | object | `{}` | Extra labels for hbase.master pods. Override all.podLabels and global.commonLabels; selector labels are preserved. |
| hbase.master.replicaCount | string | `nil` | Number of pods for HBase masters. |
| hbase.master.resources | object | `{}` | Resources to allocate for HBase masters. |
| hbase.master.sizing | object | `{"javaHeapMemoryFraction":"75"}` | HBase master memory sizing for JVM |
| hbase.master.terminationGracePeriodSeconds | int | `30` | Grace period to stop the pod. We give some time to fix under replicated blocks in Pre Stop hook |
| hbase.master.tolerations | string | `nil` | Toleration labels for pod assignment. |
| hbase.regionserver.affinity | object | `{}` | Affinity settings for pod assignment. |
| hbase.regionserver.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods. |
| hbase.regionserver.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object. |
| hbase.regionserver.image.pullPolicy | string | `nil` | Pull policy for HBase region servers, defaults to `stackgraph.image.pullPolicy` |
| hbase.regionserver.image.repository | string | `"stackstate/hbase-regionserver"` | Base container image repository for HBase region servers. |
| hbase.regionserver.image.tag | string | `nil` | Container image tag for HBase region servers, defaults to `version`-`stackgraph.version` |
| hbase.regionserver.nodeSelector | object | `{}` | Node labels for pod assignment. |
| hbase.regionserver.podAnnotations | object | `{}` | Extra annotations for hbase.regionserver pods. Override all.podAnnotations and metrics annotations. |
| hbase.regionserver.podLabels | object | `{}` | Extra labels for hbase.regionserver pods. Override all.podLabels and global.commonLabels; selector labels are preserved. |
| hbase.regionserver.replicaCount | string | `nil` | Number of HBase regionserver nodes. |
| hbase.regionserver.resources | object | `{}` | Resources to allocate for HBase region servers. |
| hbase.regionserver.sizing | object | `{"javaHeapMemoryFraction":"70"}` | HBase region server memory sizing for JVM |
| hbase.regionserver.terminationGracePeriodSeconds | int | `30` | Grace period to stop the pod. We give some time to fix under replicated blocks in Pre Stop hook |
| hbase.regionserver.tolerations | string | `nil` | Toleration labels for pod assignment. |
| hbase.securityContext.enabled | bool | `true` | Whether to explicitly set the UID/GID of the pod. |
| hbase.securityContext.runAsGroup | int | `65534` | GID of the Linux group to use for all pod. |
| hbase.securityContext.runAsUser | int | `65534` | UID of the Linux user to use for all pod. |
| hbase.zookeeper.quorum | string | `"hbase"` | Zookeeper quorum used for single-node Zookeeper installations; not used if `zookeeper.replicaCount` is more than `1`. |
| hdfs.datanode.affinity | object | `{}` | Affinity settings for pod assignment. |
| hdfs.datanode.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods. |
| hdfs.datanode.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object. |
| hdfs.datanode.nodeSelector | object | `{}` | Node labels for pod assignment. |
| hdfs.datanode.persistence.accessModes | list | `["ReadWriteOnce"]` | Access mode for HDFS data nodes. |
| hdfs.datanode.persistence.enabled | bool | `true` | Enable persistence for HDFS data nodes. |
| hdfs.datanode.persistence.size | string | `nil` | Size of volume for HDFS data nodes. |
| hdfs.datanode.persistence.storageClass | string | `nil` | Storage class of the volume for HDFS data nodes. |
| hdfs.datanode.podAnnotations | object | `{}` | Extra annotations for hdfs.datanode pods. Override all.podAnnotations and metrics annotations. |
| hdfs.datanode.podLabels | object | `{}` | Extra labels for hdfs.datanode pods. Override all.podLabels and global.commonLabels; selector labels are preserved. |
| hdfs.datanode.replicaCount | string | `nil` | Number of HDFS data nodes. |
| hdfs.datanode.resources | object | `{}` | Resources to allocate for HDFS data nodes. |
| hdfs.datanode.sizing | object | `{"javaHeapMemoryFraction":"75"}` | HDFS Datanode memory sizing for JVMs in pods |
| hdfs.datanode.terminationGracePeriodSeconds | int | `600` | Grace period to stop the pod. We give some time to fix under replicated blocks in Pre Stop hook |
| hdfs.datanode.tolerations | string | `nil` | Toleration labels for pod assignment. |
| hdfs.image.pullPolicy | string | `"IfNotPresent"` | Pull policy for HDFS datanode. |
| hdfs.image.repository | string | `"stackstate/hadoop"` | Base container image repository for HDFS datanode. |
| hdfs.image.tag | string | `nil` | Default container image tag for HDFS datanode. |
| hdfs.minReplication | int | `2` | Sets the minimum synchronous replication that the namenode will enforce when writing a block. This gives guarantees about the amount of copies of a single block. (If hdfs.datanode.replicaCount is set to a value less than this, the replication factor will be equal to the replicaCount.) |
| hdfs.namenode.affinity | object | `{}` | Affinity settings for pod assignment. |
| hdfs.namenode.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods. |
| hdfs.namenode.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object. |
| hdfs.namenode.nodeSelector | object | `{}` | Node labels for pod assignment. |
| hdfs.namenode.persistence.accessModes | list | `["ReadWriteOnce"]` | Access mode for HDFS name nodes. |
| hdfs.namenode.persistence.enabled | bool | `true` | Enable persistence for HDFS name nodes. |
| hdfs.namenode.persistence.size | string | `"20Gi"` | Size of volume for HDFS name nodes. |
| hdfs.namenode.persistence.storageClass | string | `nil` | Storage class of the volume for HDFS name nodes. |
| hdfs.namenode.podAnnotations | object | `{}` | Extra annotations for hdfs.namenode pods. Override all.podAnnotations and metrics annotations. |
| hdfs.namenode.podLabels | object | `{}` | Extra labels for hdfs.namenode pods. Override all.podLabels and global.commonLabels; selector labels are preserved. |
| hdfs.namenode.resources | object | `{}` | Resources to allocate for HDFS name nodes. |
| hdfs.namenode.sizing | object | `{"javaHeapMemoryFraction":"75"}` | HDFS name node memory sizing for JVM |
| hdfs.namenode.terminationGracePeriodSeconds | int | `30` | Grace period to stop the pod. We give some time to fix under replicated blocks in Pre Stop hook |
| hdfs.namenode.tolerations | string | `nil` | Toleration labels for pod assignment. |
| hdfs.replication | string | `nil` | Sets the target amount of replication. These are the amount replicas hdfs strives for. (If hdfs.datanode.replicaCount is set to a value less than this, the replication factor will be equal to the replicaCount.) |
| hdfs.scc.enabled | bool | `false` | Whether to create an OpenShift SecurityContextConfiguration (required when running on OpenShift) |
| hdfs.secondarynamenode.affinity | object | `{}` | Affinity settings for pod assignment. |
| hdfs.secondarynamenode.enabled | bool | `true` | Enable / disable secondary name nodes. |
| hdfs.secondarynamenode.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods. |
| hdfs.secondarynamenode.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object. |
| hdfs.secondarynamenode.nodeSelector | object | `{}` | Node labels for pod assignment. |
| hdfs.secondarynamenode.persistence.accessModes | list | `["ReadWriteOnce"]` | Access mode for HDFS secondary name nodes. |
| hdfs.secondarynamenode.persistence.enabled | bool | `true` | Enable persistence for HDFS secondary name nodes. |
| hdfs.secondarynamenode.persistence.size | string | `"20Gi"` | Size of volume for HDFS secondary name nodes. |
| hdfs.secondarynamenode.persistence.storageClass | string | `nil` | Storage class of the volume for HDFS secondary name nodes. |
| hdfs.secondarynamenode.podAnnotations | object | `{}` | Extra annotations for hdfs.secondarynamenode pods. Override all.podAnnotations and metrics annotations. |
| hdfs.secondarynamenode.podLabels | object | `{}` | Extra labels for hdfs.secondarynamenode pods. Override all.podLabels and global.commonLabels; selector labels are preserved. |
| hdfs.secondarynamenode.resources | object | `{}` | Resources to allocate for HDFS secondary name nodes. |
| hdfs.secondarynamenode.sizing | object | `{"javaHeapMemoryFraction":"75"}` | HDFS secondary name node memory sizing for JVM |
| hdfs.secondarynamenode.terminationGracePeriodSeconds | int | `30` | Grace period to stop the pod. We give some time to fix under replicated blocks in Pre Stop hook |
| hdfs.secondarynamenode.tolerations | string | `nil` | Toleration labels for pod assignment. |
| hdfs.securityContext.enabled | bool | `true` | Whether to explicitly set the UID/GID of the pod. |
| hdfs.securityContext.fsGroup | int | `65534` |  |
| hdfs.securityContext.runAsGroup | int | `65534` | GID of the Linux group to use for all pod. |
| hdfs.securityContext.runAsUser | int | `65534` | UID of the Linux user to use for all pod. |
| hdfs.version | string | `"3.4.3-so1"` | Full HDFS image tag. |
| hdfs.volumePermissions.enabled | bool | `false` | Whether to chown the data/name node volumes to the UID the HDFS containers run as. Use this when permissions on the volume mounts are wrong, for example after a storage class provisioned them root-owned. The init container runs as root while it does so, which no restricted Pod Security Standard allows, so the namespace needs an exemption. |
| hdfs.volumePermissions.securityContext | object | `{"runAsNonRoot":false,"runAsUser":0}` | Container securityContext for the volumePermissions init container, applied verbatim. It has to run as root to chown files it does not own; root's default capability set already covers that, so it needs neither privileged nor added capabilities. Add `privileged: true` only if a storage backend turns out to require it. |
| serviceAccount.create | bool | `true` | Whether to create serviceAccounts and run the statefulsets under them |
| stackgraph.affinity | object | `{}` | Affinity settings for pod assignment. |
| stackgraph.agentMetricsFilter | string | `""` | Configure metrics scraped by the agent |
| stackgraph.image.pullPolicy | string | `"IfNotPresent"` | The default pullPolicy used for all components of hbase that are stackgraph version dependent; individual service `pullPolicy`s can be overridden (see below). |
| stackgraph.image.repository | string | `"stackstate/stackgraph-hbase"` | The default repository used for the single service stackgraph image |
| stackgraph.image.tag | string | `nil` | The default tag used for the single service stackgraph image |
| stackgraph.nodeSelector | object | `{}` | Node labels for pod assignment. |
| stackgraph.persistence.accessModes | list | `["ReadWriteOnce"]` | Access mode for stackgraph. |
| stackgraph.persistence.enabled | bool | `true` | Enable persistence for HDFS data nodes. |
| stackgraph.persistence.size | string | `nil` | Size of volume for HDFS data nodes. |
| stackgraph.persistence.storageClass | string | `nil` | Storage class of the volume for HDFS data nodes. |
| stackgraph.podAnnotations | object | `{}` | Extra annotations for stackgraph pods. Override all.podAnnotations and metrics annotations. |
| stackgraph.podLabels | object | `{}` | Extra labels for stackgraph pods. Override all.podLabels and global.commonLabels; selector labels are preserved. |
| stackgraph.resources | object | `{}` | Resources to allocate for Stackgraph mono image. |
| stackgraph.securityContext.enabled | bool | `true` | Whether to explicitly set the UID/GID of the pod. |
| stackgraph.securityContext.fsGroup | int | `65534` | UID of the Linux user to use for all pod. |
| stackgraph.securityContext.runAsGroup | int | `65534` | GID of the Linux group to use for all pod. |
| stackgraph.securityContext.runAsUser | int | `65534` | UID of the Linux user to use for all pod. |
| stackgraph.sizing | object | `{"javaHeapMemoryFraction":"60"}` | Stackgraph memory sizing for JVM |
| stackgraph.tolerations | string | `nil` | Toleration labels for pod assignment. |
| stackgraph.version | string | `"8.4.0"` | Version of stackgraph to use |
| statefulset.antiAffinity.strategy | string | `"soft"` | AntiAffinity strategy to use for all StatefulSets. |
| statefulset.antiAffinity.topologyKey | string | `"kubernetes.io/hostname"` | AntiAffinity topology key to use for all StatefulSets. |
| tephra.affinity | object | `{}` | Affinity settings for pod assignment. |
| tephra.extraEnv.open | object | `{}` | Extra open environment variables to inject into pods. |
| tephra.extraEnv.secret | object | `{}` | Extra secret environment variables to inject into pods via a `Secret` object. |
| tephra.image.pullPolicy | string | `nil` | Pull policy for Tephra pods, defaults to `stackgraph.image.pullPolicy` |
| tephra.image.repository | string | `"stackstate/tephra-server"` | Base container image repository for Tephra pods. |
| tephra.image.tag | string | `nil` | Container image tag for Tephra pods, defaults to `version`-`stackgraph.version` |
| tephra.nodeSelector | object | `{}` | Node labels for pod assignment. |
| tephra.persistence.accessModes | list | `["ReadWriteOnce"]` | Access mode for Tephra on Mono mode. |
| tephra.persistence.size | string | `"1Gi"` | Size of volume for Tephra on Mono mode. |
| tephra.persistence.storageClass | string | `nil` | Storage class of the volume for Tephra on Mono mode |
| tephra.podAnnotations | object | `{}` | Extra annotations for tephra pods. Override all.podAnnotations and metrics annotations. |
| tephra.podLabels | object | `{}` | Extra labels for tephra pods. Override all.podLabels and global.commonLabels; selector labels are preserved. |
| tephra.replicaCount | string | `nil` | Number of pods for Tephra pods. |
| tephra.resources | object | `{}` | Resources to allocate for Tephra pods. |
| tephra.securityContext.enabled | bool | `true` | Whether to explicitly set the UID/GID of the pod. |
| tephra.securityContext.fsGroup | int | `65534` | GID of the Linux user to use for fs. |
| tephra.securityContext.runAsGroup | int | `65534` | GID of the Linux group to use for all pod. |
| tephra.securityContext.runAsUser | int | `65534` | UID of the Linux user to use for all pod. |
| tephra.sizing | object | `{"javaHeapMemoryFraction":"65"}` | Tephra memory sizing for JVM |
| tephra.tolerations | string | `nil` | Toleration labels for pod assignment. |
| version | string | `"2.5"` | Version of hbase to use |
| zookeeper.externalServers | string | `"suse-observability-zookeeper-headless"` | The list of external Zookeeper servers. |
