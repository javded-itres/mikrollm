# Metrics (Prometheus)

The gateway exposes Prometheus text at `GET /metrics`.

A scrape refreshes gauges immediately. A background pass also refreshes them every 10 seconds. The Go runtime metrics (`go_*`) come from the Prometheus client. `process_*` appears when the OS exposes them.

## Auth

`/metrics` uses the **MCP bearer**, the same secret as `POST /mcp`:

```
Authorization: Bearer <MIKROLLM_MCP_TOKEN>
```

Without it: `401` and `WWW-Authenticate: Bearer realm="MikroLLM metrics"`.

Set `MIKROLLM_MCP_TOKEN` at start, or rotate it in admin → MCP. The new value is shown once.

Chat keys (`sk-`) do not scrape metrics.

## Two clocks

| Family | Survives restart | Use |
|---|---|---|
| `mikrollm_usage_*`, `mikrollm_api_key_requests_total` | yes, they are read from SQLite | spend, tokens, per key, per model |
| `mikrollm_billing_*` | yes, but `hour` and `day` drop at the UTC boundary | "spent this hour / today" panels |
| `mikrollm_requests_total`, `mikrollm_http_*`, histograms, fallback / guardrail / RPM counters | no | `rate()` and latency. Prometheus treats a restart as a counter reset |

`request_log` keeps 500 rows. Billing does not: each proxied call updates `billing_hour` and `billing_model`.

Money is `usage.cost` from the provider. `usage_saved_usd` and `usage_cache_discount_usd` are the prompt-cache benefit. Do not add the discount on top of cost.

Catalog rows of OpenRouter are counts (`mikrollm_backend_catalog_models`), not one series per model. Labels stay on aliases, backends, key prefixes, and collapsed HTTP routes.

## Scrape

```bash
curl -H "Authorization: Bearer $(cat .mcp-token)" \
  http://127.0.0.1:4000/metrics
```

```yaml
scrape_configs:
  - job_name: mikrollm
    metrics_path: /metrics
    scheme: http
    scrape_interval: 15s
    static_configs:
      - targets: ['127.0.0.1:4000']
    bearer_token: '<MIKROLLM_MCP_TOKEN>'
```

On hAP ax³ keep the interval at 15s or slower. Each scrape reads SQLite.

## Grafana

Prometheus stores the series. The boards live in Grafana.

Import [docs/grafana/mikrollm.json](grafana/mikrollm.json): Grafana → Dashboards → New → Import → Upload. Pick the Prometheus datasource that scrapes this gateway. The `job` and `instance` variables filter targets. Panels cover spend, tokens, HTTP, backend probes, queues, RPM, hub, and the process.

## Useful queries

```promql
sum by (model) (rate(mikrollm_usage_cost_usd_total[1h]))
sum by (model) (rate(mikrollm_usage_tokens_total{type="prompt"}[5m]))
mikrollm_billing_usage_cost_usd{window="day"}
sum by (route) (rate(mikrollm_http_requests_total{status=~"5.."}[5m]))
histogram_quantile(0.95, sum by (le, model) (rate(mikrollm_request_duration_seconds_bucket[5m])))
mikrollm_http_inflight
mikrollm_queue_waiting_jobs
mikrollm_backend_up
mikrollm_api_key_rpm_used / clamp_min(mikrollm_api_key_rpm_limit, 1)
```

## HTTP and process

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `mikrollm_up` | gauge | — | `1` when `/metrics` is served |
| `mikrollm_build_info` | gauge | `version` | `1`. The version is the label |
| `mikrollm_http_inflight` | gauge | — | requests inside the handler, including this scrape |
| `mikrollm_http_requests_total` | counter | `method`, `route`, `status` | every HTTP call. Ids collapse (`/v1/videos/{id}`) |
| `mikrollm_http_request_duration_seconds` | histogram | `method`, `route` | handler time, including queue wait |
| `mikrollm_http_request_bytes_total` | counter | `method`, `route` | `Content-Length` when the client sent one |
| `mikrollm_http_response_bytes_total` | counter | `method`, `route` | bytes written to the client |
| `mikrollm_sqlite_size_bytes` | gauge | — | `page_count * page_size`. The WAL file is extra |
| `go_*` | — | — | heap, goroutines, GC |

