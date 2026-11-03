# Метрики (Prometheus)

Шлюз отдаёт текст Prometheus на `GET /metrics`.

Каждый съём сразу обновляет датчики. Фоновый проход делает то же каждые 10 секунд. Метрики среды Go (`go_*`) отдаёт клиент Prometheus. `process_*` появляются, когда их отдаёт ОС.

## Авторизация

`/metrics` принимает **MCP-токен**, тот же, что и `POST /mcp`:

```
Authorization: Bearer <MIKROLLM_MCP_TOKEN>
```

Без него: `401` и `WWW-Authenticate: Bearer realm="MikroLLM metrics"`.

Задайте `MIKROLLM_MCP_TOKEN` при старте или покрутите в админке → MCP. Новое значение показывается один раз.

Ключи чата (`sk-`) метрики не снимают.

## Два времени

| Семейство | Переживает рестарт | Зачем |
|---|---|---|
| `mikrollm_usage_*`, `mikrollm_api_key_requests_total` | да, читаются из SQLite | деньги, токены, ключ, модель |
| `mikrollm_billing_*` | да, но `hour` и `day` обнуляются на границе UTC | панели «этот час / сегодня» |
| `mikrollm_requests_total`, `mikrollm_http_*`, гистограммы, счётчики fallback / guardrail / RPM | нет | `rate()` и задержка. Рестарт для Prometheus — обычный сброс счётчика |

`request_log` хранит 500 строк. Биллинг — нет: каждый проксированный вызов обновляет `billing_hour` и `billing_model`.

Деньги — это `usage.cost` провайдера. `usage_saved_usd` и `usage_cache_discount_usd` — выгода кэша промпта. Скидку не прибавляют к cost.

Каталог OpenRouter — это число (`mikrollm_backend_catalog_models`), а не серия на каждую модель. Метки остаются на alias, бэкендах, префиксах ключей и свёрнутых HTTP-маршрутах.

## Съём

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

На hAP ax³ интервал 15 с или реже. Каждый съём читает SQLite.

## Grafana

Prometheus хранит ряды. Доски открываются в Grafana.

Импорт [docs/grafana/mikrollm.json](../grafana/mikrollm.json): Grafana → Dashboards → New → Import → Upload. Укажите источник Prometheus, который снимает этот шлюз. Переменные `job` и `instance` фильтруют цели. На доске расход, токены, HTTP, пробники бэкендов, очереди, RPM, hub и процесс.

## Полезные запросы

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

## HTTP и процесс

| Метрика | Тип | Метки | Смысл |
|---|---|---|---|
| `mikrollm_up` | gauge | — | `1`, когда `/metrics` отвечает |
| `mikrollm_build_info` | gauge | `version` | `1`. Версия — в метке |
| `mikrollm_http_inflight` | gauge | — | запросы внутри обработчика, включая этот съём |
| `mikrollm_http_requests_total` | counter | `method`, `route`, `status` | каждый HTTP-вызов. Идентификаторы свёрнуты (`/v1/videos/{id}`) |
| `mikrollm_http_request_duration_seconds` | histogram | `method`, `route` | время обработчика, включая ожидание в очереди |
| `mikrollm_http_request_bytes_total` | counter | `method`, `route` | `Content-Length`, если клиент его прислал |
| `mikrollm_http_response_bytes_total` | counter | `method`, `route` | байты, записанные клиенту |
| `mikrollm_sqlite_size_bytes` | gauge | — | `page_count * page_size`. Файл WAL отдельно |
| `go_*` | — | — | куча, горутины, GC |

## Модели и бэкенды

