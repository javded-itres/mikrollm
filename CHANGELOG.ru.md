# Changelog

[English](CHANGELOG.md) · **Русский**

## 0.0.22 — 2026-12-30

- В блоке «Участник hub сети» можно ввести код из кабинета хаба. Пустое поле узел не отвязывает.
- В том же блоке тихая ссылка на канал Telegram.

## 0.0.21 — 2026-12-28

- Участник hub передаёт токен узла в `Authorization` на relay (чат, голос, MCP и A2A). Хаб узнаёт узел по этому заголовку для лимита без шаринга. Если участие выключено или токена нет, заголовок не отправляется.

## 0.0.20 — 2026-12-24

- Hub релеит голос: `POST /v1/audio/transcriptions` и `POST /v1/audio/speech` теперь работают и для alias за hub. Запрос упаковывается (`model`, content type, base64 тела) и передаётся пир-узлу, тот вызывает свой локальный `/v1/audio/…` под релей-секретом и разворачивает ответ. Синтез возвращается в base64 (до 6 МиБ), распознавание — JSON-текстом.

## 0.0.19 — 2026-12-16

- Админка **Коммунальный хаб**: включение регистрации, публичный адрес и SMTP, список пользователей с числом запросов, токенами и ошибками. Блокировка, разблокировка и удаление. Блокировка выключает ключ пользователя.
- `POST /v1/communal/register` отправляет ссылку подтверждения и код на 20 минут. Если адрес уже есть, уходит письмо о входе, а не вторая учётная запись. Заблокированный адрес отклоняется.
- `GET /v1/communal/confirm` подтверждает почту. `POST /v1/communal/claim` проверяет код и отдаёт бессрочный ключ. Ключ вызывает alias, которые в момент выпуска отдаются в hub. Повторный вход заменяет прежний ключ.
- Пока администратор не включил режим, регистрация выключена. Без SMTP запрос возвращает ошибку и ключ не выпускается.

## 0.0.18 — 2026-12-12

- Голос: `POST /v1/audio/transcriptions` и `POST /v1/audio/speech`. Alias выбирает локальный бэкенд, в апстрим уходит `upstream_name`. Распознавание — multipart до 8 МиБ, синтез стримит байты ответа (pcm, wav, mp3). Hub эти пути не проксирует. Имена вроде `gigaam` / `whisper` и `tts` не попадают в чат. [docs/ru/api.md](docs/ru/api.md)
- У alias в **Моделях** можно указать распознавание (`transcribe`) или синтез (`speech`). То же ставит каталог OpenAI по `mode` или `supported_generation`.

## 0.0.17 — 2026-12-02

- Запасная модель alias теперь включается на любой 4xx или 5xx апстрима, включая 429 дневной квоты бесплатных моделей OpenRouter. Цепочка по-прежнему не длиннее 4 шагов.

## 0.0.16 — 2026-11-03

- Новый каталог данных больше не добавляет LAN-бэкенды `mac-82` и `mac-80`. Серверы задаются в **Статусе**. `-seed local` по-прежнему добавляет Ollama на `http://127.0.0.1:11434`. Существующая база не меняется.
- **Метрики** (`GET /metrics`): тот же MCP-токен, что у `/mcp`. Добавлены HTTP, пробники и нагрузка бэкендов, глубина и пределы очередей, RPM ключей, hub, guardrail, A2A и биллинг. Токены и USD — счётчики SQLite (`mikrollm_usage_*`), рестарт их не обнуляет. Окна UTC — `mikrollm_billing_*` (`hour`, `day`, `all`). Импорт в Grafana: [docs/grafana/mikrollm.json](docs/grafana/mikrollm.json). [docs/ru/metrics.md](docs/ru/metrics.md)
- Документация hub: процесс слушает `127.0.0.1:4090`, снаружи только HTTPS. Порт 4090 не открывать. [docs/ru/hub.md](docs/ru/hub.md)
- Задание hub `decision` на узле выполняется как `POST /v1/systemone`. Классификатор auto ходит так в nimble. Вызов клиентом через hub-alias по-прежнему 400. [docs/ru/api.md](docs/ru/api.md)
- Вкладка **Модели**: alias — одна строка. Имя, провайдер, серверы, контекст, запасная модель, кэш, балансировка, hub и параметры генерации открываются в окне. Действия с моделью каталога — тоже в окне.
- Прокси A2A стримит `text/event-stream`. `message/stream` и `Accept: text/event-stream` уходят клиенту по мере событий агента. JSON-ответ по-прежнему собирается целиком. [docs/ru/a2a.md](docs/ru/a2a.md)
- То же для прокси MCP, чата со `stream: true`, hub-чата если relay сам отдал поток, и Grok. Эмбеддинги, решения, картинки и Codex остаются одним телом: ответ переписывается или переводится. [docs/ru/mcp.md](docs/ru/mcp.md)
- Вкладка **Агенты** стала коротким списком. Переключатель RU/EN в шапке меняет меню и эту вкладку.
- Swagger показывает `POST /v1/embeddings`, `POST /api/embed` и `POST /v1/systemone`. [docs/ru/api.md](docs/ru/api.md)
- Агенты A2A регистрируются по приглашению в группу, публикуют профиль и навыки и видят только участников своих групп. `confirm: true` держит реплику, пока её не подтвердит администратор. Hub по-прежнему хранит только имена. [docs/ru/a2a.md](docs/ru/a2a.md)
- URL агента необязателен. `GET /a2a/connect` получает тот же JSON-RPC, который иначе ушёл бы на этот URL, в том числе вызов `/a2a/u/{name}`. [docs/ru/a2a.md](docs/ru/a2a.md)

