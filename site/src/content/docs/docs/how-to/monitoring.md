---
title: Monitor and trace pillar-csi
description: Scrape Prometheus metrics for pool space, agent health and failed operations, and send OpenTelemetry traces that show which step failed for one PVC.
---

pillar-csi serves Prometheus metrics from the controller, the agent and the node plugin, and it can send OpenTelemetry traces over OTLP/gRPC. Use metrics to see that something is wrong across the cluster. Use traces to see which step failed for one volume.

The controller's own metrics are always served. Everything else is off by default.

## Turn on metrics

Add this to your Helm values. `podMonitor` needs the Prometheus Operator:

```yaml
# values.yaml
metrics:
  enabled: true
  podMonitor:
    enabled: true
```

```sh
helm upgrade pillar-csi oci://ghcr.io/isac322/charts/pillar-csi \
  --version 0.5.4 \
  --namespace pillar-csi \
  -f values.yaml
```

If your Prometheus selects PodMonitors by label, set `metrics.podMonitor.labels` to match.

Without the Prometheus Operator, leave `podMonitor` off and scrape these ports at `/metrics`:

| Endpoint | Port | Access |
|---|---|---|
| Controller | 8080 | HTTPS with a self-signed certificate. The scraper needs a service account token that may `get` the `/metrics` URL. |
| Agent, on each storage node | 9501 | Plain HTTP on the node IP |
| Node plugin, on each worker | 9502 | Plain HTTP on the node IP |
| CSI provisioner, attacher and resizer, in the controller pod | 8090, 8091, 8092 | Plain HTTP |

If you run the [file driver](/docs/how-to/import-filesystem/), its controller and node plugin serve their own metrics on 8180 and 9503. The PodMonitors do not cover those two ports.

The agent and node endpoints have no authentication. They carry no volume, PV or NQN names, but they do show pool names and storage addresses. Restrict them with a host firewall if other machines can reach your nodes.

## Metrics to watch

| Question | Metric |
|---|---|
| Is a pool running out of space? | `pillar_csi_pool_available_bytes`, `pillar_csi_pool_size_bytes` |
| Is LVM thin pool metadata filling up? | `pillar_csi_pool_thin_metadata_used_ratio` |
| Which agent or store is not ready, and why? | `pillar_csi_resource_status_condition` |
| Which calls to an agent fail? | `pillar_csi_agent_client_requests_total{code!="OK"}` |
| Are volumes stuck half-created? | `pillar_csi_volumes{phase="CreatePartial"}` |
| Is a worker's NVMe-oF connection degraded? | `pillar_csi_node_nvmeof_controllers{state!="live"}` |
| Does periodic trim work? | `pillar_csi_node_trim_operations_total` |
| When does a loaded mTLS certificate expire? | `pillar_csi_tls_certificate_not_after_timestamp_seconds` |

For how full a PVC's filesystem is, use the kubelet's `kubelet_volume_stats_*` metrics. They do not work for an [adopted directory or ZFS filesystem](/docs/how-to/import-filesystem/), which reports only its total size. Watch the quota on the storage node instead, with `xfs_quota`, `repquota -P` or `zfs list`.

## Add alerts

The chart does not ship alert rules. These two are a good start:

```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata:
  name: pillar-csi
  namespace: pillar-csi
spec:
  groups:
    - name: pillar-csi
      rules:
        - alert: PillarPoolSpaceLow
          expr: pillar_csi_pool_available_bytes / pillar_csi_pool_size_bytes < 0.10
          for: 15m
          labels: {severity: warning}
          annotations:
            summary: "Pool {{ $labels.pool }} has less than 10% space left"
        - alert: PillarAgentDisconnected
          expr: |
            pillar_csi_resource_status_condition{kind="PillarAgent", type="AgentConnected", status!="True"} == 1
          for: 5m
          labels: {severity: critical}
          annotations:
            summary: "PillarAgent {{ $labels.name }} is not connected ({{ $labels.reason }})"
```

The [telemetry reference](https://github.com/isac322/pillar-csi/blob/master/docs/observability.md#example-alert-rules) has more rules, for thin pools, stuck volumes, exports and certificates.

## Turn on tracing

Point pillar-csi at any backend that accepts OTLP over gRPC, such as Grafana Tempo or Jaeger:

```yaml
# values.yaml
tracing:
  enabled: true
  endpoint: http://tempo-distributor.monitoring:4317
```

For a collector on every node, use `http://$(HOST_IP):4317`. The URL scheme decides encryption: `http://` sends traces in plaintext and `https://` uses TLS, whatever `tracing.insecure` says. To keep only part of the traces, set `tracing.samplerRatio`, for example `"0.1"` for one in ten.

## Find why one PVC is stuck

For a claim that stays `Pending`, search Grafana Tempo by its name. This finds the controller's attempts, with the agent calls inside them:

```text
{ span.pillar_csi.pvc.name = "data" && span.pillar_csi.pvc.namespace = "app" }
```

To list only the failed calls, add `&& span.error.type != nil`. Do not filter on `status = error`: a refused request, such as one with invalid settings, does not set it.

For a claim that is bound while its pod does not start, search by the volume handle. This finds the controller's attach and the worker's mount, which are separate traces:

```sh
PV=$(kubectl get pvc data -n app -o jsonpath='{.spec.volumeName}')
kubectl get pv "$PV" -o jsonpath='{.spec.csi.volumeHandle}'
```

```text
{ span.pillar_csi.volume.id = "<volume handle>" }
```

In Jaeger, pick `pillar-csi-controller` or `pillar-csi-node` as the service and search for the same names as tags, for example `pillar_csi.pvc.name=data`.

The file driver's controller does not send traces. For its claims, read the events and the log:

```sh
kubectl describe pvc data -n app
kubectl logs -n pillar-csi deploy/pillar-csi-controller -c file-controller
```

## Go from a log line to its trace

Each failed call writes one log line with `rpc failed`. If the call was sampled, the line has a `trace_id` that you can paste into Tempo or Jaeger:

```sh
kubectl logs -n pillar-csi -l app.kubernetes.io/component=agent -c agent --tail=-1 \
  | grep '"msg":"rpc failed"'
```

A line without `trace_id` means that tracing is off or the call was not sampled.

## Reference

The [telemetry reference](https://github.com/isac322/pillar-csi/blob/master/docs/observability.md) in the repository lists every metric, label, span and attribute. For the chart settings, see [`metrics`](/docs/reference/helm-values/#metrics) and [`tracing`](/docs/reference/helm-values/#tracing) in the Helm values.
