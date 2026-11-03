# MikroLLM documentation

**English** · [Русский](ru/README.md)

English is the default. Russian copies live in [ru/](ru/README.md). GitHub Releases are English ([releasing.md](releasing.md)).

| Doc | About |
|---|---|
| [install-desktop.md](install-desktop.md) | One-liner: Ollama + MikroLLM on Linux/macOS |
| [install-local.md](install-local.md) | Run from source, flags, data dir |
| [install-docker.md](install-docker.md) | Docker and systemd on a server |
| [install-compose.md](install-compose.md) | Compose: `javded/mikrollm` plus vLLM Qwen3.6 |
| [install-mikrotik.md](install-mikrotik.md) | RouterOS 7 container, veth, dst-nat, USB |
| [install-keenetic.md](install-keenetic.md) | KeeneticOS Entware (USB, no Docker) |
| [install-ios.md](install-ios.md) | iOS first slice: gomobile + WKWebView |
| [tls.md](tls.md) | HTTPS: your PEM or in-process self-signed |
| [admin.md](admin.md) | Admin: servers, queues, models, RAM, keys, chat, log, billing |
| [security.md](security.md) | Filters, system prompt, prompt injection |
| [providers.md](providers.md) | Ollama, Ollama Cloud, OpenRouter, vLLM, LM Studio; prompt cache |
| [api.md](api.md) | OpenAI / Ollama API, chat / images / videos, keys; live Swagger at `/docs` |
| [mcp.md](mcp.md) | MCP: agent configures models, queues, keys, logs |
| [a2a.md](a2a.md) | A2A agents: groups, transcript, proxy, hub name |
| [metrics.md](metrics.md) | Prometheus metrics and the Grafana board [grafana/mikrollm.json](grafana/mikrollm.json) |
| [architecture.md](architecture.md) | Packages, ports, dependency injection |
| [hub.md](hub.md) | Hub client: join the cloud catalog (service is a separate repo) |
| [load-test.md](load-test.md) | Field RPS: gateway overhead, local 35B, cloud 32k–128k, MikroTik RAM |
| [releasing.md](releasing.md) | English GitHub Releases from this changelog |

Design notes (also bilingual): [design-prompt-cache.md](design-prompt-cache.md), [design-request-cache.md](design-request-cache.md).

Overview: [root README](../README.md).