## Models and backends

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `mikrollm_configured_models` | gauge | — | aliases in the gateway |
| `mikrollm_loaded_models` | gauge | — | distinct models resident in backend memory |
| `mikrollm_model_up` | gauge | `model`, `enabled` | `1` when the alias is enabled |
| `mikrollm_model_info` | gauge | `model`, `media`, `lb`, `prompt_cache`, `shared`, `fallback` | `1` per alias |
| `mikrollm_model_max_context_tokens` | gauge | `model` | pinned context. `0` means not pinned |
| `mikrollm_backends_healthy` | gauge | — | enabled backends whose last probe succeeded |
| `mikrollm_backend_up` | gauge | `backend`, `kind`, `enabled` | `1` only when enabled **and** the last probe succeeded |
| `mikrollm_backend_enabled` | gauge | `backend`, `kind` | config flag, ignoring probe result |
| `mikrollm_backend_probe_latency_seconds` | gauge | `backend`, `kind` | last probe |
| `mikrollm_backend_probe_age_seconds` | gauge | `backend`, `kind` | age of that probe |
| `mikrollm_backend_inflight` | gauge | `backend`, `kind` | calls the proxy is holding on that backend |
| `mikrollm_backend_catalog_models` | gauge | `backend`, `kind` | how many names the probe saw |
| `mikrollm_backend_loaded_models` | gauge | `backend`, `kind` | how many of those are in memory |

## Traffic

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `mikrollm_connections_total` | counter | `key` | proxied calls by key prefix |
| `mikrollm_requests_total` | counter | `model`, `backend`, `path`, `status` | proxied calls. `path` is `upstream`. The HTTP route is on `mikrollm_http_requests_total` |
| `mikrollm_request_duration_seconds` | histogram | `model`, `backend`, `path` | backend latency. Buckets run to 300s for video |
| `mikrollm_fallbacks_total` | counter | `model`, `fallback` | hop onto the fallback alias |
| `mikrollm_guardrail_blocked_total` | counter | `policy` | guardrail blocks |
| `mikrollm_rate_limited_total` | counter | `key` | RPM rejections (`429`) |
| `mikrollm_admin_login_total` | counter | `result` | `ok` or `fail` for admin and MCP password checks |

## Usage and billing

Lifetime counters, one series per alias, backend, and key prefix (capped at 2000 rows, busiest first):

| Metric | Labels | Meaning |
|---|---|---|
| `mikrollm_usage_requests_total` | `model`, `backend`, `key` | proxied calls |
| `mikrollm_usage_errors_total` | `model`, `backend`, `key` | status ≥ 400 |
| `mikrollm_usage_tokens_total` | `model`, `backend`, `key`, `type` | `prompt`, `completion`, `cached`, `cache_write` |
| `mikrollm_usage_bytes_out_total` | `model`, `backend`, `key` | response bytes |
| `mikrollm_usage_cost_usd_total` | `model`, `backend`, `key` | billed USD |
| `mikrollm_usage_saved_usd_total` | `model`, `backend`, `key` | cache savings |
| `mikrollm_usage_prompt_usd_total` | `model`, `backend`, `key` | list-price prompt USD |
| `mikrollm_usage_cache_discount_usd_total` | `model`, `backend`, `key` | cache discount USD |

Window gauges. `window` is `hour`, `day`, or `all`, in UTC. `hour` and `day` fall back to zero at the boundary. `all` is the sum of `billing_hour`.

| Metric | Labels |
|---|---|
| `mikrollm_billing_requests` | `window` |
| `mikrollm_billing_errors` | `window` |
| `mikrollm_billing_tokens` | `window`, `type` |
| `mikrollm_billing_bytes_out` | `window` |
| `mikrollm_billing_usage_cost_usd` | `window` |
| `mikrollm_billing_saved_usd` | `window` |

Rows written before this build have zeros in `cache_write`, bytes, and errors. New calls fill them.