| Метрика | Тип | Метки | Смысл |
|---|---|---|---|
| `mikrollm_configured_models` | gauge | — | alias в шлюзе |
| `mikrollm_loaded_models` | gauge | — | разные модели, которые сейчас в памяти бэкенда |
| `mikrollm_model_up` | gauge | `model`, `enabled` | `1`, если alias включён |
| `mikrollm_model_info` | gauge | `model`, `media`, `lb`, `prompt_cache`, `shared`, `fallback` | `1` на alias |
| `mikrollm_model_max_context_tokens` | gauge | `model` | заданный контекст. `0` — шлюз его не фиксирует |
| `mikrollm_backends_healthy` | gauge | — | включённые бэкенды, чей последний пробник успешен |
| `mikrollm_backend_up` | gauge | `backend`, `kind`, `enabled` | `1` только если включён **и** последний пробник успешен |
| `mikrollm_backend_enabled` | gauge | `backend`, `kind` | флаг конфига, без учёта пробника |
| `mikrollm_backend_probe_latency_seconds` | gauge | `backend`, `kind` | последний пробник |
| `mikrollm_backend_probe_age_seconds` | gauge | `backend`, `kind` | возраст этого пробника |
| `mikrollm_backend_inflight` | gauge | `backend`, `kind` | вызовы, которые прокси держит на этом бэкенде |
| `mikrollm_backend_catalog_models` | gauge | `backend`, `kind` | сколько имён увидел пробник |
| `mikrollm_backend_loaded_models` | gauge | `backend`, `kind` | сколько из них в памяти |

## Трафик

| Метрика | Тип | Метки | Смысл |
|---|---|---|---|
| `mikrollm_connections_total` | counter | `key` | проксированные вызовы по префиксу ключа |
| `mikrollm_requests_total` | counter | `model`, `backend`, `path`, `status` | проксированные вызовы. `path` равен `upstream`. HTTP-маршрут — в `mikrollm_http_requests_total` |
| `mikrollm_request_duration_seconds` | histogram | `model`, `backend`, `path` | задержка бэкенда. Корзины до 300 с для видео |
| `mikrollm_fallbacks_total` | counter | `model`, `fallback` | переход на запасной alias |
| `mikrollm_guardrail_blocked_total` | counter | `policy` | блокировки guardrail |
| `mikrollm_rate_limited_total` | counter | `key` | отказы RPM (`429`) |
| `mikrollm_admin_login_total` | counter | `result` | `ok` или `fail` для пароля админки и MCP |

## Использование и биллинг

Счётчики за всё время, серия на alias, бэкенд и префикс ключа (не больше 2000 строк, сначала самые частые):

| Метрика | Метки | Смысл |
|---|---|---|
| `mikrollm_usage_requests_total` | `model`, `backend`, `key` | проксированные вызовы |
| `mikrollm_usage_errors_total` | `model`, `backend`, `key` | статус ≥ 400 |
| `mikrollm_usage_tokens_total` | `model`, `backend`, `key`, `type` | `prompt`, `completion`, `cached`, `cache_write` |
| `mikrollm_usage_bytes_out_total` | `model`, `backend`, `key` | байты ответа |
| `mikrollm_usage_cost_usd_total` | `model`, `backend`, `key` | списанные USD |
| `mikrollm_usage_saved_usd_total` | `model`, `backend`, `key` | экономия кэша |
| `mikrollm_usage_prompt_usd_total` | `model`, `backend`, `key` | прайс промпта до скидки |
| `mikrollm_usage_cache_discount_usd_total` | `model`, `backend`, `key` | скидка кэша, USD |

Датчики окон. `window` — `hour`, `day` или `all`, в UTC. `hour` и `day` падают в ноль на границе. `all` — сумма `billing_hour`.

| Метрика | Метки |
|---|---|
| `mikrollm_billing_requests` | `window` |
| `mikrollm_billing_errors` | `window` |
| `mikrollm_billing_tokens` | `window`, `type` |
| `mikrollm_billing_bytes_out` | `window` |
| `mikrollm_billing_usage_cost_usd` | `window` |
| `mikrollm_billing_saved_usd` | `window` |

Строки, записанные до этой сборки, имеют нули в `cache_write`, байтах и ошибках. Новые вызовы их заполняют.

## Ключи, кэш, очереди