## 0.0.15 — 2026-10-11

- **Метрики** (`/metrics`): Prometheus-метрики без зависимости в вашем процессе. `GET /metrics` отдаёт тот же MCP-ткен, что и `/mcp` (иначе 401), фоновый коллектор обновляет гаджеты каждые 10 с. `mikrollm_up`, `mikrollm_connections_total`, `mikrollm_requests_total` (модель/бэкенд/путь/статус), `mikrollm_request_duration_seconds` (histogram), `mikrollm_model_up`, `mikrollm_backend_up`, `mikrollm_loaded_models` и гаджеты очереди `mikrollm_queue_waiting_jobs`, `mikrollm_queue_waiting_bytes`, `mikrollm_queue_step_usage`. [docs/ru/metrics.md](docs/ru/metrics.md)

## 0.0.14 — 2026-10-06

- `POST /v1/systemone` проксирует decision-модели Jev (`jev`, `jev-latest`, `nimble`, `tev1`). Чат для таких alias отвечает 400. Через hub решения не ходят. [docs/ru/api.md](docs/ru/api.md)
- `POST /v1/embeddings` и `POST /api/embed` проксируют модели эмбеддингов, в том числе `laya` / `s1gnature/laya`. Чат для таких alias отвечает 400. [docs/ru/api.md](docs/ru/api.md)
- Инструкция Compose для образа с Docker Hub и vLLM Qwen3.6: [docs/ru/install-compose.md](docs/ru/install-compose.md).
- Вкладка **MCP** проксирует серверы на `/mcp/u/{name}`. Галочка **Доступ к MCP** на карточке hub и **В сеть** на вкладке публикуют только имя. Соседи ходят на `/mcp/u/{node}/{name}`. [docs/ru/mcp.md](docs/ru/mcp.md)
- Вкладка **Агенты** проксирует A2A JSON-RPC на `/a2a/u/{name}` и переписывает `url` карточки на этот шлюз. **Доступ к агентам** — отдельная галочка. Hub хранит только имя, в его интерфейсе видно MCP и агентов. [docs/ru/a2a.md](docs/ru/a2a.md)

## 0.0.13 — 2026-09-30

- У картинок и видео без карточки параметров провайдера в `GET /v1/models` и в анонсе hub есть запасной список (`prompt`, `size` или `seconds`, `seed`, `input_image`). Поле `source` равно `fallback`: провайдер может проигнорировать значение. У чат-алиасов списка нет.
- `docker-compose.yml` поднимает шлюз рядом с vLLM и Qwen3.6. Скопируйте `.env.example` в `.env`, задайте `ADMIN_PASSWORD` и выполните `docker compose up`.

## 0.0.12 — 2026-09-28

- Картинка в очереди опрашивается так же, как видео: `GET /v1/images/{id}` не тратит RPM, а через hub идёт в слот чата.

## 0.0.11 — 2026-09-28