## Keys, cache, queues

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `mikrollm_api_keys` | gauge | `enabled` | how many virtual keys |
| `mikrollm_api_key_requests_total` | counter | `key`, `name` | `TouchKey` count, from SQLite |
| `mikrollm_api_key_rpm_limit` | gauge | `key`, `name` | `0` means unlimited |
| `mikrollm_api_key_rpm_used` | gauge | `key`, `name` | calls in the open minute |
| `mikrollm_api_key_last_used_seconds` | gauge | `key`, `name` | age. Absent until first use |
| `mikrollm_prompt_cache` | gauge | `mode` | `1` on `off`, `auto`, or `on` |
| `mikrollm_queue_waiting_jobs` | gauge | `queue` | waiting jobs |
| `mikrollm_queue_running_jobs` | gauge | `queue` | running jobs |
| `mikrollm_queue_waiting_bytes` | gauge | `queue` | bytes of waiting jobs |
| `mikrollm_queue_running_bytes` | gauge | `queue` | bytes of running jobs |
| `mikrollm_queue_oldest_wait_seconds` | gauge | `queue` | age of the oldest waiting job |
| `mikrollm_queue_jobs` | gauge | `queue`, `status` | rows still stored (`waiting`, `running`, `done`, `error`, `dropped`, `overflow`, `canceled`) |
| `mikrollm_queue_step_busy` | gauge | `queue`, `step`, `model` | in-flight on that step |
| `mikrollm_queue_step_capacity` | gauge | `queue`, `step`, `model` | cap |
| `mikrollm_queue_step_usage` | gauge | `queue`, `step`, `model` | busy / cap |
| `mikrollm_queue_step_up` | gauge | `queue`, `step`, `model` | `1` when the alias still routes |
| `mikrollm_queue_limit_jobs` | gauge | — | `MIKROLLM_QUEUE_MAX_JOBS` |
| `mikrollm_queue_limit_bytes` | gauge | — | `MIKROLLM_QUEUE_MAX_BYTES` |
| `mikrollm_queue_limit_wait_seconds` | gauge | — | `MIKROLLM_QUEUE_MAX_WAIT` |

## Hub, guardrails, agents

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `mikrollm_hub_enabled` | gauge | — | node participates in the hub |
| `mikrollm_hub_peers` | gauge | `online` | peers. `0` when the hub is off |
| `mikrollm_hub_peer_aliases` | gauge | — | aliases those peers announce |
| `mikrollm_hub_cap` | gauge | `kind` | `chat`, `images`, `videos` |
| `mikrollm_hub_publish` | gauge | `kind` | `mcp` or `a2a` names are published |
| `mikrollm_security_policies` | gauge | `enabled` | guardrail policies |
| `mikrollm_mcp_upstreams` | gauge | `enabled` | MCP upstreams |
| `mikrollm_a2a_agents` | gauge | `enabled` | A2A agents |
| `mikrollm_a2a_groups` | gauge | — | groups |
| `mikrollm_a2a_messages` | gauge | `status` | stored dialogue rows |
| `mikrollm_ollama_jobs` | gauge | `status`, `kind` | pull and load jobs |

## Alerts that match this gateway

- `mikrollm_up == 0` or the scrape fails: the process is down or the MCP token is wrong.
- `mikrollm_backends_healthy == 0` for 2 minutes: nothing to route to. `/ready` is the same fact.
- `mikrollm_backend_probe_age_seconds > 60` while the backend is enabled: probes are stuck.
- `mikrollm_queue_oldest_wait_seconds > 30` or waiting jobs near `mikrollm_queue_limit_jobs`.
- `rate(mikrollm_rate_limited_total[5m]) > 0` on a key that should not be capped.
- `sum(rate(mikrollm_usage_cost_usd_total[1h]))` against the day's budget. Pair it with `mikrollm_billing_usage_cost_usd{window="day"}`.
- `mikrollm_sqlite_size_bytes` growing without bound: `billing_hour` and `billing_model` are the tables that keep history. `billing_model` is one row per alias/backend/key, not per request.
