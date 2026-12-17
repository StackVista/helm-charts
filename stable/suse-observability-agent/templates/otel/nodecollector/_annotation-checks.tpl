{{- /*
receiver_creator expressions for Agent V2's Pod-annotation openmetrics checks, evaluated per pod.container
endpoint with expr-lang. The rule environment renames type() to typeOf(). The scrape_configs value is one
backtick expression, so it keeps its list type. In the collector config a relabel $ is written $$.
*/}}
{{- define "stackstate-k8s-agent.nodeCollector.annotationRule" -}}
type == "pod.container" && (
  (("ad.stackstate.com/" + container_name + ".check_names") in pod.annotations
    && "openmetrics" in fromJSON(pod.annotations["ad.stackstate.com/" + container_name + ".check_names"])
    && (pod.annotations["ad.stackstate.com/" + container_name + ".instances"] ?? "") contains "prometheus_url")
  || (("ad.stackstate.com/" + container_name + ".checks") in pod.annotations
    && "openmetrics" in fromJSON(pod.annotations["ad.stackstate.com/" + container_name + ".checks"])
    && pod.annotations["ad.stackstate.com/" + container_name + ".checks"] contains "prometheus_url"))
{{- end -}}

{{- /*
check_names and instances are index-aligned lists; an instances entry may itself be a list of instances.
Agent V2's openmetrics check only accepts prometheus_url.
%%env_<NAME>%% takes global.extraEnv values. Open values are rendered into the expression as JSON strings, with $
escaped for the collector's config expansion and ` escaped, since receiver_creator ends the expression at a backtick. Secret values are never in the config: a secret header value becomes
a file reference, so it is supported where it is a whole header value or an Authorization credential.
Prometheus rejects reserved headers (prometheus/common ReservedHeaders), so those are dropped; Authorization goes into the
scrape config's authorization block, or basic_auth
for a literal Basic credential. A secret Basic credential is not supported: Prometheus needs the decoded password.
A query string in prometheus_url becomes params, because metrics_path is a path only.
*/}}
{{- define "stackstate-k8s-agent.nodeCollector.annotationScrapeConfigs" -}}
{{- $open := .Values.global.extraEnv.open -}}
{{- $secretNames := keys .Values.global.extraEnv.secret | sortAlpha -}}
`let envs = { {{- range $i, $name := keys $open | sortAlpha }}{{ if $i }}, {{ end }}{{ $name | toJson }}: {{ get $open $name | toString | toJson | replace "$" "$$" | replace "`" "\\u0060" }}{{ end -}} };
let secrets = [{{ range $i, $name := $secretNames }}{{ if $i }}, {{ end }}{{ $name | toJson }}{{ end }}];
let reserved = ["host", "content-encoding", "content-length", "content-type", "user-agent", "connection", "keep-alive",
  "proxy-authenticate", "proxy-authorization", "www-authenticate", "accept-encoding", "x-prometheus-remote-write-version",
  "x-prometheus-remote-read-version", "x-prometheus-scrape-timeout-seconds", "x-amz-date", "x-amz-security-token"];
