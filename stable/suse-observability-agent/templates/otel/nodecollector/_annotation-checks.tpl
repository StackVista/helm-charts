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
%%env_<NAME>%% resolves from the collector's environment: the collector expands ${env:NAME} in its config at load,
so global.extraEnv values must not contain double quotes or backslashes.
Prometheus reserves the Authorization header, so it goes into the scrape config's authorization block.
*/}}
{{- define "stackstate-k8s-agent.nodeCollector.annotationScrapeConfigs" -}}
{{- $envNames := concat (keys .Values.global.extraEnv.open) (keys .Values.global.extraEnv.secret) | uniq | sortAlpha -}}
`let envs = { {{- range $i, $name := $envNames }}{{ if $i }}, {{ end }}"{{ $name }}": "${env:{{ $name }}}"{{ end -}} };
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
  let hdrs = i.extra_headers ?? {};
  let hk = keys(hdrs);
  let hv = map(hk, let h = string(hdrs[#]); reduce(keys(envs), replace(#acc, "%%env_" + # + "%%", envs[#]), h));
  let auth = filter(0..(len(hk) - 1), lower(hk[#]) == "authorization");
  let other = filter(0..(len(hk) - 1), lower(hk[#]) != "authorization");
  let authJSON = len(auth) == 0 ? "" : (let a = split(hv[auth[0]], " ", 2);
    ",\"authorization\":" + toJSON(len(a) > 1 ? {"type": a[0], "credentials": a[1]} : {"credentials": a[0]}));
  let headersJSON = len(other) == 0 ? "" :
    ",\"http_headers\":{" + join(map(other, toJSON(hk[#]) + ":" + toJSON({"values": [hv[#]]})), ",") + "}";
  let names = flatten(map(i.metrics ?? ["*"], type(#) == "map" ? keys(#) : [#]));
  fromJSON(trimSuffix(toJSON({
    "job_name": "ad/" + pod.namespace + "/" + pod.name + "/" + container_name + "/" + string(ix),
    "scrape_interval": "40s",
    "scrape_timeout": "10s",
    "fallback_scrape_protocol": "PrometheusText0.0.4",
    "scheme": trimSuffix(p[0], ":"),
    "metrics_path": "/" + join(p[3:], "/"),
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
  }), "}") + authJSON + headersJSON + "}")
)`
{{- end -}}