| Метрика | Тип | Метки | Смысл |
|---|---|---|---|
| `mikrollm_api_keys` | gauge | `enabled` | сколько виртуальных ключей |
| `mikrollm_api_key_requests_total` | counter | `key`, `name` | счётчик `TouchKey` из SQLite |
| `mikrollm_api_key_rpm_limit` | gauge | `key`, `name` | `0` — без лимита |
| `mikrollm_api_key_rpm_used` | gauge | `key`, `name` | вызовы в текущей минуте |
| `mikrollm_api_key_last_used_seconds` | gauge | `key`, `name` | возраст. Нет серии до первого вызова |
| `mikrollm_prompt_cache` | gauge | `mode` | `1` на `off`, `auto` или `on` |
| `mikrollm_queue_waiting_jobs` | gauge | `queue` | ждущие задачи |
| `mikrollm_queue_running_jobs` | gauge | `queue` | выполняемые задачи |
| `mikrollm_queue_waiting_bytes` | gauge | `queue` | байты ждущих задач |
| `mikrollm_queue_running_bytes` | gauge | `queue` | байты выполняемых задач |
| `mikrollm_queue_oldest_wait_seconds` | gauge | `queue` | возраст самой старой ждущей задачи |
| `mikrollm_queue_jobs` | gauge | `queue`, `status` | ещё лежащие строки (`waiting`, `running`, `done`, `error`, `dropped`, `overflow`, `canceled`) |
| `mikrollm_queue_step_busy` | gauge | `queue`, `step`, `model` | занятые слоты шага |
| `mikrollm_queue_step_capacity` | gauge | `queue`, `step`, `model` | предел |
| `mikrollm_queue_step_usage` | gauge | `queue`, `step`, `model` | занято / предел |
| `mikrollm_queue_step_up` | gauge | `queue`, `step`, `model` | `1`, если alias ещё маршрутизируется |
| `mikrollm_queue_limit_jobs` | gauge | — | `MIKROLLM_QUEUE_MAX_JOBS` |
| `mikrollm_queue_limit_bytes` | gauge | — | `MIKROLLM_QUEUE_MAX_BYTES` |
| `mikrollm_queue_limit_wait_seconds` | gauge | — | `MIKROLLM_QUEUE_MAX_WAIT` |

## Hub, guardrail, агенты

| Метрика | Тип | Метки | Смысл |
|---|---|---|---|
| `mikrollm_hub_enabled` | gauge | — | узел участвует в hub |
| `mikrollm_hub_peers` | gauge | `online` | соседи. `0`, когда hub выключен |
| `mikrollm_hub_peer_aliases` | gauge | — | alias, которые они объявляют |
| `mikrollm_hub_cap` | gauge | `kind` | `chat`, `images`, `videos` |
| `mikrollm_hub_publish` | gauge | `kind` | публикуются имена `mcp` или `a2a` |
| `mikrollm_security_policies` | gauge | `enabled` | политики guardrail |
| `mikrollm_mcp_upstreams` | gauge | `enabled` | upstream MCP |
| `mikrollm_a2a_agents` | gauge | `enabled` | агенты A2A |
| `mikrollm_a2a_groups` | gauge | — | группы |
| `mikrollm_a2a_messages` | gauge | `status` | сохранённые реплики |
| `mikrollm_ollama_jobs` | gauge | `status`, `kind` | задачи pull и load |

## Тревоги под этот шлюз

- `mikrollm_up == 0` или съём падает: процесс не жив или неверен MCP-токен.
- `mikrollm_backends_healthy == 0` две минуты: маршрутизировать некуда. То же говорит `/ready`.
- `mikrollm_backend_probe_age_seconds > 60` при включённом бэкенде: пробники стоят.
- `mikrollm_queue_oldest_wait_seconds > 30` или ждущие задачи близко к `mikrollm_queue_limit_jobs`.
- `rate(mikrollm_rate_limited_total[5m]) > 0` на ключе, который не должен упираться в RPM.
- `sum(rate(mikrollm_usage_cost_usd_total[1h]))` против дневного бюджета. Рядом `mikrollm_billing_usage_cost_usd{window="day"}`.
- `mikrollm_sqlite_size_bytes` растёт без предела: историю держат `billing_hour` и `billing_model`. `billing_model` — одна строка на alias/бэкенд/ключ, не на запрос.