- Бэкенд Codex: вставьте `~/.codex/auth.json` после `codex login` и отдайте alias в hub. Токен ChatGPT остаётся на узле, где вошли. [docs/providers.md](docs/providers.md#codex)
- Бэкенд Grok: вставьте `~/.grok/auth.json` после `grok login` и отдайте alias так же. Каталог — список моделей CLI-прокси. Запросы несут `x-grok-client-version`. [docs/providers.md](docs/providers.md#grok)
- Выход из сети hub убирает модели других узлов из локального списка и из чата. Id узла сохраняется.

## 0.0.10 — 2026-09-25

- Шлюз забывает id узла хаба только если ответ содержит `bad token`. Сбой базы хаба — это `503`, регистрация сохраняется и повторный `POST /v1/register` не уходит.

## 0.0.9 — 2026-09-25

- Hub-alias **`auto`** может идти в пул чат-моделей. Хаб выбирает быструю / среднюю / сильную по тексту запроса; заголовок `X-MikroLLM-Routed-Model` называет узел и alias, которые ответили. Картинки и видео остаются на своих alias. [docs/ru/hub.md](docs/ru/hub.md)

- Загрузка Ollama в RAM фиксирует контекст alias: «в RAM» шлёт `options.num_ctx` = максимальный `num_ctx` из профилей «Параметры» на эту модель (fallback — Контекст alias). Дефолт Ollama — 4096, а num_ctx в запросе перегружает веса — задайте контекст в Параметрах и перегрузите. MCP `host_action` load принимает явный `num_ctx`.

- **Профиль параметров у alias**: дефолты генерации (`think` true/false/low/medium/high/max, `temperature`, `num_predict`, `num_ctx`, `top_p`, `seed`, `x_*`) хранятся на алиасе и подставляются в каждый проксируемый чат-запрос — колонка «Параметры» на Models и `params` в MCP `save_model`. Поля клиента важнее; `lock` форсит значение профиля. Перевод по провайдеру: Ollama `/v1` → `reasoning_effort`/`max_tokens`, нейтивный `/api/chat` → `options.*` + `think` (только там работает `num_ctx`), OpenRouter → `reasoning`, vLLM / LM Studio → `chat_template_kwargs`. Панель playground показывает профиль как дефолты.

## 0.0.8 — 2026-09-21

- **Инструменты работают через hub-алиасы**: релейный ответ чата теперь сохраняет `tool_calls`, `finish_reason`, `id`, `model` и `usage` (раньше выживали только `content`/`reasoning`, поэтому агенты видели пустые ответы). Стриминг-клиенты получают корректные SSE-чанки с `finish_reason`. Не-чат релей по-прежнему отдаётся как есть.
- Админский чат: очередь — выезжающая панель сверху (стрелка). Видео/картинки остаются на своей вкладке после переключения.
- «Генерация» в чате — промпты текущей сессии, не шаги шлюза. GET статуса/файла видео не тратит RPM ключа.

## 0.0.7 — 2026-09-21

- Таймаут ожидания очереди больше не отменяет уже идущую генерацию (`context deadline exceeded` на длинном чате/видео).
- Слоты узла hub: чат / изображения / видео (по умолчанию 4 / 2 / 1) на Статусе; лишние запросы ждут в очереди сети.
- Вкладки в админском чате; в живой очереди видно, какой запрос сейчас генерируется.
- **Swagger UI** (светлая тема) на `/docs` и `/admin/docs`. Спека: `GET /openapi.json`. Authorize ключом `sk-`, чтобы дергать chat / images / videos.

## 0.0.6 — 2026-09-21

- В режиме участника hub появляется alias **`auto`**: берёт узел и модель из настроек оператора (`defaults` в каталоге). [docs/ru/hub.md](docs/ru/hub.md)
- **iOS, первый шаг:** пакет `mobile` (`Start`/`Stop`) + оболочка SwiftUI/WKWebView (`ios/`). `make ios` собирает gomobile xcframework. Локальной модели ещё нет. [docs/ru/install-ios.md](docs/ru/install-ios.md)
- Админку можно **поставить как приложение Chrome** (PWA): манифест, иконки, service worker, кнопка **В приложение**. Нужен HTTPS или localhost.
- **KeeneticOS:** установка через Entware (без Docker). `scripts/install-keenetic.sh` + `make build-keenetic` (`linux/arm64`: Peak / Ultra KN-1811 / Giga KN-1012 / Hopper KN-3811). MIPS ждёт SQLite. [docs/ru/install-keenetic.md](docs/ru/install-keenetic.md)
- **Расписание шаринга** на Статусе (каждый день или выбранные дни + окно + пояс). В каталоге hub видно окно и «не сейчас»; вне окна relay 503. **Рейтинг** — минуты в сети; фильтры **топ 10 / топ 100**.

## 0.0.5 — 2026-09-20

- Зашитый адрес hub — `https://hub.mikrollm.ru` (`MIKROLLM_HUB_URL` по-прежнему переопределяет). Инструкция: [docs/ru/hub.md](docs/ru/hub.md).
- Чат админки: справа панель **параметры модели** (`GET /admin/model-params`). У OpenComfy видны обязательные поля (например `input_image`); без референса запрос не отправляется. Фото уходят как `input_image` / `input_images` и `input_references`.
- Playground: выбор video-only модели (Hailuo и т.п.) переключает тип на **Видео**, чтобы чат не ловил ответ OpenComfy `video models use POST /v1/videos`. Chat на video-only alias — 400 с этой подсказкой.
- Playground: в режиме **изображение** / **видео** можно прикрепить несколько фото-референсов (`+ фото`, вставка, drag-and-drop). Уходят как `input_references` (JPEG, до 6, с уменьшением). Тело media-relay в hub — до 8 МиБ.
- **Картинки OpenRouter:** `POST /v1/images/generations` идёт в OpenRouter `POST /images`, не в chat с `modalities: ["image","text"]`. Image-only модели (Flux, Seedream, …) больше не отвечают 404 «No endpoints found that support the requested output modalities». Правки кадра — `input_references`.
- **Hub и медиа:** image/video alias анонсируются и релеятся (`POST /v1/relay/{node}/images` и `/videos`, плюс статус/файл). Бинарь клипа — `b64` (лимит 6 МиБ). Chat на video-only alias по-прежнему 400. [docs/ru/hub.md](docs/ru/hub.md)
- **Картинки OpenComfy в чате админки:** `POST /v1/images/generations` скачивает same-host `data[].url` (файлы OpenComfy `/v1/files/…`) и отдаёт `b64_json`. CSP playground — `img-src 'self' data: blob:`, браузер не грузит `http://gpu:8788/…`. Чужие хосты не запрашиваются.
- Одна команда на компьютер: `curl -fsSL https://raw.githubusercontent.com/javded-itres/mikrollm/main/scripts/install.sh | sh` ставит Ollama (если нужно) и MikroLLM на Linux/macOS, поднимает сервис и с `-seed local` подключает локальные модели Ollama. [docs/ru/install-desktop.md](docs/ru/install-desktop.md)

- Бэкенд **OpenComfy**: локальный шлюз ComfyUI для картинок и видео (`:8788`). Статус → Добавить сервер → OpenComfy, URL без `/v1`, ключ `sk-…`. Каталог `/v1/models` + image/video models; `POST /v1/images/generations` и `POST /v1/videos` как у OpenAI (не chat+modalities OpenRouter). [docs/ru/providers.md](docs/ru/providers.md#opencomfy)
- **Сеть hub** (не P2P): на Статусе **Участник hub сети** — шлюз сам регистрируется на зашитом `https://hub.mikrollm.ru` (или `MIKROLLM_HUB_URL`). Помеченные alias анонсируются; хаб ходит long-poll и релеить chat. В этом репозитории только клиент (`internal/hubclient`). **Сервис** хаба — [`mikrollm_hub`](https://github.com/javded-itres/mikrollm_hub). [docs/ru/hub.md](docs/ru/hub.md)

## 0.0.4 — 2026-09-19

- Документация на двух языках; **по умолчанию английский** (`README.md`, `docs/`, GitHub Releases). Русский: `README.ru.md`, `docs/ru/`. [docs/ru/releasing.md](docs/ru/releasing.md)
- Вкладка **Биллинг**: сумма `$` за час / день / неделю / месяц / год, столбцы без лишних кнопок. История в `billing_hour`, не обрезается вместе с логом.
- Prompt cache OpenRouter: `system_prompt` не сплющивает multipart/`cache_control`; `X-Session-Id` на OpenRouter; default `auto` ставит top-level `cache_control` только на Claude (первый ход 1.25× write — выключатель на **Модели**). Логи/дашборд/MCP: `cached_tokens`, оценка $, `usage.cost` отдельно. [docs/providers.md](docs/ru/providers.md#prompt-cache)
- HTTPS в том же процессе: `-tls-cert`/`-tls-key` (PEM перечитывается без рестарта) или `-tls-auto` (self-signed в `<data>/tls`). Let's Encrypt: `-acme-hosts` (HTTP-01 на `:80`, автопродление). [docs/tls.md](docs/ru/tls.md)
- Провайдеры можно выключить без удаления: кнопка на **Статус**, MCP `upsert_provider` с `enabled`. Health и маршруты пропускают выключенный бэкенд; `enabled`/`weight` без поля не сбрасываются.
- Вкладка **Безопасность**: системный промпт, стоп-слова, PII, prompt injection (эвристика как LiteLLM), категории, regex. Фильтр вешается на alias, очередь и/или upstream; один id применяется один раз. [docs/security.md](docs/ru/security.md)
- NSFW / 18+ как плагины категорий (LiteLLM `content_filter`): `nsfw`, `adult`, отдельно `csam`. Тип политики `nsfw` включает оба сразу; MCP `list_plugins`.
- Медиа: `POST /v1/images/generations` и `POST /v1/videos` как у LiteLLM/OpenAI. OpenRouter-картинки идут через chat + `modalities`. В каталоге и playground модели с image/video помечены; в чате можно выбрать тип контента или эндпоинт.
- Playground: история генерации, правки к исходному запросу (тред + прошлый кадр для OpenRouter).
- Принудительное обновление каталога провайдера (кнопка на карточке и «Обновить каталоги»). OpenRouter тянет chat+image+video (`/videos/models`). Список моделей: пагинация 10 / 20 / 50 / 100 / все.
- Цены image/video из OpenRouter: `image_output` / `image_token` и `pricing_skus` (за кадр, за 1M img, за секунду ролика), не только prompt/completion за токены.

## 0.0.3 — 2026-09-08

Очереди запросов, MCP для агента, цены Ollama Cloud, фильтры лога, ужесточение админки.

- **Очереди**: шаги (локальные → облако), слоты, ожидание на диске (SQLite WAL, без Kafka/Redis), sticky HTTP — ответ всегда в то же соединение. Overflow-порог, лимиты `MIKROLLM_QUEUE_MAX_BYTES` / `MIKROLLM_QUEUE_MAX_JOBS` / `MIKROLLM_QUEUE_MAX_WAIT`. Вкладка `/admin/queues` и живая лента на дашборде
- Клиент может слать в `model` alias очереди, её **имя**, `имя-alias` или `имя/alias` (например `coder`, `itres`, `itres-coder`). Дополнительные alias вешаются на ту же очередь. В апстрим уходит настоящее имя модели, не клиентский alias
- **MCP** в том же процессе: `POST /mcp` (Streamable HTTP, JSON-RPC). Агент настраивает провайдеры, модели, очереди и ключи, читает логи и статус. Токен `mcp-…` (или пароль админки). [docs/mcp.md](docs/ru/mcp.md)
- Ollama Cloud: цены $/1M (вход/выход) с [ollama.com/pricing](https://ollama.com/pricing) и страниц `/library/<модель>` в каталоге, ключах и чате, как у OpenRouter
- Лог: поиск, фильтры 2xx/4xx/5xx, модель, бэкенд, ключ, задержка; до 500 строк
- Ключи: список моделей с именами и прокруткой, не плотная сетка без подписей
- Безопасность: CSRF, лимит логина по IP (без порта), cookie только на `/admin`, ключ не в URL, URL бэкенда только http(s), прокси не копирует Set-Cookie/CORS/Location, CSP/nosniff, без следования 3xx на апстрим, смена пароля крутит session secret
- Логотип в шапке, на логине и как favicon

## 0.0.2 — 2026-09-08

Бэкенды vLLM, LM Studio, OpenRouter и Ollama Cloud; админка, ключи, каталог и запасные модели.

- Бэкенды **vLLM** и **LM Studio** рядом с Ollama (тип + необязательный Bearer). vLLM поднимает модель через `vllm serve`; LM Studio — download / load / unload по REST v1. Инструкции: [docs/providers.md](docs/ru/providers.md)
- **OpenRouter** и **Ollama Cloud** напрямую по HTTPS, без своего GPU-сервера. Образ RouterOS с корневыми CA
- OpenRouter: health через `GET /key` (каталог кэшируется), разбор тела 403; ключ сохраняется без лишнего `Bearer`
- 403 с IP РФ: контейнер `192.168.254.5` нужно вести через тот же VPN, что LAN — [docs/install-mikrotik.md](docs/ru/install-mikrotik.md#openrouter-403)
- Ключи: полный список alias и моделей при создании, правка allowlist после выпуска
- Контекст модели (`max_input_tokens`) в админке и в `GET /v1/models`, `GET /v1/model/info`
- Каталог и ключи: фильтр по провайдеру и цене, имя провайдера и $/1M (вход/выход)
- Alias: запасная модель при 402 / конце кредитов или подписки (`X-MikroLLM-Fallback`)
- `/api/chat` на не-Ollama бэкенд переписывается в OpenAI chat completions
- Админка: список серверов, чат с прокруткой и закреплением ввода, баннер pull скрывается через 5 с

## 0.0.1 — 2026-09-07

Первый публичный релиз.

- OpenAI `/v1/chat/completions` и Ollama `/api/chat` / `/api/tags`
- Несколько бэкендов Ollama, health-check, LB
- Виртуальные ключи, RPM, allowlist
- Админка: модели, RAM, pull с прогрессом, ключи, playground-чат, лог
- Образ scratch linux/arm64 для RouterOS 7
- SQLite без CGO