let secretDir = {{ include "stackstate-k8s-agent.nodeCollector.extraEnvSecretDir" . | toJson }};
let k = "ad.stackstate.com/" + container_name;
let insts = (k + ".check_names") in pod.annotations
  ? (let names = fromJSON(pod.annotations[k + ".check_names"]);
     let raw = fromJSON(pod.annotations[k + ".instances"]);
     flatten(map(filter(0..(len(names) - 1), names[#] == "openmetrics"),
       type(raw[#]) == "array" ? raw[#] : [raw[#]])))
  : fromJSON(pod.annotations[k + ".checks"]).openmetrics.instances;
map(filter(insts, "prometheus_url" in #), let i = #; let ix = #index;
  let u = reduce(keys(envs), replace(#acc, "%%env_" + # + "%%", envs[#]), replace(i.prometheus_url, "%%host%%", endpoint));
  let p = split(u, "/");
  let pq = split(join(p[3:], "/"), "?", 2);
  let qs = len(pq) > 1 ? filter(split(pq[1], "&"), # != "") : [];
  let qk = uniq(map(qs, split(#, "=", 2)[0]));
  let paramsJSON = len(qk) == 0 ? "" :
    ",\"params\":{" + join(map(qk, let q = #; toJSON(q) + ":" + toJSON(map(filter(qs, split(#, "=", 2)[0] == q), let kv = split(#, "=", 2); len(kv) > 1 ? kv[1] : ""))), ",") + "}";
  let hdrs = i.extra_headers ?? {};
  let hk = keys(hdrs);
  let hv = map(hk, let h = string(hdrs[#]); reduce(keys(envs), replace(#acc, "%%env_" + # + "%%", envs[#]), h));
  let secretOf = map(hv, let v = trim(#); hasPrefix(v, "%%env_") && hasSuffix(v, "%%") && trimSuffix(trimPrefix(v, "%%env_"), "%%") in secrets ? trimSuffix(trimPrefix(v, "%%env_"), "%%") : "");
  let auth = filter(0..(len(hk) - 1), lower(hk[#]) == "authorization");
  let other = filter(0..(len(hk) - 1), lower(hk[#]) != "authorization" && !(lower(hk[#]) in reserved));
  let authJSON = len(auth) == 0 ? "" : (let a = split(trim(hv[auth[0]]), " ", 2);
    let cred = len(a) > 1 ? a[1] : a[0];
    let secret = hasPrefix(cred, "%%env_") && hasSuffix(cred, "%%") && trimSuffix(trimPrefix(cred, "%%env_"), "%%") in secrets ? trimSuffix(trimPrefix(cred, "%%env_"), "%%") : "";
    len(a) > 1 && lower(a[0]) == "basic" ? (secret != "" ? "" : (let up = split(fromBase64(a[1]), ":", 2);
      ",\"basic_auth\":" + toJSON({"username": up[0], "password": len(up) > 1 ? up[1] : ""})))
    : ",\"authorization\":" + toJSON(len(a) > 1 && secret != "" ? {"type": a[0], "credentials_file": secretDir + secret}
      : (len(a) > 1 ? {"type": a[0], "credentials": a[1]} : {"credentials": a[0]})));
  let headersJSON = len(other) == 0 ? "" :
    ",\"http_headers\":{" + join(map(other, toJSON(hk[#]) + ":" + toJSON(secretOf[#] != "" ? {"files": [secretDir + secretOf[#]]} : {"values": [hv[#]]})), ",") + "}";
  let names = flatten(map(i.metrics ?? ["*"], type(#) == "map" ? keys(#) : [#]));
  fromJSON(trimSuffix(toJSON({
    "job_name": "ad/" + pod.namespace + "/" + pod.name + "/" + container_name + "/" + string(ix),
    "scrape_interval": "40s",
    "scrape_timeout": "10s",
    "fallback_scrape_protocol": "PrometheusText0.0.4",
    "scheme": trimSuffix(p[0], ":"),
    "metrics_path": "/" + pq[0],
    "static_configs": [{
      "targets": [p[2]],
      "labels": {
        "sts_ad_namespace": i.namespace ?? "",
        "sts_ad_renames": "{" + join(flatten(map(filter(i.metrics ?? [], type(#) == "map"), let m = #; map(keys(m), toJSON(#) + ":" + toJSON(m[#])))), ",") + "}",
        "sts_ad_type_overrides": "{" + join(map(keys(i.type_overrides ?? {}), toJSON(#) + ":" + toJSON(i.type_overrides[#])), ",") + "}"
      }
    }],
    "metric_relabel_configs": [{
      "source_labels": ["__name__"],
      "action": "keep",
      "regex": "(?:" + join(map(names, replace(#, "*", ".*")), "|") + ")(?:_total|_bucket|_sum|_count)?"
    }, {
      "source_labels": ["__name__", "le"],
      "regex": "(.+)_bucket;.+",
      "target_label": "__name__",
      "replacement": "$${1}:bucket"
    }]
  }), "}") + paramsJSON + authJSON + headersJSON + "}")
)`
{{- end -}}

{{- define "stackstate-k8s-agent.nodeCollector.extraEnvSecretDir" -}}
/etc/extra-env/
{{- end -}}
