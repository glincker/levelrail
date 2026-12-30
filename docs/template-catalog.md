---
title: "Template catalog"
description: Every service in Levelrail's one-click template catalog, grouped by category, generated straight from the Go source
"og:url": "https://docs.levelrail.com/template-catalog"
---

Every entry in `internal/catalog.Templates` as of this build, grouped by category. This page exists so you can browse the full breadth of what's deployable in one click without opening the dashboard.

<img src="/assets/screenshots/new-app-template-light.png" alt="New app page with the Template source selected and popular templates" className="block dark:hidden" /><img src="/assets/screenshots/new-app-template.png" alt="New app page with the Template source selected and popular templates" className="hidden dark:block" />

<img src="/assets/screenshots/templates-catalog-light.png" alt="Levelrail service templates page: search box, category list with counts, and Deploy now cards" className="block dark:hidden" />
<img src="/assets/screenshots/templates-catalog.png" alt="Levelrail service templates page: search box, category list with counts, and Deploy now cards" className="hidden dark:block" />

This is a browsing list, not a how-to. For the API/CLI/UI mechanics (how a template deploys, the `$SERVICE_PASSWORD_*` magic variables, custom templates), see [Templates and registry](/templates-and-registry). The `Starter Kits` category gets its own deep-dive page, [Starter kit templates](/templates), covering the multi-service wiring patterns those seven demonstrate; this page lists them too, for completeness, but doesn't repeat that detail.

## How to read this

- **Template** links to the project's own documentation (`DocumentationURL` in the source), when the catalog entry has one.
- **ID** is what you pass to `levelrail-cli templates get <id>` / `templates deploy <id>`, and what `GET /api/v1/service-templates/{id}` expects.
- **Notes** only flags something that changes how you'd deploy it. Today the only note in use is "Requires GPU": those entries ship CPU-safe Compose bodies that run, but aren't practical without an NVIDIA GPU passed through (the Compose layer reads GPU device reservations, `deploy.resources.reservations.devices`; see [Templates and registry](/templates-and-registry#how-templates-are-defined)).
- This page has no popularity counts, deployment counts, or ratings. None of that is tracked anywhere in this codebase, so there's nothing honest to show.
- Logos for many of these are already visible in the dashboard's own template picker (**Apps → New app → Browse templates**); the table below stays text-only to keep it simple and to keep the table generator (below) the only thing that can go stale, not an icon mapping too.

## Writing a template description

Set the optional `Description` field on a Go template (manifest templates reuse `description` from `template.yaml`) for operator setup notes that do not fit a one-line slogan: public bind per published port, firewall ports, where to read generated keys, required env vars, licence. Keep it to 3 to 6 plain-text lines, separated by `\n`; it is shown as text on the template page, in the deploy dialog and in `levelrail-cli templates get`, and as `description` in `GET /api/v1/service-templates/{id}`. A test fails any Go template whose Compose needs operator-supplied env (an empty or missing default) and has no description.

{/* BEGIN GENERATED CATALOG TABLE */}

Generated from `internal/catalog.Templates` plus registry-only templates (766 entries as of this build). Run `go run ./scripts/gen-template-catalog-docs` after changing a `templates_*.go` file to refresh this section.

| Category | Templates |
| --- | --- |
| [AI](#ai) | 56 |
| [Analytics](#analytics) | 16 |
| [Applications](#applications) | 59 |
| [Automation](#automation) | 15 |
| [Communication](#communication) | 37 |
| [Dashboard](#dashboard) | 9 |
| [Database Tools](#database-tools) | 52 |
| [Developer Tools](#developer-tools) | 110 |
| [Finance](#finance) | 18 |
| [Games](#games) | 5 |
| [Infrastructure](#infrastructure) | 40 |
| [IoT](#iot) | 5 |
| [Media](#media) | 71 |
| [Monitoring](#monitoring) | 58 |
| [Productivity](#productivity) | 112 |
| [Security](#security) | 33 |
| [Starter Kits](#starter-kits) | 7 |
| [Storage](#storage) | 33 |
| [Backups](#backups) | 3 |
| [Database](#database) | 1 |
| [Databases](#databases) | 12 |
| [Mail](#mail) | 3 |
| [Networking](#networking) | 10 |
| [Social](#social) | 1 |

## AI

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Agent Zero](https://github.com/agent0ai/agent-zero/tree/main/docs) | A general purpose AI agent with a web interface that writes and runs code inside its own container. Bring your own model provider key. | `agent-zero` |  |  |
| [Agentgateway](https://agentgateway.dev/docs/) | Proxy built for agent traffic that routes MCP, A2A and LLM requests. The install form carries config.yaml as an editable file, so it starts with a listener that answers on port 3000. | `agentgateway` |  |  |
| [AnythingLLM](https://docs.anythingllm.com) | A private chat workspace over your documents, with built-in RAG and support for local or hosted models. | `anythingllm` |  |  |
| [Argilla](https://docs.argilla.io/) | A collaboration tool for labelling and curating datasets for language model work. | `argilla` |  |  |
| [Bifrost](https://docs.getbifrost.ai/) | Fast open source LLM gateway that routes requests to many providers behind one OpenAI compatible API, with a web UI for keys and routing rules. | `bifrost` |  |  |
| [Big-AGI](https://github.com/enricoros/big-AGI) | A multi-model chat workspace with personas, side by side answers and voice, using your own API keys. MIT licensed. Keys stay in your browser unless you set them on the server. | `big-agi` |  |  |
| [bolt.diy](https://stackblitz-labs.github.io/bolt.diy/) | A browser app that builds and runs full-stack web projects from a prompt, using the language model provider you choose. The app needs a provider API key before it can generate code; add one from its settings page after the first visit. | `bolt-diy` |  |  |
| [ComfyUI](https://docs.comfy.org) | A node-graph editor for building and running Stable Diffusion and other image generation pipelines. | `comfyui` |  | Requires GPU |
| [Crawl4AI](https://docs.crawl4ai.com/core/docker-deployment/) | An open source web crawler API that turns pages into clean Markdown and structured data for LLM pipelines, with a built-in playground and MCP endpoint. API calls need the generated token as a Bearer header. | `crawl4ai` |  |  |
| [Docling Serve](https://github.com/docling-project/docling-serve) | An API server that converts PDFs, Office files and images into Markdown, JSON or text for RAG pipelines, using the Docling library on CPU. MIT licensed. The image is about 5 GB, the interactive UI is at /ui and the API docs at /docs. There is no login, so keep it private or behind an auth proxy. | `docling-serve` |  |  |
| [Flowise](https://docs.flowiseai.com) | Drag-and-drop builder for LLM chatbots, agents, and RAG flows, with an API for each flow. | `flowise` |  |  |
| [Flowise (Postgres + Qdrant)](https://docs.flowiseai.com) | Flowise with a Postgres record manager, a Redis cache, and a Qdrant vector store, for production RAG flows. | `flowise-postgres` |  |  |
| [Hermes Agent](https://github.com/NousResearch/hermes-agent) | A self-hosted AI agent from Nous Research that runs a gateway for chat platforms and an OpenAI compatible API server. The API port is not reachable from the network, it binds only to a random loopback port that the Levelrail proxy uses, and every request needs the generated API key. The memory figure is an advisory, not a measurement, and the container is capped at 4 GiB. Add the provider key as a Levelrail secret. | `hermes-agent` |  |  |
| [Hollama](https://github.com/fmaclen/hollama) | A minimal web chat client for Ollama and OpenAI compatible servers. MIT licensed. Add the address of your model server in settings. | `hollama` |  |  |
| [Jupyter GPU Notebook](https://github.com/iot-salzburg/gpu-jupyter) | JupyterLab with a CUDA-ready data science stack for training and experimenting with models. | `jupyter-gpu` |  | Requires GPU |
| [Kokoro TTS](https://github.com/remsky/Kokoro-FastAPI) | A CPU text-to-speech server with an OpenAI-compatible /v1/audio/speech API, built on the Kokoro model. Apache-2.0 licensed. The image is about 3 GB and there is no login, so keep it on a private network or behind an auth proxy. | `kokoro-fastapi` |  |  |
| [Label Studio](https://labelstud.io/guide) | A flexible data labeling tool for text, images, audio, and video, with export to common ML formats. | `label-studio` |  |  |
| [Langflow](https://docs.langflow.org) | A visual low-code tool for building and deploying multi-agent and RAG workflows in Python. | `langflow` |  |  |
| [Langfuse](https://langfuse.com/self-hosting) | Trace, evaluate, and debug LLM applications with prompt management and cost analytics. | `langfuse` |  |  |
| [LibreChat](https://www.librechat.ai/docs) | A self-hosted ChatGPT-style interface for many model providers, with agents, search, and multi-user login. | `librechat` |  |  |
| [LightRAG](https://github.com/HKUDS/LightRAG/blob/main/lightrag/api/README.md) | Graph based retrieval augmented generation server with a web UI and API. Runs on local file storage; point it at a model provider with the LLM and embedding settings. | `lightrag` |  |  |
| [LiteLLM Proxy](https://docs.litellm.ai/docs/simple_proxy) | One OpenAI-format gateway in front of 100+ model providers, with keys, budgets, and spend tracking. | `litellm` |  |  |
| [llama.cpp Server](https://github.com/ggml-org/llama.cpp/tree/master/tools/server) | The llama.cpp HTTP server: run quantized GGUF models on plain CPUs with an OpenAI-compatible API. | `llama-cpp` |  |  |
| [Lobe Chat](https://lobehub.com/docs/self-hosting/start) | A modern, open-source AI chat framework supporting many model providers. | `lobe-chat` |  |  |
| [LocalAI](https://localai.io) | A drop-in OpenAI-compatible API that runs language, image, and speech models on your own hardware. | `localai` |  |  |
| [MetaMCP](https://docs.metamcp.com) | An MCP aggregator and gateway that groups many MCP servers behind one endpoint with auth, namespaces and middleware. | `metamcp` |  |  |
| [MindsDB](https://github.com/mindsdb/mindsdb) | A query layer that connects data sources and AI models so you can ask questions in SQL. MIT licensed. Includes the web editor and the HTTP API. | `mindsdb` |  |  |
| [MLflow](https://mlflow.org/docs/latest) | Track experiments, compare runs, and manage models with a self-hosted MLflow tracking server. | `mlflow` |  |  |
| [n8n AI Starter Kit](https://docs.n8n.io/advanced-ai) | n8n wired to a local Ollama model and a Qdrant vector store, ready for private AI workflows. | `n8n-ai-starter` |  |  |
| [n8n MCP](https://github.com/czlonkowski/n8n-mcp) | A Model Context Protocol server that gives AI assistants searchable n8n node documentation. MIT licensed. The bearer token is generated for you. | `n8n-mcp` |  |  |
| [New API](https://docs.newapi.pro/en/getting-started/) | An LLM gateway and AI asset management system that unifies many model providers. | `new-api` |  |  |
| [Ollama](https://github.com/ollama/ollama) | A local LLM runtime with an HTTP API. Pull any model yourself once it's running. | `ollama` |  |  |
| [Ollama + Open WebUI](https://docs.openwebui.com/) | A local LLM runtime paired with a ChatGPT-style web interface, for running open models on your own hardware. | `ollama-open-webui` |  |  |
| [Ollama: DeepSeek-R1 7B](https://ollama.com/library/deepseek-r1) | DeepSeek's R1 distilled 7B reasoning model, served locally through Ollama's HTTP API. | `ollama-deepseek` |  |  |
| [Ollama: Llama 3 8B](https://ollama.com/library/llama3) | Meta's Llama 3 8B model, served locally through Ollama's HTTP API. | `ollama-llama3` |  |  |
| [Ollama: Mistral 7B](https://ollama.com/library/mistral) | Mistral's 7B instruct model, served locally through Ollama's HTTP API. | `ollama-mistral` |  |  |
| [Ollama: Phi-3 Mini](https://ollama.com/library/phi3) | Microsoft's Phi-3 Mini (3.8B), the smallest model in this catalog, good for constrained nodes. | `ollama-phi` |  |  |
| [Ollama: Qwen 2.5 7B](https://ollama.com/library/qwen2.5) | Alibaba's Qwen 2.5 7B model, served locally through Ollama's HTTP API. | `ollama-qwen` |  |  |
| [Open Notebook](https://github.com/lfnovo/open-notebook/blob/main/docs/1-INSTALLATION/docker-compose.md) | An open source, self-hosted alternative to NotebookLM for researching with your own sources, with podcasts and chat. Add model provider keys in the app after install. | `open-notebook` |  |  |
| [Open WebUI](https://docs.openwebui.com) | A self-hosted chat interface for running local large language models through Ollama. | `open-webui` |  |  |
| [OpenClaw](https://docs.openclaw.ai/install) | A self-hosted personal AI agent gateway that connects chat apps and tools to the model provider you choose. The gateway port is not reachable from the network, it binds only to a random loopback port that the Levelrail proxy uses, so it is reachable only through the Levelrail address or the private network. Recommended container limit is 2 GiB. Measured use is 0.9 to 1.3 GiB, so a Levelrail VM needs at least 4096 MiB. The gateway trusts the ingress proxy through gateway.trustedProxies, written once to openclaw.json in the data volume. | `openclaw` |  |  |
| [OpenHands](https://docs.openhands.dev/) | The OpenHands agent canvas, a web workspace for running AI software agents on your own server, with an editor and browser tool in one container. MIT licensed. Bring your own model provider key, set in the app after sign in. | `openhands` |  |  |
| [Paperless-AI](https://github.com/clusterzx/paperless-ai) | Adds automatic tagging, titles and document chat to a Paperless-ngx server using your choice of AI provider. MIT licensed. A setup wizard collects the Paperless address and token. | `paperless-ai` |  |  |
| [Perplexica](https://github.com/ItzCrazyKns/Perplexica) | An AI answer engine that searches the web and cites sources, with its own SearXNG bundled. | `perplexica` |  |  |
| [Portkey AI Gateway](https://portkey.ai/docs/product/ai-gateway) | A fast gateway that routes one OpenAI-style API to over 200 model providers with retries and fallbacks. | `portkey-gateway` |  |  |
| [Promptfoo](https://www.promptfoo.dev/docs/) | Test and compare prompts, models and agents with a local web UI for browsing evaluation results. Runs the viewer with results stored on a volume. | `promptfoo` |  |  |
| [SillyTavern](https://github.com/SillyTavern/SillyTavern) | A local chat front end for language models with characters, lorem books and extensions, bringing your own model API. AGPL-3.0 licensed. Sign in with the admin user and the generated password. | `sillytavern` |  |  |
| [Speaches](https://speaches.ai) | An OpenAI-compatible speech server: Whisper transcription and text-to-speech behind one API. | `speaches` |  |  |
| [Stable Diffusion WebUI](https://github.com/AUTOMATIC1111/stable-diffusion-webui/wiki) | A browser interface for generating and editing images with Stable Diffusion checkpoints. | `stable-diffusion-webui` |  | Requires GPU |
| [Text Embeddings Inference](https://huggingface.co/docs/text-embeddings-inference) | A lean server that turns text into embeddings with popular open models, on CPU with no extra setup. | `text-embeddings-inference` |  |  |
| [Text Generation Inference](https://huggingface.co/docs/text-generation-inference) | Hugging Face's production inference server for transformer language models, with continuous batching and streaming. | `text-generation-inference` |  | Requires GPU |
| [Unstructured](https://github.com/Unstructured-IO/unstructured-api) | An API that turns PDFs, Word files, and other documents into clean data for RAG pipelines. | `unstructured` |  |  |
| [Vane](https://github.com/ItzCrazyKns/Vane#readme) | An answer engine that searches the web and replies with cited sources, with SearXNG built in. Add a model provider in the app after install. It has no login, so restrict access before exposing it. | `vane` | search, assistant |  |
| [vLLM](https://docs.vllm.ai) | A fast, high-throughput inference server that exposes an OpenAI-compatible API for open-weight language models. | `vllm` |  | Requires GPU |
| [Wyoming openWakeWord](https://github.com/rhasspy/wyoming-openwakeword#readme) | Local wake word detection over the Wyoming protocol for Home Assistant voice assistants, preloaded with the ok nabu model. | `wyoming-openwakeword` |  |  |
| [Wyoming Piper](https://github.com/rhasspy/wyoming-piper#readme) | Fast local text to speech over the Wyoming protocol, used by Home Assistant voice assistants. Downloads the chosen voice on first start. | `wyoming-piper` |  |  |

## Analytics

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Ackee](https://github.com/electerious/Ackee/blob/master/docs/Get%20started.md) | A self-hosted, privacy-friendly web analytics tool that tracks page views without cookies or personal data. MIT licensed. Runs with a MongoDB service. The admin password is generated for you and shown in the deployment variables. | `ackee` |  |  |
| [Apache Superset](https://superset.apache.org/docs/intro) | A business intelligence platform for exploring data and building dashboards, with its metadata kept in SQLite. | `superset` | bi, dashboards, sql |  |
| [Dagster](https://docs.dagster.io/) | A data orchestrator with a web interface and a scheduler daemon, with run history in Postgres. It starts with an empty project. The web page has no login, so restrict access before exposing it. | `dagster` | data, orchestration, pipelines |  |
| [EmbyStat](https://github.com/mregni/EmbyStat) | Watch statistics and insight dashboards for your Emby or Jellyfin server. | `embystat` |  |  |
| [GoatCounter](https://www.goatcounter.com/help) | A privacy-friendly, open-source web analytics platform that never tracks individual visitors. | `goatcounter` |  |  |
| [Liwan](https://liwan.dev/guides/authentication/) | Lightweight privacy first web analytics with no cookies. One container with an embedded database, so there is no other service to run. | `liwan` |  |  |
| [Matomo](https://matomo.org/faq/how-to-install/install-matomo-with-docker/) | A privacy-friendly, self-hosted alternative to Google Analytics with full data ownership. | `matomo` |  |  |
| [Medama](https://oss.medama.io) | Cookie free website analytics with a small tracker script. One container that stores data in embedded databases. | `medama` |  |  |
| [Metabase](https://www.metabase.com/docs/latest/) | Ask questions of your data and share dashboards, no SQL required. | `metabase` |  |  |
| [Metabase with Postgres](https://www.metabase.com/docs/latest/installation-and-operation/configuring-application-database) | Metabase business intelligence with its own application data kept in a bundled Postgres database instead of the built in file, so dashboards and questions survive upgrades and scale past a single user. Create the admin on first open. | `metabase-postgres` | bi, dashboards, sql |  |
| [Plausible Analytics](https://plausible.io/docs/self-hosting) | Lightweight, privacy-friendly, cookie-free web analytics with no consent banner required. | `plausible` |  |  |
| [Pulse Analytics](https://docs.ciphera.net/pulse/self-hosting) | Cookieless web analytics on your own server. Events go to ClickHouse, page pictures and install checks run in two headless browser runners, and visitor day keys stay in memory only. Pulse needs a public HTTPS address, so set the Public URL before you add a site. | `pulse-analytics` |  |  |
| [Rybbit](https://rybbit.com/docs/self-hosting) | Web and product analytics without cookies, with sessions, funnels and replays, backed by ClickHouse and Postgres. | `rybbit` | web-analytics, privacy, clickhouse |  |
| [Swetrix](https://docs.swetrix.com/selfhosting/how-to) | Web analytics without cookies, with error tracking and performance monitoring, backed by ClickHouse. | `swetrix` | web-analytics, privacy, clickhouse, errors |  |
| [Tianji](https://tianji.dev/docs/intro) | An all-in-one insight hub that combines website analytics, uptime monitoring and server status in one dashboard. | `tianji` |  |  |
| [Umami](https://umami.is/docs) | Simple, privacy-focused website analytics without tracking cookies or ad-tech. | `umami` |  |  |

## Applications

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Budibase](https://docs.budibase.com/docs/docker-compose) | An open-source low-code platform for building internal tools, forms, and admin panels. | `budibase` |  |  |
| [Chromium](https://docs.linuxserver.io/images/docker-chromium) | The Chromium web browser running in a container and shown in your own browser through a web desktop. Use it for a remote browser session or to test sites in a clean profile. The login is protected by a generated password, and the profile is kept in one volume. | `chromium` |  |  |
| [Cleanuparr](https://cleanuparr.github.io/Cleanuparr/) | A companion for Sonarr, Radarr and your download client that removes stalled, failed and malicious downloads and cleans up leftovers. GPL-3.0 licensed. Open the web UI and add your arr apps and download client under Settings. | `cleanuparr` |  |  |
| [Cockpit CMS](https://getcockpit.com/documentation/) | A headless content platform for managing structured content behind a clean API, without a big CMS footprint. | `cockpit-cms` |  |  |
| [degoog](https://github.com/degoog-org/degoog) | A search page that combines results from several engines and can be extended with plugins. The settings page is locked with a generated password. | `degoog` |  |  |
| [Deluge](https://deluge.readthedocs.io/) | A lightweight BitTorrent client with a web interface and plugins. GPL-3.0 licensed. The web UI starts with the default password deluge, so change it on first sign in (Preferences, Interface). Only the web UI is published, so incoming peer connections are limited. | `deluge` |  |  |
| [Domoticz](https://www.domoticz.com/wiki/) | A home automation system with a web UI that links sensors, switches and many device protocols. | `domoticz` |  |  |
| [Drupal](https://www.drupal.org/docs) | A mature, flexible CMS for structured content, multilingual sites, and large editorial teams. | `drupal` |  |  |
| [Endurain](https://docs.endurain.com/getting-started/quick-start/) | A fitness tracker for runs, rides and other activities, with maps, goals and gear, backed by Postgres. | `endurain` | fitness, running, cycling, tracking |  |
| [ESPHome](https://esphome.io/) | A dashboard to build, flash and manage firmware for ESP32 and ESP8266 smart home devices. | `esphome` |  |  |
| [EspoCRM](https://docs.espocrm.com) | An open-source CRM for managing sales, support, and customer relationships end to end. | `espocrm` |  |  |
| [evcc](https://docs.evcc.io/) | A smart charging controller that charges your electric car from solar surplus and cheap tariffs. | `evcc` |  |  |
| [EverShop](https://evershop.io/docs) | A Node.js e-commerce platform with a storefront, an admin panel, a product catalog and checkout, backed by Postgres. Runs the published image with the database in the same stack. | `evershop` |  |  |
| [Ghost](https://ghost.org/docs/) | A fast, modern publishing platform for blogs and newsletters, with built-in memberships. | `ghost` |  |  |
| [GLPI](https://glpi-project.org/documentation/) | An IT asset and service management platform with helpdesk ticketing built in. | `glpi` |  |  |
| [go2rtc](https://github.com/AlexxIT/go2rtc) | A camera streaming hub that turns RTSP, HomeKit and other sources into WebRTC, HLS and MJPEG. | `go2rtc` |  |  |
| [Grav](https://learn.getgrav.org/) | A flat-file CMS that stores pages as Markdown files, so there is no database to run. Edit content in the admin panel or directly on the volume. | `grav` |  |  |
| [Homebridge](https://github.com/homebridge/homebridge/wiki) | A lightweight bridge that exposes smart home devices without native Apple Home support to the Home app, through plugins you manage in a web UI. Apache-2.0 licensed. Discovery over the local network (mDNS) needs host networking, which this template does not use, so the Home app may not find the bridge on its own. | `homebridge` |  |  |
| [HortusFox](https://github.com/danielbrendel/hortusfox-web) | A collaborative plant management app for home gardens and plant collections. | `hortusfox` |  |  |
| [Huginn](https://github.com/huginn/huginn/wiki) | A tool that builds agents which watch the web and act for you, such as tracking a page, filtering a feed or sending an email when something changes. This image bundles its own MySQL, so it is one container. | `huginn` |  |  |
| [InvenTree](https://docs.inventree.org/en/stable/start/docker/) | Inventory management for parts, stock, suppliers and builds, with barcodes and an API, backed by Postgres. | `inventree` | inventory, parts, stock, warehouse |  |
| [Joomla](https://docs.joomla.org) | A long-established CMS with a large extension ecosystem for business sites, portals, and communities. | `joomla` |  |  |
| [Keila](https://www.keila.io/docs) | A newsletter tool for subscriber lists, campaigns and signup forms, with a visual editor and a PostgreSQL backend. The first admin is created from the email and password you set at deploy time, and open sign-up is off. Add your SMTP server details to send mail. | `keila` |  |  |
| [Kiwix](https://kiwix-tools.readthedocs.io/en/latest/kiwix-serve.html) | Serves offline copies of Wikipedia and other sites from ZIM files. Starts with an empty library that you fill by copying ZIM files onto its volume. | `kiwix` |  |  |
| [Kutt](https://docs.kutt.it/) | A modern URL shortener with custom domains, link analytics and an API, backed by Postgres and Redis. | `kutt` |  |  |
| [LinkStack](https://docs.linkstack.org/) | A self hosted link in bio page builder with a web setup wizard and a data volume. Finish the setup on first visit, because the first visitor creates the admin account. | `linkstack` |  |  |
| [Lowcoder](https://docs.lowcoder.cloud) | An open-source low-code platform for building internal apps, dashboards, and workflows with drag-and-drop. | `lowcoder` |  |  |
| [LubeLogger](https://docs.lubelogger.com/) | A self-hosted vehicle maintenance and fuel mileage tracker with reminders and document storage. MIT licensed. On first open, register the first user, which becomes the root account. | `lubelogger` |  |  |
| [Lychee](https://lycheeorg.dev/docs/) | A self-hosted photo management and gallery app with albums, sharing and public links. MIT licensed. Runs on SQLite in one container. On first open, the setup page asks you to create the admin login. | `lychee` |  |  |
| [Maintainerr](https://docs.maintainerr.info/) | Rule-based media library cleanup for Plex and Jellyfin that works with Sonarr, Radarr and Seerr. MIT licensed. On first open, add your media server and arr apps in settings, then build rules. | `maintainerr` |  |  |
| [MediaWiki](https://www.mediawiki.org/wiki/Manual:Contents) | The wiki engine behind Wikipedia, for large collaborative knowledge bases with rich version history. | `mediawiki` |  |  |
| [Mini QR](https://github.com/lyqht/mini-qr#readme) | Create and scan QR codes in the browser, with custom colors, logos and batch export. One small container that stores nothing and has no login. | `mini-qr` |  |  |
| [Moodle](https://moodle.org) | A widely used, highly customizable learning management system for online courses. | `moodle` |  |  |
| [Multi-Scrobbler](https://foxxmd.github.io/multi-scrobbler/) | Scrobbles your listening history from sources like Spotify, Jellyfin, Plex and Navidrome to destinations like Last.fm, ListenBrainz and Maloja. MIT licensed. Add sources and clients through the web UI or the config files under the data volume. | `multi-scrobbler` |  |  |
| [Mylar3](https://github.com/mylar3/mylar3/wiki) | An automated comic book downloader that watches your series, finds new issues through your indexers and download client, and renames them into a library. GPL-3.0 licensed. Open the web UI, then add your indexers and download client under Configuration. | `mylar3` |  |  |
| [Nextcloud](https://docs.nextcloud.com) | Self-hosted file sync, sharing, and collaboration, a full private alternative to consumer cloud drives. | `nextcloud` |  |  |
| [OctoPrint](https://docs.octoprint.org) | The web interface for a 3D printer. Start, monitor and manage prints from the browser, upload G-code, watch the webcam and add plugins. The template does not pass a USB printer through to the container, so connect the printer later or run it for uploads and plugins only. Stores its settings and uploads in one volume. | `octoprint` |  |  |
| [Odoo](https://www.odoo.com/documentation) | An all-in-one business suite covering CRM, sales, inventory, accounting, and a website builder. | `odoo` |  |  |
| [Ombi](https://docs.ombi.app/) | A request portal where media server users ask for movies and shows and your download apps fill them. GPL-2.0 licensed. On first open, the wizard creates the admin account and connects your media server and Sonarr or Radarr. | `ombi` |  |  |
| [openHAB](https://www.openhab.org/docs/) | A vendor neutral home automation hub that connects thousands of smart devices and services. | `openhab` |  |  |
| [OrangeHRM](https://docs.orangehrm.com/) | An open-source human resources management suite: PTO, recruitment, performance, and an employee directory. | `orangehrm` |  |  |
| [Redlib](https://github.com/redlib-org/redlib) | A private, lightweight front-end for browsing Reddit without tracking or ads. | `redlib` |  |  |
| [RSS-Bridge](https://rss-bridge.github.io/rss-bridge/) | Generates RSS and Atom feeds for websites that do not offer them, using a library of small bridges. Unlicense (public domain). Runs in one container with no database. Public to anyone with the link, so restrict it if you only want private use. | `rss-bridge` |  |  |
| [SABnzbd](https://sabnzbd.org/wiki/) | A Usenet binary downloader with a web interface, RSS and post-processing. GPL-2.0 licensed. On first open, run the setup wizard to add your Usenet provider; if you serve it on a domain, add that host name under Config, Special, host_whitelist. | `sabnzbd` |  |  |
| [SearXNG](https://docs.searxng.org) | A privacy-respecting metasearch engine that aggregates results from dozens of search services. | `searxng` |  |  |
| [Seerr](https://docs.seerr.dev/) | A media request manager for Jellyfin, Plex and Emby with Sonarr and Radarr hand-off, the merged successor of Overseerr and Jellyseerr. MIT licensed. On first open, sign in with your media server account to become the admin. | `seerr` |  |  |
| [Spoolman](https://github.com/Donkie/Spoolman) | A filament spool inventory manager for 3D printers with usage tracking and printer firmware integrations. MIT licensed. On first open, add your filaments and vendors; there is no login, so keep it behind a private network or an auth proxy. | `spoolman` |  |  |
| [TasmoAdmin](https://github.com/TasmoAdmin/TasmoAdmin) | A web panel to manage and update many Tasmota smart home devices from one place. | `tasmoadmin` |  |  |
| [ThingsBoard](https://thingsboard.io/docs/) | An IoT platform to collect, store and visualise device data, in one container with its own PostgreSQL. | `thingsboard` |  |  |
| [Typebot](https://docs.typebot.io/self-hosting/get-started) | A visual chatbot builder with a separate viewer that serves your published bots, backed by Postgres. | `typebot` |  |  |
| [Vvveb CMS](https://docs.vvveb.com) | A CMS for building websites, blogs, and ecommerce stores. | `vvveb` |  |  |
| [Webtop](https://docs.linuxserver.io/images/docker-webtop/) | A full Linux desktop in your browser, running as a container with a login. | `webtop` |  |  |
| [Wishlist](https://github.com/cmintey/wishlist) | A self-hosted wishlist app for families and friends. Users add items with links and prices, and others can reserve gifts without the owner seeing. Runs in one container with SQLite and stores image uploads in a volume. The first account becomes the admin. | `wishlist` |  |  |
| [Wizarr](https://docs.wizarr.dev/) | An invitation and onboarding manager for Jellyfin, Plex and Emby servers. MIT licensed. On first open, create the admin account, then connect your media server. | `wizarr` |  |  |
| [WordPress](https://wordpress.org/documentation/) | The world's most widely used content management system, self-hosted with its own database. | `wordpress` |  |  |
| [yarr](https://github.com/nkanaev/yarr/blob/master/readme.md) | A small web based feed reader for RSS and Atom. Runs as one container with a SQLite database and signs you in with a generated password. | `yarr` |  |  |
| [YOURLS](https://yourls.org/docs/) | A self-hosted URL shortener with custom keywords, click statistics and a plugin system. Runs with a bundled MariaDB database. The admin login is the user and password you set in the install form. | `yourls` |  |  |
| [Z-Wave JS UI](https://zwave-js.github.io/zwave-js-ui/) | A control panel and MQTT gateway for Z-Wave networks that pairs with Home Assistant. | `zwave-js-ui` |  |  |
| [Zigbee2MQTT](https://www.zigbee2mqtt.io/guide/installation/02_docker.html) | Connects Zigbee devices to an MQTT broker through a network-attached Zigbee adapter. USB adapters are not passed through by this template. | `zigbee2mqtt` | zigbee, mqtt, smart-home, iot |  |

## Automation

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Activepieces](https://www.activepieces.com/docs) | An open-source, no-code automation tool for connecting apps and building AI-powered workflows. | `activepieces` |  |  |
| [Apache Airflow](https://airflow.apache.org/docs/apache-airflow/stable/howto/docker-compose/index.html) | Schedules and monitors data pipelines written in Python. Runs tasks on this server with the local executor, backed by Postgres. | `airflow` | workflow, scheduler, data-pipelines, etl, python |  |
| [autobrr](https://autobrr.com/installation/docker) | Matches torrent releases from your indexers against filters and pushes hits straight to your download client. | `autobrr` |  |  |
| [Automatisch](https://automatisch.io/docs) | A workflow automation tool that connects apps with triggers and actions. | `automatisch` |  |  |
| [Cronicle](https://github.com/jhuckaby/Cronicle) | A multi-server task scheduler and runner with a web UI, live logs and history. | `cronicle` |  |  |
| [Dagu](https://docs.dagu.sh/) | A workflow engine that runs DAGs defined in plain YAML files, with a web UI. | `dagu` |  |  |
| [Kestra](https://kestra.io/docs) | A workflow orchestrator with flows written in YAML, schedules, triggers and a web editor, backed by Postgres. The Docker socket is not mounted, so tasks that start their own containers do not work here. | `kestra` | workflows, orchestration, scheduling |  |
| [n8n](https://docs.n8n.io) | Build automations and connect your tools with a visual, node-based workflow editor. | `n8n` |  |  |
| [n8n (Postgres)](https://docs.n8n.io/hosting/installation/server-setups/postgresql/) | n8n backed by Postgres instead of its default SQLite file, for production workflow volumes. | `n8n-postgres` |  |  |
| [n8n (queue mode)](https://docs.n8n.io/hosting/scaling/queue-mode/) | Workflow automation with runs handed to a separate worker through Redis, backed by Postgres. | `n8n-queue` |  |  |
| [Node-RED](https://nodered.org/docs/getting-started/docker) | A flow-based visual editor for wiring together hardware, APIs, and online services. | `node-red` |  |  |
| [Prefect](https://docs.prefect.io) | Python-native workflow orchestration with scheduling, retries, and a dashboard for every flow run. | `prefect` |  |  |
| [Smart home bundle](https://www.home-assistant.io/docs/) | Home Assistant, Mosquitto and Node-RED sharing one media folder. | `smart-home-bundle` |  |  |
| [Temporal](https://docs.temporal.io) | Durable workflow execution: write long-running business logic as code and let Temporal survive failures. | `temporal` |  |  |
| [Windmill](https://www.windmill.dev/docs) | Turn scripts in Python, TypeScript, Go, and SQL into webhooks, workflows, and internal UIs. | `windmill` |  |  |

## Communication

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Apache Answer](https://answer.apache.org/docs/) | A Q&A platform for building a community knowledge base, in the style of a self-hosted Stack Overflow. | `answer` |  |  |
| [Apprise API](https://github.com/caronc/apprise-api) | A single HTTP endpoint that fans a notification out to 100+ services such as Slack, Discord, and email. | `apprise-api` |  |  |
| [Bluesky PDS](https://github.com/bluesky-social/pds#readme) | A personal data server that hosts your own account and data on the AT Protocol network. | `bluesky-pds` |  |  |
| [Campfire](https://github.com/basecamp/once-campfire) | Basecamp's open-source group chat app: rooms, direct messages, and file sharing, self-hosted as one container. | `campfire` |  |  |
| [Chatwoot](https://www.chatwoot.com/docs/self-hosted/) | An open-source customer support platform for live chat, email, and social messaging. | `chatwoot` |  |  |
| [Cinny](https://github.com/cinnyapp/cinny#self-hosting) | A simple, elegant Matrix client for the web. | `cinny` |  |  |
| [Continuwuity](https://continuwuity.org/) | A Matrix homeserver written in Rust that runs in one container with an embedded database. New accounts need a generated registration token. | `continuwuity` |  |  |
| [ejabberd](https://docs.ejabberd.im/) | Robust, scalable XMPP chat and messaging server from ProcessOne. Runs with the default configuration and stores its database on a volume. | `ejabberd` |  |  |
| [Element Web](https://github.com/element-hq/element-web) | The Element Matrix web client, served as static files and pointed at the homeserver you choose, for example the Matrix Synapse template. AGPL-3.0 licensed client. No account lives here, sign in or register on your homeserver. | `element-web` |  |  |
| [Evolution API](https://doc.evolution-api.com) | A REST API gateway for messaging channels such as WhatsApp, with instance management, webhooks and a web manager. Stores instances in Postgres and caches sessions in Redis. Licensed under Apache-2.0 plus extra conditions on frontend branding. | `evolution-api` |  |  |
| [Flarum](https://docs.flarum.org/) | A modern forum platform with a clean interface and extensions. | `flarum` |  |  |
| [FreeScout](https://github.com/freescout-helpdesk/freescout/wiki) | A free, self-hosted help desk and shared mailbox, a lighter alternative to Zendesk or Help Scout. | `freescout` |  |  |
| [Gancio](https://gancio.org/install/docker) | A shared agenda for local communities, with events, federation and no tracking. | `gancio` |  |  |
| [Gotify](https://gotify.net/docs/) | A simple push notification server with a REST API and web UI, for sending messages to your devices. | `gotify` |  |  |
| [Ketesa](https://github.com/etkecc/ketesa#readme) | A web admin panel for a Matrix Synapse server, formerly Synapse Admin. Static app: you sign in with an admin account of your own homeserver. | `ketesa` |  |  |
| [Libredesk](https://docs.libredesk.io) | A customer support desk with a shared inbox, live chat and automations. Runs the app with its own PostgreSQL and Redis. Sign in as System with the password you set. | `libredesk` |  |  |
| [Listmonk](https://listmonk.app/docs/) | A self-hosted newsletter and mailing list manager with a fast, dependency-light core. | `listmonk` |  |  |
| [LiveKit](https://docs.livekit.io/) | Open-source WebRTC server for real-time audio, video and data, with an API for rooms and tokens. The install form carries livekit.yaml as an editable file and generates the API key and secret. | `livekit` |  |  |
| [Mail server (mox, experimental)](https://www.xmox.nl/) | Experimental. Needs the mail module, which is off by default: turn it on in Settings, Beta features. While off this template is hidden and cannot be installed.
Install with the MAIL_FIRST_DOMAIN setting (templates install mail-mox --env MAIL_FIRST_DOMAIN=example.com). MAIL_HOSTNAME (the FQDN other servers connect to) defaults to mail. that domain and MAIL_ADMIN_EMAIL to postmaster@ that domain.
Ports 25, 465, 587 and 993 are published on the host with a private bind by default. After install, open them with the CLI command mail ports open --confirm (or Open mail ports on the Mail page): that makes only those four ports public and allows them in the host firewall, then set up DNS. Webmail and the account UI are on port 8025 (private, no admin pages). The admin API and metrics are never published; never make them public.
TLS: the first start makes a self-signed certificate (valid for localhost only, made by mox itself) so the server comes up with no manual steps. Replace it before sending real mail: put your certificate and key in the config volume and set MAIL_TLS_CERT_FILE and MAIL_TLS_KEY_FILE (paths under /mox/config, for example certs/cur.pem and certs/cur.key). Existing files at those paths are never overwritten. A changed certificate needs a container restart.
Relay mode: set MAIL_SMARTHOST_HOST (and port, user, password) to send through a provider. Changing it needs a restart.
The admin password is the generated secret SERVICE_PASSWORD_MAILADMIN. Back up the config and data volumes together.
Deliverability depends on reverse DNS, SPF, DKIM and a clean IP; see the mail template guide. Licence: MIT. | `mail-mox` |  |  |
| [Matrix Synapse](https://element-hq.github.io/synapse/latest/setup/installation.html) | A federated, end-to-end encrypted chat server implementing the Matrix protocol. | `matrix-synapse` |  |  |
| [Matrix Synapse (Postgres)](https://element-hq.github.io/synapse/latest/) | A Matrix homeserver backed by Postgres, for self-hosted federated chat and voice/video signaling. | `matrix-synapse-postgres` |  |  |
| [Matterbridge](https://github.com/42wim/matterbridge/wiki) | Bridges chat between platforms. The install form carries matterbridge.toml as an editable file with a local API gateway, so you add your own accounts there. | `matterbridge` |  |  |
| [Mattermost](https://docs.mattermost.com) | An open-source, self-hosted alternative to Slack for team messaging and collaboration. | `mattermost` |  |  |
| [Mumble Server](https://www.mumble.info/documentation/) | Low latency, high quality voice chat server for gaming and teams. | `mumble` |  |  |
| [ngIRCd](https://ngircd.barton.de/documentation.php) | A lightweight IRC server for private chat networks. | `ngircd` |  |  |
| [NodeBB](https://docs.nodebb.org/) | A modern forum platform with real-time discussions, SSO, and a plugin ecosystem, backed by Postgres. | `nodebb` |  |  |
| [ntfy](https://docs.ntfy.sh) | A simple pub-sub push notification service you can send alerts to from any script or app. Sign in as admin with the generated password. | `ntfy` |  |  |
| [Once Campfire](https://github.com/basecamp/once-campfire) | A simple, self-hosted group chat app from 37signals, no subscription required. | `once-campfire` |  |  |
| [Plunk](https://docs.useplunk.com/self-hosting/introduction) | An email platform for transactional mail, marketing campaigns and automations that sends through your own AWS SES account. | `plunk` |  |  |
| [Postiz](https://docs.postiz.com/installation/docker) | Schedules and publishes posts across social platforms from one calendar, with basic analytics. | `postiz` |  |  |
| [Rocket.Chat](https://docs.rocket.chat) | A full-featured, self-hosted team chat platform with video calls and app integrations. | `rocketchat` |  |  |
| [Roundcube Webmail](https://roundcube.net/about) | A browser-based IMAP email client with a clean interface, address books, and plugin support. | `roundcube` |  |  |
| [Screego](https://screego.net/#/install) | Screen sharing for developers, with low latency and no account. Set SCREEGO_EXTERNAL_IP to the public address of the host and open UDP 3478 for the relay. Sessions are created from the web page. | `screego` |  |  |
| [Stalwart Mail Server](https://stalw.art/docs/install/platform/docker/) | An all-in-one SMTP, IMAP, JMAP, and WebDAV mail server in a single lightweight container. | `stalwart` |  |  |
| [The Lounge](https://thelounge.chat/docs) | A modern web IRC client that stays connected for you, so you can read what you missed from any device. Users are created from the command line, and chat history is kept on a volume. | `thelounge` |  |  |
| [Tuwunel](https://matrix-construct.github.io/tuwunel) | A fast Matrix homeserver written in Rust, the successor to Conduit and conduwuit. Uses an embedded RocksDB store in a named volume. Registration needs the token you set at install. | `tuwunel` |  |  |
| [ZNC](https://wiki.znc.in/ZNC) | An IRC bouncer that stays connected and replays the messages you missed. | `znc` |  |  |

## Dashboard

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Dashy](https://dashy.to/docs) | A feature-rich, self-hosted start page with widgets, status checks, and full visual customization. | `dashy` |  |  |
| [Fenrus](https://github.com/revenz/Fenrus#readme) | Self-hosted dashboard that groups your apps as tiles with live status widgets, themes and per user pages. | `fenrus` |  |  |
| [Flame](https://github.com/pawelmalak/flame#readme) | A self-hosted start page with an app launcher, bookmarks, and Docker label integration. | `flame` |  |  |
| [Glance](https://github.com/glanceapp/glance/blob/main/docs/configuration.md) | A fast, self-hosted dashboard that pulls RSS, weather, and other widgets onto one page. | `glance` |  |  |
| [Heimdall](https://github.com/linuxserver/Heimdall) | An application dashboard that gathers links to all your self-hosted services on one start page. | `heimdall` |  |  |
| [Homarr](https://homarr.dev/docs/getting-started/) | A customizable start page dashboard for your self-hosted services with drag-and-drop widgets. | `homarr` |  |  |
| [Homepage](https://gethomepage.dev/latest/) | A fast, static, highly customizable start page for all your self-hosted services. | `homepage` |  |  |
| [Homer](https://github.com/bastienwirtz/homer/blob/main/docs/configuration.md) | A dead simple static start page for your services, configured with a single YAML file. | `homer` |  |  |
| [Organizr](https://docs.organizr.app/) | A unified homepage and tabbed dashboard for linking every self-hosted app behind one interface. | `organizr` |  |  |

## Database Tools

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Adminer](https://www.adminer.org) | A single-file database admin tool for MySQL, PostgreSQL, SQLite, and more. | `adminer` |  |  |
| [Apache Cassandra](https://cassandra.apache.org/doc/latest/) | A single node Apache Cassandra wide-column database on the official image, with a persistent volume. It is not published on the host and starts without authentication, so reach it only from other services in this project at cassandra:9042. A node needs about 2 GB of memory. | `cassandra` |  |  |
| [Apache Solr](https://solr.apache.org/guide/solr/latest/) | The Apache Solr search platform on the official image, with a persistent volume. The admin interface has no login, so keep it private or put it behind an authenticating proxy before adding a public domain. Other services in this project reach it at solr:8983. | `solr` |  |  |
| [ArangoDB](https://docs.arangodb.com/3.12/) | A multi model database for documents, graphs and key value data with a web interface, a generated root password and a data volume. Source available under the BSL for the community line. | `arangodb` |  |  |
| [Baserow](https://baserow.io/docs/installation%2Finstall-with-docker) | A no-code database and spreadsheet hybrid you can build internal tools and apps on top of. | `baserow` |  |  |
| [Bytebase](https://docs.bytebase.com/get-started/step-by-step/deploy-with-docker) | A database schema change and migration tool with review workflows built in. | `bytebase` |  |  |
| [ChartDB](https://github.com/chartdb/chartdb) | A browser based database diagram editor. Paste a schema query result and it draws the entity diagram, then exports SQL for several dialects. The app is static and keeps diagrams in the browser, so the container holds no data. | `chartdb` |  |  |
| [Chroma](https://docs.trychroma.com) | A developer-friendly embedding database for AI applications, served over a simple HTTP API. Open to anyone who can reach it, so reach it from other services in this project at chroma:8000, or attach a domain only behind Basic Auth. Not published on the host. | `chroma` |  |  |
| [ClickHouse](https://hub.docker.com/r/clickhouse/clickhouse-server) | A columnar database built for fast analytical queries over large datasets. | `clickhouse` |  |  |
| [CloudBeaver](https://dbeaver.com/docs/cloudbeaver/) | A web-based database manager for browsing and querying Postgres, MySQL, SQLite and more. | `cloudbeaver` |  |  |
| [CockroachDB](https://www.cockroachlabs.com/docs/) | A distributed SQL database that speaks the Postgres wire protocol, run as one insecure node for development and small workloads. The SQL port is private, the admin console is the web page. Source available license. | `cockroachdb` |  |  |
| [CouchDB](https://docs.couchdb.org/) | A document database with an HTTP API, built-in replication and the Fauxton admin console. | `couchdb` |  |  |
| [DbGate](https://docs.dbgate.io/) | A web database client for SQL and NoSQL databases with a generated login and a data volume. Sign in as admin with the generated password, then add connections to other services here. | `dbgate` |  |  |
| [Elasticsearch + Kibana](https://www.elastic.co/docs/deploy-manage/deploy/self-managed/install-kibana-with-docker) | Elasticsearch paired with Kibana for log and document search with a visual dashboard. Kibana has no login, so anyone who can open it controls the data: before attaching a domain, enable Basic Auth or the auth gate on it. Elasticsearch is reachable only from services in this project at elasticsearch:9200 and is not published on the host. | `elasticsearch-kibana` |  |  |
| [FalkorDB](https://docs.falkordb.com/) | Low latency graph database that speaks the Redis protocol and the Cypher query language, with a bundled browser UI. Source available under the SSPL-1.0, which is not an open source license, so check it before offering it as a hosted service. | `falkordb` |  |  |
| [FerretDB](https://docs.ferretdb.io/) | A MongoDB compatible database that stores documents in PostgreSQL. Runs FerretDB with a bundled PostgreSQL that has the DocumentDB extension, a persistent volume and a generated password. It is not published on the host, so reach it from other services in this project at ferretdb:27017. | `ferretdb` |  |  |
| [InfluxDB](https://docs.influxdata.com/influxdb/) | An open-source time-series database for metrics, events, and IoT analytics. | `influxdb` |  |  |
| [libSQL Server](https://github.com/tursodatabase/libsql/tree/main/libsql-server) | Server for libSQL, the open contribution fork of SQLite, speaking the Hrana protocol over HTTP. Runs as a single primary node with data on a volume. | `libsql` |  |  |
| [Manticore Search](https://manual.manticoresearch.com) | A fast full-text and vector search database with a SQL and HTTP interface. | `manticore` |  |  |
| [MariaDB](https://mariadb.com/kb/en/documentation/) | The MariaDB database server on the official image, with a persistent volume, generated root and user passwords, and an application database. It is not published on the host, so reach it from other services in this project at mariadb:3306. | `mariadb` | database, sql, relational |  |
| [MariaDB with Adminer](https://www.adminer.org/) | A MariaDB 11.8 server paired with the Adminer web console, already wired together. The database is not published on the host, so other services in this project reach it at db:3306. Sign in to Adminer with server db, user root and the generated root password. | `mariadb-adminer` |  |  |
| [Memcached](https://memcached.org/) | A fast in-memory cache for query results, sessions and rendered pages, reachable by other apps on host memcached. | `memcached` |  |  |
| [Milvus](https://milvus.io/docs) | A cloud-native vector database built for billion-scale similarity search, run here as a single standalone node. Has no authentication, so reach it from other services in this project at milvus:19530, or attach a domain (it routes to port 19530 only) only behind Basic Auth. Not published on the host. | `milvus` |  |  |
| [Mongo Express](https://github.com/mongo-express/mongo-express) | A web admin console for MongoDB, bundled with its own MongoDB 7 instance and basic auth. | `mongo-express` |  |  |
| [MongoDB](https://www.mongodb.com/docs/manual/) | The MongoDB document database on the official image, with a persistent volume and a generated root user and password. It is not published on the host, so reach it from other services in this project at mongodb:27017. | `mongodb` | database, nosql, document |  |
| [MySQL](https://dev.mysql.com/doc/refman/8.4/en/) | The MySQL Community database server on the official image, with a persistent volume, generated root and user passwords, and an application database. It is not published on the host, so reach it from other services in this project at mysql:3306. | `mysql` | database, sql, relational |  |
| [MySQL with phpMyAdmin](https://docs.phpmyadmin.net/en/latest/setup.html#docker) | A MySQL 8.4 server paired with the phpMyAdmin web console, already wired together. The database is not published on the host, so other services in this project reach it at db:3306. Sign in to phpMyAdmin as root with the generated root password. | `mysql-phpmyadmin` |  |  |
| [Neo4j](https://neo4j.com/docs/) | A graph database with the Cypher query language, Community Edition, including the browser console. | `neo4j` |  |  |
| [NocoDB](https://docs.nocodb.com) | Turn any database into a smart spreadsheet, with a real-time collaborative grid UI. | `nocodb` |  |  |
| [OpenSearch](https://opensearch.org/docs/latest/) | A single node OpenSearch search and analytics engine with the security plugin on, a persistent volume, a generated admin password and a 512 MB Java heap. The API speaks HTTPS with a self signed certificate and is not published on the host, so reach it from other services in this project at opensearch:9200. | `opensearch` |  |  |
| [OrientDB](https://orientdb.org/docs/3.2.x/) | A multi model database for graphs and documents with the Studio web console, a generated root password and data volumes. The binary protocol port 2424 stays private. | `orientdb` |  |  |
| [PG Back Web](https://github.com/eduardolat/pgbackweb) | A web UI for scheduling, encrypting, and restoring PostgreSQL backups. | `pgbackweb` |  |  |
| [pgAdmin](https://www.pgadmin.org/docs/) | A full-featured web GUI for administering and querying PostgreSQL databases. | `pgadmin` |  |  |
| [pgvector Postgres](https://github.com/pgvector/pgvector) | PostgreSQL 17 with the pgvector extension preinstalled, for embeddings next to your relational data. | `pgvector` |  |  |
| [phpMyAdmin](https://www.phpmyadmin.net/docs/) | A web-based admin tool for MySQL and MariaDB, built for ad-hoc use against any reachable database. | `phpmyadmin` |  |  |
| [PostgreSQL](https://www.postgresql.org/docs/17/) | The PostgreSQL relational database server on the official Alpine image, with a persistent volume and a generated password. It is not published on the host, so reach it from other services in this project at postgres:5432. | `postgres` | database, sql, relational |  |
| [Qdrant](https://qdrant.tech/documentation/) | A vector similarity search engine for storing, searching, and managing embeddings. | `qdrant` |  |  |
| [QuestDB](https://questdb.com/docs/) | A fast time series database with SQL, a web console, the PostgreSQL wire protocol on 8812 and InfluxDB line protocol ingestion on 9009. The console and the PostgreSQL port share one generated password. Only the console is offered a domain. | `questdb` |  |  |
| [Redis](https://redis.io/docs/) | The Redis in-memory data store on the BSD licensed 7.2 line, with append-only persistence and a generated password. It is not published on the host, so reach it from other services in this project at redis:6379. | `redis` | database, cache, key-value |  |
| [Redis Commander](https://github.com/joeferner/redis-commander) | A web interface to browse and edit Redis keys. It comes with its own Redis service, and both the Redis password and the web login password are generated for you and shown in the deployment variables. | `redis-commander` |  |  |
| [Redis Insight](https://redis.io/docs/latest/operate/redisinsight/) | A GUI for exploring keys, running commands, and profiling workloads on any Redis-compatible server. | `redis-insight` |  |  |
| [RedisInsight](https://redis.io/docs/latest/operate/redisinsight/) | A GUI for browsing keys, running commands, and profiling performance on any Redis instance. | `redisinsight` |  |  |
| [RethinkDB](https://rethinkdb.com/docs) | A document database with live query feeds and a web admin console, on the official image with a data volume. The console has no login, so restrict access before exposing it. Client driver port 28015 stays private. | `rethinkdb` |  |  |
| [ScyllaDB](https://opensource.docs.scylladb.com/stable/) | A wide column database compatible with Cassandra, running as one node in developer mode with a data volume. It has no web page, so connect over the project network at scylladb:9042. | `scylladb` |  |  |
| [Sonic](https://github.com/valeriansaliou/sonic#how-to-use-it) | Fast, lightweight schema less search index server that stores identifiers instead of documents. The install form carries config.cfg as an editable file and a generated channel password. | `sonic` |  |  |
| [SQLPad](https://getsqlpad.com/) | Web based SQL editor for running queries against many databases, with saved queries, charts and sharing. The admin account is created from the install form. | `sqlpad` |  |  |
| [SurrealDB](https://surrealdb.com/docs) | A multi-model database for documents, graphs and relations with a SQL-like query language, using the RocksDB engine on a named volume. The root password is generated at install. Source available under the BSL. | `surrealdb` |  |  |
| [TiDB](https://github.com/pingcap/tidb) | A MySQL compatible distributed SQL database, run here as a single node on local storage for development and testing. Apache-2.0 licensed. The root user has no password, so keep it private. | `tidb` |  |  |
| [TimescaleDB](https://docs.timescale.com/) | PostgreSQL with the TimescaleDB extension for time series data, with a persistent volume and a generated password. The core is Apache-2.0 and some features fall under the Timescale License. It is not published on the host, so reach it from other services in this project at timescaledb:5432. | `timescaledb` |  |  |
| [Valkey](https://valkey.io/docs/) | A Redis-compatible in-memory key-value store under the Linux Foundation, with password auth and append-only persistence. | `valkey` |  |  |
| [Weaviate](https://weaviate.io/developers/weaviate) | An open-source vector database with hybrid search, built-in modules, and a GraphQL and REST API. | `weaviate` |  |  |
| [WhoDB](https://docs.whodb.com/community/) | Web database explorer for Postgres, MySQL, MongoDB, Redis, ClickHouse and others. You enter database connection details in the browser and saved connections are kept encrypted. | `whodb` |  |  |

## Developer Tools

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [AnyCable](https://docs.anycable.io/) | A standalone real-time WebSocket server with signed streams and an HTTP broadcast API. Works without a backend RPC service. | `anycable` |  |  |
| [Apache Spark (local jobs)](https://spark.apache.org/docs/latest/submitting-applications.html) | Run Apache Spark jobs in a single container, once or on a repeating schedule, with results kept on a volume. | `spark-local` |  |  |
| [Apache Tika Server](https://tika.apache.org/) | Detects and extracts text and metadata from over a thousand file types over a simple HTTP API. Single container, no storage. | `tika` |  |  |
| [Appsmith](https://docs.appsmith.com) | A low-code platform for building internal tools and admin panels on top of your own data. | `appsmith` |  |  |
| [Appwrite](https://appwrite.io/docs) | An open-source backend-as-a-service with auth, databases, storage, and functions behind one API. | `appwrite` |  |  |
| [Athens](https://docs.gomods.io/) | A Go module proxy that caches modules from upstream so builds stay fast and repeatable. Point GOPROXY at it from your CI or developer machines. | `athens` |  |  |
| [Atuin](https://docs.atuin.sh/self-hosting/docker/) | A sync server for Atuin shell history, stored in SQLite. History is encrypted on your machines before upload. Anyone who can reach the address can register until you turn registration off. | `atuin` |  |  |
| [BaGetter](https://www.bagetter.com/docs/) | A lightweight NuGet and symbol server for your own .NET packages, on SQLite in one container. Anyone who can reach it can browse and download packages. Publishing needs the generated API key. | `bagetter` |  |  |
| [Browserless](https://docs.browserless.io) | A headless Chrome browser exposed as an HTTP/WebSocket API for scraping and PDF rendering. | `browserless` |  |  |
| [ByteStash](https://github.com/jordan-dalby/ByteStash) | A fast, self-hosted code snippet manager with syntax highlighting, tagging, and a built-in MCP endpoint for AI assistants. | `bytestash` |  |  |
| [code-server](https://coder.com/docs/code-server) | Run VS Code in the browser, on your own hardware, from any device with a tab open. | `code-server` |  |  |
| [Coder](https://coder.com/docs) | A self-hosted platform for cloud development environments, backed by Postgres. This runs the Coder server only, with no Docker socket, so add workspace templates that use remote infrastructure. Create the first admin on first open. | `coder` |  |  |
| [Convertigo](https://hub.docker.com/_/convertigo) | Low code server for building APIs and mobile or web app back ends, with an admin console. Runs on its embedded storage without the optional CouchDB. It needs at least 2 GB of memory. | `convertigo` |  |  |
| [ConvertX](https://github.com/C4illin/ConvertX) | A self-hosted file converter that handles well over a thousand image, document, and media formats. | `convertx` |  |  |
| [CyberChef](https://github.com/gchq/CyberChef/wiki) | The cyber swiss army knife: encode, decode, hash, and analyse data in the browser. | `cyberchef` |  |  |
| [Databasus](https://databasus.com/installation) | A free, self-hosted backup tool for Postgres, MySQL, and MongoDB databases. | `databasus` |  |  |
| [Directus](https://docs.directus.io) | An open-source headless CMS and instant REST/GraphQL API layer over your own database. | `directus` |  |  |
| [Docker Registry](https://distribution.github.io/distribution/) | The official open source registry for storing and distributing your own container images. | `registry` |  |  |
| [Docker Registry](https://distribution.github.io/distribution/) | A private registry for storing and distributing your own container images. | `docker-registry` |  |  |
| [Docker Registry (Authenticated)](https://distribution.github.io/distribution/) | A private container registry with HTTP basic auth baked in at boot, unlike the catalog's open registry entry. | `docker-registry-auth` |  |  |
| [Docker Registry UI](https://github.com/Joxit/docker-registry-ui#readme) | A web interface to browse the images and tags of a container registry you already run. It forwards requests to that registry and has no login of its own. | `docker-registry-ui` |  |  |
| [Flagsmith](https://docs.flagsmith.com/) | A feature flag and remote config service with a dashboard, environments, segments and an SDK API. Runs the API and dashboard in one container with a bundled Postgres database. On first open, the sign-up page creates the first organisation and admin. | `flagsmith` |  |  |
| [FlareSolverr](https://github.com/FlareSolverr/FlareSolverr) | A headless-browser proxy that solves Cloudflare and DDoS-Guard challenges for other self-hosted tools. | `flaresolverr` |  |  |
| [Flipt](https://www.flipt.io/docs) | A self-hosted feature flag and experimentation platform with a built-in UI and REST/gRPC APIs. | `flipt` |  |  |
| [Forgejo](https://forgejo.org/docs/latest/admin/installation-docker/) | A lightweight, community-governed Git forge with issues, pull requests, and CI runners. | `forgejo` |  |  |
| [Forgejo (Postgres)](https://forgejo.org/docs/latest/admin/installation-docker/) | Forgejo backed by Postgres instead of its default SQLite, for a multi-writer-safe production setup. | `forgejo-postgres` |  |  |
| [GitBucket](https://github.com/gitbucket/gitbucket/wiki) | A Git hosting platform with issues, pull requests and a wiki, on a data volume. The first account is root with the password root, so change it right after the first sign in. | `gitbucket` |  |  |
| [Gitea](https://docs.gitea.com) | A lightweight, self-hosted Git service with issues, pull requests, and a package registry. | `gitea` |  |  |
| [Gitea (Postgres)](https://docs.gitea.com) | Gitea backed by Postgres instead of its default MySQL, for operators standardizing on one database engine. | `gitea-postgres` |  |  |
| [Gitea Mirror](https://github.com/RayLabsHQ/gitea-mirror#readme) | Mirrors repositories from GitHub into your own Gitea server on a schedule, with a web dashboard. | `gitea-mirror` |  |  |
| [GitLab](https://docs.gitlab.com/ee/install/docker.html) | GitLab Community Edition: Git hosting, CI/CD, issues, and a container registry in one Omnibus image. | `gitlab` |  |  |
| [GitLab CE](https://docs.gitlab.com/install/docker/installation/) | A complete DevOps platform for source control, code review, issues, and CI/CD in one place. | `gitlab-ce` |  |  |
| [Gitness](https://docs.harness.io/open-source) | Harness Open Source, a Git host with code review, pipelines and an artifact registry in one binary. Apache-2.0 licensed. Uses an embedded SQLite database on the data volume. The first user to register becomes the admin, then turn off sign-ups. Pipelines that run containers need Docker access, which this template does not grant. | `gitness` |  |  |
| [go-httpbin](https://github.com/mccutchen/go-httpbin#readme) | An HTTP request and response test service with endpoints for status codes, headers, delays, redirects and more. It has no login and stores nothing. | `go-httpbin` |  |  |
| [GoCD](https://docs.gocd.org/current/) | A continuous delivery server with pipeline visualisation, running on a data volume. Needs about 1 GB of memory. Authentication is off until you set it up, so restrict access first. | `gocd` |  |  |
| [Gogs](https://gogs.io/docs) | A painless self-hosted Git service written in Go, light enough to run on a small VPS. | `gogs` | git, source-control, self-hosted-git |  |
| [Gotenberg](https://gotenberg.dev/docs/getting-started/introduction) | A stateless API for converting HTML, Markdown, Office, and PDF documents in the background. | `gotenberg` |  |  |
| [Hasura](https://hasura.io/docs/2.0/deployment/docker/) | An instant GraphQL and REST API on top of Postgres with permissions, subscriptions and an admin console. | `hasura` |  |  |
| [Hatchet](https://docs.hatchet.run/self-hosting/hatchet-lite) | A queue for background tasks and durable workflows with a dashboard, in one server backed by Postgres. | `hatchet` |  |  |
| [Hoppscotch](https://docs.hoppscotch.io) | An open-source API development platform, a self-hosted alternative to Postman, backed by Postgres. | `hoppscotch` |  |  |
| [Hoverfly](https://docs.hoverfly.io) | Simulate and capture HTTP APIs for testing, managed through an admin interface and API. This publishes the admin port only and keeps simulations in memory, so export the ones you want to keep. | `hoverfly` |  |  |
| [ImgCompress](https://imgcompress.karimzouine.com) | An offline image compression, format conversion, and background-removal API for self-hosted pipelines. | `imgcompress` |  |  |
| [Inbucket](https://www.inbucket.org/) | Disposable mail server that catches mail for any address and shows it in a web inbox, for testing apps without sending real email. | `inbucket` |  |  |
| [Inngest](https://www.inngest.com/docs/self-hosting) | A durable workflow engine for background jobs, queues, cron and event-driven functions, backed by Postgres and Redis. | `inngest` |  |  |
| [IT Tools](https://it-tools.tech) | A collection of handy online tools for developers: converters, generators, formatters, and more. | `it-tools` |  |  |
| [Jenkins](https://www.jenkins.io/doc) | The long-running automation server for building, testing, and deploying with thousands of plugins. | `jenkins` |  |  |
| [Jupyter Notebook](https://jupyter.org/) | A Jupyter Notebook server for interactive Python data work, protected by a generated access token. | `jupyter-notebook` |  |  |
| [Jupyter Notebook](https://jupyter.org/documentation) | A web-based notebook environment for interactive Python, data analysis, and visualization. | `jupyter-notebook-python` |  |  |
| [JupyterHub](https://jupyterhub.readthedocs.io/) | Multi user server that manages and proxies notebook servers. The install form carries jupyterhub_config.py as an editable file with a generated shared password, so it starts with a working login. | `jupyterhub` |  |  |
| [Kellnr](https://kellnr.io/documentation) | Self-hosted registry for private Rust crates with a web UI and docs hosting. Runs a single container with data on a volume. | `kellnr` |  |  |
| [Kroki](https://docs.kroki.io/) | An API that turns diagram text such as Mermaid, PlantUML and Graphviz into images. It has no database and no login, so restrict who can reach it. | `kroki` |  |  |
| [LavinMQ](https://lavinmq.com/documentation) | A lightweight AMQP and MQTT message broker with a web management page. The template publishes the management page; apps in the same project reach AMQP on port 5672. | `lavinmq` |  |  |
| [LibreTranslate](https://github.com/LibreTranslate/LibreTranslate) | A free and open machine translation API that runs entirely on your own hardware. | `libretranslate` |  |  |
| [Livebook](https://livebook.dev/) | Interactive and collaborative code notebooks for Elixir with a built in package manager and visualizations. A generated password protects the editor. | `livebook` |  |  |
| [Mage AI](https://docs.mage.ai/getting-started/setup) | A data pipeline tool for building, running and monitoring ETL, streaming and dbt workflows in notebooks and a UI. | `mage-ai` |  |  |
| [MailCatcher](https://mailcatcher.me/) | A development SMTP server that catches every message and shows it in a web inbox. Send mail from services in this project to mailcatcher:1025. Messages are kept in memory only. | `mailcatcher` |  |  |
| [MailHog](https://github.com/mailhog/MailHog) | An SMTP test server that catches outgoing mail from your apps and shows it in a web inbox. | `mailhog` |  |  |
| [Mailpit](https://mailpit.axllent.org/docs/) | A local SMTP server and web inbox for catching and inspecting outgoing email during development. | `mailpit` |  |  |
| [marimo](https://marimo.io/) | A reactive Python notebook that is reproducible, git-friendly, and shareable as an app. | `marimo` |  |  |
| [Martin](https://maplibre.org/martin/) | A map tile server that turns the tables of your own PostGIS database into vector tiles. | `martin` | maps, tiles, postgis, gis |  |
| [Material for MkDocs](https://squidfunk.github.io/mkdocs-material/) | A documentation site generator with a searchable Material theme. This serves your Markdown files live; put them in the docs volume and edit the generated config to set the site name and navigation. | `mkdocs-material` |  |  |
| [MAZANOKE](https://github.com/civilblur/mazanoke) | A private image optimizer that compresses and converts photos in the browser. Images are processed on the visitor device and never uploaded to the server. | `mazanoke` |  |  |
| [MCP Inspector](https://github.com/modelcontextprotocol/inspector) | The official visual tester for Model Context Protocol servers: connect, list tools and resources and call them from the browser. MIT licensed. Open the logs to copy the session token. | `mcp-inspector` |  |  |
| [Meilisearch](https://www.meilisearch.com/docs) | A fast, typo-tolerant search engine API you can drop into any app's search bar. | `meilisearch` |  |  |
| [Mercure](https://mercure.rocks/docs) | A hub that pushes real time updates to browsers and apps over server-sent events. Publishers and subscribers sign their own JWTs with the generated keys. | `mercure` |  |  |
| [Nakama](https://heroiclabs.com/docs/nakama/) | A game server for accounts, matchmaking, chat and leaderboards, backed by Postgres. | `nakama` |  |  |
| [Nginx UI](https://nginxui.com/guide/getting-started.html) | A web interface to edit nginx configuration, certificates and sites. This runs its own nginx inside the container and stores its config in volumes. | `nginx-ui` |  |  |
| [NocoBase](https://docs.nocobase.com/) | An extensible no-code/low-code platform for building internal tools and databases. | `nocobase` |  |  |
| [Novu](https://docs.novu.co/community/self-hosting-novu/overview) | An open source notification infrastructure for email, SMS, push and in-app messages. | `novu` |  |  |
| [NUI for NATS](https://natsnui.app) | A web interface for NATS servers: browse streams and key value buckets, publish and subscribe. It has no login, so keep it private. This runs the interface only. | `nats-nui` |  |  |
| [Omni Tools](https://github.com/iib0011/omni-tools) | A collection of self-hosted web tools for files, text, images and data. | `omni-tools` |  |  |
| [OneDev](https://docs.onedev.io/installation-guide/run-as-docker-container) | A self-hosted Git server with built-in CI/CD, issue tracking and code search, in one container. | `onedev` |  |  |
| [Opengist](https://opengist.io/docs) | A self-hosted pastebin powered by Git, for sharing snippets and gists with revisions, topics and search. AGPL-3.0 licensed. Uses SQLite in one container. SSH Git access is off, so clone and push over HTTPS. The first account you register becomes the admin. | `opengist` |  |  |
| [OpenVSCode Server](https://github.com/gitpod-io/openvscode-server) | Visual Studio Code in the browser, served from your own host. | `openvscode-server` |  |  |
| [Pgweb](https://github.com/sosedoff/pgweb/wiki) | A small web client for browsing and querying PostgreSQL databases, with a table browser, query editor and export. Runs as one container with no storage of its own. Sign in with the username and password from the install form, then enter the connection details of your database. | `pgweb` |  |  |
| [PlantUML Server](https://github.com/plantuml/plantuml-server) | Turns PlantUML text into UML diagrams as images over HTTP. It has no database and no login, so restrict who can reach it. | `plantuml-server` |  |  |
| [PocketBase](https://pocketbase.io/docs/) | An open-source backend in one file: embedded database, auth, file storage, and realtime API. | `pocketbase` |  |  |
| [Podinfo](https://github.com/stefanprodan/podinfo) | A small Go web app used to try out deployments, health checks and routing. It has no login and stores nothing. | `podinfo` |  |  |
| [PostgREST](https://docs.postgrest.org) | Serve a PostgreSQL database as a REST API with no glue code. | `postgrest` |  |  |
| [Proxyscotch](https://github.com/hoppscotch/proxyscotch) | A small CORS proxy that lets Hoppscotch call APIs from the browser. | `proxyscotch` |  |  |
| [Redoc](https://github.com/Redocly/redoc/blob/main/docs/deployment/docker.md) | Renders an OpenAPI description as a three panel API reference page. It is static, has no login and no database. Point it at your own description with the Spec URL setting. | `redoc` |  |  |
| [Reposilite](https://reposilite.com/guide/about) | A lightweight Maven repository manager for hosting and proxying Java artifacts. An admin token is created from a generated password. | `reposilite` |  |  |
| [Semaphore UI](https://docs.semaphoreui.com) | A modern web UI for running Ansible, Terraform, and shell tasks with schedules, history, and access control. | `semaphore` |  |  |
| [Shlink](https://shlink.io/documentation/) | A self-hosted URL shortener with a full REST API for creating and tracking short links. | `shlink` |  |  |
| [smtp4dev](https://github.com/rnwood/smtp4dev/wiki) | Fake SMTP server that catches outgoing mail in a web inbox, for testing apps without sending real email. | `smtp4dev` |  |  |
| [Soketi](https://docs.soketi.app) | A simple, fast, Pusher-protocol-compatible WebSockets server for real-time app features. | `soketi` |  |  |
| [SonarQube Community](https://docs.sonarsource.com/sonarqube-community-build) | Continuous code quality and security analysis across 30+ languages, with quality gates for every pull request. | `sonarqube` |  |  |
| [Sonatype Nexus Repository](https://help.sonatype.com/en/sonatype-nexus-repository.html) | A universal artifact repository for Maven, npm, Docker, PyPI, and more, with proxying and caching. | `nexus` |  |  |
| [Spark Notebook](https://spark.apache.org/docs/latest/api/python/getting_started/index.html) | JupyterLab with PySpark in local mode, protected by a generated access token, for learning and exploring data. | `spark-notebook` |  |  |
| [Sshwifty](https://github.com/nirui/sshwifty) | A web based SSH and Telnet client you can open from any browser. | `sshwifty` |  |  |
| [Strapi](https://docs.strapi.io/) | An open-source headless CMS with a customizable admin panel and a REST/GraphQL content API. | `strapi` |  |  |
| [Svix](https://docs.svix.com/) | A webhooks sending service with retries, signatures, a message log and an HTTP API, backed by Postgres and Redis. Create applications and send events through the API with a token signed by your JWT secret. | `svix` |  |  |
| [Swagger Editor](https://github.com/swagger-api/swagger-editor#readme) | A browser editor for designing OpenAPI and AsyncAPI definitions with live validation and a rendered preview. Stateless, so documents stay in the browser. | `swagger-editor` |  |  |
| [Swagger UI](https://github.com/swagger-api/swagger-ui) | Renders an OpenAPI description as interactive API documentation you can try from the browser. It is static, has no login and no database. | `swagger-ui` |  |  |
| [Termix](https://github.com/LukeGus/Termix) | A web-based SSH, RDP, and VNC terminal manager for organizing and connecting to every server from one dashboard. | `termix` |  |  |
| [Tolgee](https://tolgee.io/platform) | A localization management platform where developers and translators work in one shared UI. | `tolgee` |  |  |
| [TrailBase](https://trailbase.io/) | A fast Rust and SQLite application server with type-safe APIs and auth. | `trailbase` |  |  |
| [ttyd](https://github.com/tsl0922/ttyd#readme) | Shares a terminal over the web. Starts a shell inside its own container behind a generated password, handy for demos and short lived admin tasks. | `ttyd` |  |  |
| [Turborepo Remote Cache](https://ducktors.github.io/turborepo-remote-cache/) | A self-hosted remote cache server for Turborepo builds, stored on local disk in one container. Clients authenticate with the generated token. | `turborepo-remote-cache` |  |  |
| [Typesense](https://typesense.org/docs/guide/install-typesense.html) | A fast, typo-tolerant search engine API built as a lighter alternative to Elasticsearch. | `typesense` |  |  |
| [Unleash](https://docs.getunleash.io/) | A feature flag service with gradual rollouts and targeting rules. | `unleash` |  |  |
| [Unleash (Postgres)](https://docs.getunleash.io/) | An open-source feature flag platform with gradual rollouts, A/B testing, and a permission model. | `unleash-postgres` |  |  |
| [Verdaccio](https://verdaccio.org/docs/installation) | A lightweight private npm proxy registry with caching and local package publishing. | `verdaccio` |  |  |
| [Wakapi](https://wakapi.dev) | A self-hosted, WakaTime-compatible backend for tracking coding time and stats. | `wakapi` |  |  |
| [Web Check](https://github.com/lissy93/web-check) | An all-in-one OSINT tool for inspecting a website's DNS, headers, certs, and security posture. | `web-check` |  |  |
| [Webhook Tester](https://github.com/tarampampam/webhook-tester#readme) | A tool that gives you a unique URL to receive and inspect HTTP webhooks and requests in real time, with custom responses. Keeps requests in memory, so nothing persists across restarts. | `webhook-tester` |  |  |
| [Weblate](https://docs.weblate.org) | A continuous localization system for translating software with a web-based editor and review flow. | `weblate` |  |  |
| [WireMock](https://github.com/wiremock/wiremock) | An HTTP mock server that stubs and records API responses for development and tests. Stubs are managed through its admin API, so restrict who can reach it. | `wiremock` |  |  |
| [Woodpecker CI](https://woodpecker-ci.org/docs) | A simple, container-native CI engine with a server and an agent, driven by pipelines in your repo. | `woodpecker` |  |  |
| [Zot Registry](https://zotregistry.dev/latest/) | OCI native container image registry with a web UI, search and optional sync. The install form carries config.json as an editable file and images are stored on a volume. | `zot` |  |  |

## Finance

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Actual Budget](https://actualbudget.org/docs/install/docker) | A local-first personal finance and budgeting app with multi-device sync you fully own. | `actualbudget` |  |  |
| [Actual Budget](https://actualbudget.org/docs/install/docker/) | A local-first, envelope-style budgeting app with optional multi-device sync. | `actual-budget` |  |  |
| [Budge](https://github.com/linuxserver/budge) | A self-hosted envelope budgeting app for personal finance. | `budge` |  |  |
| [Budget Board](https://github.com/teelur/budget-board#readme) | A personal budgeting app with accounts, transaction import, categories and bank sync. The API and the web client run as two containers, with PostgreSQL for the data. Sign up on the first visit to create your account. | `budget-board` |  |  |
| [Dolibarr](https://wiki.dolibarr.org) | An open-source ERP and CRM for small businesses: invoicing, contacts, stock, and accounting in one app. | `dolibarr` |  |  |
| [ezBookkeeping](https://ezbookkeeping.mayswind.net/) | A personal finance app for tracking income, expenses and accounts. | `ezbookkeeping` |  |  |
| [Firefly III](https://docs.firefly-iii.org) | A self-hosted personal finance manager for tracking budgets, bills, and spending. | `firefly-iii` |  |  |
| [Ghostfolio](https://github.com/ghostfolio/ghostfolio) | A privacy-first wealth tracker for stocks, ETFs, and crypto, with portfolio analytics and no ads. | `ghostfolio` |  |  |
| [Hammond](https://github.com/alfhou/hammond) | A vehicle expense tracker for fuel, service and other costs with charts. | `hammond` |  |  |
| [I hate money](https://ihatemoney.readthedocs.io/) | A shared expense tracker for groups, with no account needed. | `ihatemoney` |  |  |
| [Invoice Ninja](https://invoiceninja.github.io) | Self-hosted invoicing, quotes, and payments for freelancers and small businesses. | `invoice-ninja` |  |  |
| [InvoiceShelf](https://docs.invoiceshelf.com) | Invoicing, estimates, expenses and payments for small businesses, backed by Postgres. | `invoiceshelf` |  |  |
| [Lago](https://getlago.com/docs/guide/lago-self-hosted/docker) | Metering and usage-based billing with plans, invoices and payment provider links, backed by Postgres. | `lago` | billing, metering, invoices, subscriptions |  |
| [Paymenter](https://paymenter.org/docs/guides/docker) | Open-source billing and client management for hosting providers, with invoices, subscriptions and provisioning extensions. | `paymenter` |  |  |
| [Spliit](https://github.com/spliit-app/spliit) | A free way to split expenses with friends and groups, no accounts needed. Share a group link and everyone adds expenses. MIT licensed, backed by Postgres. | `spliit` |  |  |
| [SubTrackr](https://subtrackr.xyz/) | Track recurring subscriptions, renewal dates and spending, with a calendar, reminders and exports. Runs on SQLite in one container. | `subtrackr` |  |  |
| [Sure](https://github.com/we-promise/sure) | A privacy-first personal finance app for tracking net worth, budgets, and investments across every account. | `sure` |  |  |
| [Wallos](https://github.com/ellite/Wallos) | A personal subscription tracker that shows what you pay each month, with reminders and multi-currency support. | `wallos` |  |  |

## Games

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Factorio Server](https://github.com/factoriotools/factorio-docker) | A dedicated Factorio multiplayer server with saves kept in a volume. | `factorio` |  |  |
| [Minecraft Bedrock Server](https://github.com/itzg/docker-minecraft-bedrock-server) | A Minecraft Bedrock Edition dedicated server for phones, consoles and Windows players. You must accept the Minecraft EULA yourself by entering TRUE. Players connect on UDP 19132: the port binds privately by default, so set a public bind in the app's Network settings and open UDP 19132 in the host and cloud firewall. The image publishes amd64 and arm64 builds, but the Bedrock server itself is x86 software, so on arm64 it runs under emulation and needs more CPU. | `minecraft-bedrock` |  |  |
| [Minecraft Server](https://docker-minecraft-server.readthedocs.io/) | A Minecraft Java server (vanilla, Paper, Fabric or Forge via the server type field) that downloads the selected version on first boot (default 1.21.11, tested on the Java 21 image). You must accept the Minecraft EULA yourself by entering TRUE; it is never accepted for you. Players connect to TCP 25565 (no web address is created for it): the port binds privately by default, so set a public bind in the app's Network settings and open TCP 25565 in the host and cloud firewall. RCON is on with a generated password but its port is not published; run apps console from the CLI. The JVM heap is the memory field and the container limit defaults to 2560M, 25 percent above the 2G heap. Defaults suit 2 CPUs and 12 GB of RAM shared with other apps. Image is multi-arch (amd64 and arm64). | `minecraft` |  |  |
| [Palworld Server](https://github.com/thijsvl/palworld-server-docker) | A dedicated Palworld server with a generated admin password and RCON kept internal. | `palworld` |  |  |
| [Terraria Server](https://github.com/Ryshe/terraria-docker) | A vanilla Terraria dedicated server that creates a world on first start. | `terraria` |  |  |

## Infrastructure

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [ActiveMQ Classic](https://activemq.apache.org/components/classic/documentation) | A message broker with JMS, AMQP and MQTT support and a web console, with a data volume. The console login is admin with the password admin, so change it right after the first sign in. | `activemq` |  |  |
| [AdGuard Home](https://github.com/AdguardTeam/AdGuardHome/wiki/Docker) | Network-wide ad and tracker blocking with a DNS server and a friendly admin dashboard. | `adguard-home` |  |  |
| [Apache HTTP Server](https://hub.docker.com/_/httpd) | The classic Apache web server from the official image, serving static files from a named volume. Good for plain sites, test pages and legacy setups. | `httpd` |  |  |
| [Apache Kafka](https://kafka.apache.org/documentation/) | A single broker Apache Kafka in KRaft mode (no ZooKeeper) on the official image, with a persistent volume. It is not published on the host and speaks plaintext, so reach it only from other services in this project at kafka:9092. | `kafka` | messaging, streaming |  |
| [Apache Kafka cluster](https://kafka.apache.org/documentation/) | A three broker Apache Kafka cluster in KRaft mode (no ZooKeeper) with SASL/SCRAM-SHA-512 sign in, topics replicated three times with two in sync, and an optional TLS switch. Brokers are not published on the host, so reach them from other services in this project at kafka-1:9092, kafka-2:9092 and kafka-3:9092 as user admin with the generated password. With TLS on, trust /tls/ca.crt from the kafka_tls volume. Topics are not created automatically. | `kafka-cluster` |  |  |
| [Caddy](https://caddyserver.com/docs/) | A fast web server with automatic HTTPS and a simple config file, on the official image serving its default page. Mount your own Caddyfile or site files to host real sites. | `caddy` | web-server, reverse-proxy, tls |  |
| [Chisel](https://github.com/jpillora/chisel) | A fast TCP and UDP tunnel over HTTP secured by SSH, for reaching services behind firewalls. MIT licensed. The tunnel password is generated for you. | `chisel` |  |  |
| [Cloudflare DDNS](https://github.com/favonia/cloudflare-ddns) | Keeps Cloudflare DNS records pointed at your current public IP address. | `cloudflare-ddns` |  |  |
| [Consul](https://developer.hashicorp.com/consul/docs) | HashiCorp Consul in single-server mode with the web UI: service discovery, health checks and a key-value store. | `consul` |  |  |
| [Elasticsearch](https://www.elastic.co/guide/en/elasticsearch/reference/current/index.html) | A distributed, RESTful search and analytics engine for full-text search and log analytics. Security is off, so reach it from other services in this project at elasticsearch:9200, or attach a domain only behind Basic Auth. Not published on the host. | `elasticsearch` |  |  |
| [EMQX](https://docs.emqx.com/en/emqx/latest/) | A scalable MQTT broker for IoT and smart home devices with a web dashboard. | `emqx` |  |  |
| [Envoy Proxy](https://www.envoyproxy.io/docs/envoy/latest/) | Cloud native edge and service proxy on the official image. The install form carries envoy.yaml as an editable file, so it starts with a working listener instead of exiting on a missing config. | `envoy` |  |  |
| [Error Pages](https://github.com/tarampampam/error-pages#readme) | A small server that renders themed HTTP error pages for a reverse proxy to use. | `error-pages` |  |  |
| [etcd](https://etcd.io/docs/) | A distributed key-value store for configuration and coordination, running as a single member. | `etcd` |  |  |
| [HAProxy](https://docs.haproxy.org/) | High-performance TCP and HTTP load balancer on the official image. The install form carries haproxy.cfg as an editable file, so it starts with a working config instead of exiting on a missing one. | `haproxy` |  |  |
| [Headscale](https://headscale.net/stable/) | Self-hosted Tailscale control server, configured entirely through environment variables. Embedded DERP and STUN are off (the platform has no UDP), so clients relay through the public Tailscale DERP map over HTTPS. Create users and pre-auth keys with the CLI in the container (headscale users create, headscale preauthkeys create). | `headscale` | vpn, wireguard, networking |  |
| [imgproxy](https://docs.imgproxy.net/) | A fast image processing server that resizes, crops and converts images on the fly from signed URLs. Apache-2.0 licensed. A signing key and salt are generated for you, so only URLs signed with them are served. | `imgproxy` |  |  |
| [Kong Gateway](https://docs.konghq.com/gateway/latest/) | An API gateway in database-less mode on the open source image. Load routes with the admin API at kong:8001 from inside this project. With no routes the proxy answers 404, which is the healthy state. | `kong` |  |  |
| [KrakenD](https://www.krakend.io/docs/) | Stateless high performance API gateway on the official image. The install form carries krakend.json as an editable file, so it starts with a working route table instead of exiting on a missing config. | `krakend` |  |  |
| [Kubo](https://docs.ipfs.tech/install/run-ipfs-inside-docker/) | The reference IPFS node: a peer to peer file store with a local HTTP gateway. | `kubo` |  |  |
| [MeshCentral](https://meshcentral.com/docs/) | A remote device management server with web-based desktop, terminal and file access, plus agents for Windows, Linux and macOS. Apache-2.0 licensed. The first account you register becomes the server admin, so register it before sharing the address. Set the host name to your public domain so agents can find the server. | `meshcentral` |  |  |
| [NATS](https://docs.nats.io/) | A lightweight messaging server for pub/sub, request/reply and durable streams, with JetStream persistence enabled. | `nats` |  |  |
| [netboot.xyz](https://netboot.xyz/docs/) | Network boot menu for installers and rescue tools, served by the official container with its web configuration page and asset mirror. | `netbootxyz` |  |  |
| [NetBox](https://github.com/netbox-community/netbox-docker) | Source-of-truth IPAM and DCIM for tracking IP space, racks, devices, and cabling. | `netbox` |  |  |
| [Nginx](https://nginx.org/en/docs/) | The Nginx web server on the official Alpine image, serving a persistent web root. It starts with the default welcome page; put your site files in the web root volume through the app's Files. | `nginx` | web-server, reverse-proxy |  |
| [Nginx Proxy Manager](https://nginxproxymanager.com/guide/) | A web UI for managing Nginx reverse-proxy hosts, redirects, and Let's Encrypt certificates. | `nginx-proxy-manager` |  |  |
| [NSQ](https://nsq.io/overview/design.html) | A realtime distributed message queue with a lookup daemon, a queue daemon and the nsqadmin web page, run together. Producers and consumers in this project connect to nsqd:4150 and nsqd:4151. | `nsq` |  |  |
| [OpenResty](https://openresty.org/en/) | The OpenResty web platform, Nginx with LuaJIT, on the Alpine image with a persistent web root. It serves the default page until you add content or configuration. | `openresty` |  |  |
| [phpIPAM](https://phpipam.net/documents/) | An open source IP address management app for tracking subnets, addresses, VLANs and devices, backed by MariaDB. Finish the database install from the first page with the generated root password. | `phpipam` |  |  |
| [Pi-hole](https://docs.pi-hole.net) | Network-wide ad blocking that works as a DNS sinkhole for your whole network. | `pi-hole` |  |  |
| [Portainer](https://docs.portainer.io) | A web UI for managing containers, images, volumes, and networks. | `portainer` |  |  |
| [RabbitMQ](https://www.rabbitmq.com/documentation.html) | A widely used open-source message broker supporting AMQP, MQTT, and STOMP. | `rabbitmq` |  |  |
| [Reproxy](https://reproxy.io/) | A small reverse proxy that forwards every request on its domain to one upstream address you choose. | `reproxy` |  |  |
| [RustDesk Server](https://rustdesk.com/docs/en/self-host/rustdesk-server-oss/docker/) | Self-hosted RustDesk ID and relay servers (AGPL-3.0). | `rustdesk-server` |  |  |
| [Snipe-IT](https://snipe-it.readme.io/docs/docker) | IT asset management for tracking hardware, licenses, and accessories, and who currently has what. | `snipe-it` |  |  |
| [Static Web Server](https://static-web-server.net/) | A small and fast web server for static files, written in Rust. Serves whatever is in its volume to anyone who can reach it. | `static-web-server` |  |  |
| [Technitium DNS Server](https://technitium.com/dns/) | A full-featured authoritative and recursive DNS server with DNS-over-HTTPS/TLS and a web console. | `technitium-dns` |  |  |
| [Traefik](https://doc.traefik.io/traefik/) | A cloud native reverse proxy and load balancer with a built-in dashboard, on the official image. The dashboard has no login, so put it behind an access rule before you give it a public address. | `traefik` | reverse-proxy, load-balancer, tls |  |
| [VerneMQ](https://docs.vernemq.com/) | A scalable MQTT broker with a status page and a data volume, with one generated admin user and anonymous access off. MQTT on 1883 stays private. | `vernemq` |  |  |
| [ZooKeeper](https://zookeeper.apache.org/doc/current/) | Apache ZooKeeper, the coordination service behind many distributed systems, as a single node with data and logs in named volumes. | `zookeeper` |  |  |

## IoT

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Eclipse Mosquitto](https://mosquitto.org/documentation/) | A lightweight MQTT broker for connecting IoT devices, sensors, and home automation hubs. | `mosquitto` |  |  |
| [HiveMQ CE](https://github.com/hivemq/hivemq-community-edition/wiki) | The community edition of the HiveMQ MQTT broker. It ships with an allow-all extension, so any client that can reach the port can publish and subscribe. | `hivemq-ce` |  |  |
| [Home Assistant](https://www.home-assistant.io/docs/) | Open-source home automation that puts local control and privacy first. | `home-assistant` |  |  |
| [OwnTracks Recorder](https://owntracks.org/booklet/clients/recorder/) | Stores and maps the locations your OwnTracks phone app sends over HTTP. No MQTT broker and no login, so limit who can reach the address. | `owntracks-recorder` |  |  |
| [Traccar](https://www.traccar.org/documentation/) | An open-source GPS tracking platform supporting over 170 device protocols. | `traccar` |  |  |

## Media

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Airsonic Advanced](https://airsonic-advanced.github.io/airsonic-advanced) | A web based music streamer for your own library with Subsonic API clients. | `airsonic-advanced` |  |  |
| [Ampache](https://ampache.org/) | A web based audio and video streaming server with a library, playlists, users and a Subsonic compatible API, backed by MariaDB. Finish the install from the first page with the database details shown in the notes. | `ampache` |  |  |
| [Audiobookshelf](https://www.audiobookshelf.org/docs) | A self-hosted server for your audiobooks and podcasts, with sync across every device. | `audiobookshelf` |  |  |
| [Aurral](https://docs.aurral.org/getting-started/docker/) | Music discovery and library management with a built in player and a Subsonic API. The first visitor creates the admin account. Choose the local account option to sign in without an online account. | `aurral` |  |  |
| [Bazarr](https://wiki.bazarr.media) | Companion to Sonarr and Radarr that finds and downloads subtitles for your media library. | `bazarr` |  |  |
| [Calibre](https://manual.calibre-ebook.com/) | The Calibre e-book manager in a browser desktop session, for organising, converting and reading your library. | `calibre` |  |  |
| [Calibre-Web](https://github.com/janeczku/calibre-web/wiki) | A clean web interface for browsing, reading, and downloading your existing Calibre ebook library. | `calibre-web` |  |  |
| [Calibre-Web Automated](https://github.com/crocodilestick/Calibre-Web-Automated) | A Calibre-Web fork that auto imports, converts and fixes books dropped into an ingest folder. | `calibre-web-automated` |  |  |
| [Castopod](https://docs.castopod.org/) | An open-source podcast hosting platform with built-in analytics, a web player, and ActivityPub federation. | `castopod` |  |  |
| [Cobalt API](https://github.com/imputnet/cobalt/blob/main/docs/run-an-instance.md) | A media downloader API that turns links into clean files with no ads or trackers. | `cobalt` |  |  |
| [Dispatcharr](https://dispatcharr.github.io/Dispatcharr-Docs/) | Manages IPTV playlists, guide data and streams you have the right to use, and serves them to your media players. | `dispatcharr` | iptv, streaming, epg, m3u |  |
| [Emby](https://emby.media/support/articles/Home.html) | A media server that organizes your movies, shows, and music and streams them to any device. | `emby` |  |  |
| [Feishin](https://github.com/jeffvli/feishin#readme) | A modern web client for Navidrome, Jellyfin and other music servers with a queue, lyrics, visualizer and playlists. Static web app that connects to your music server from the browser. | `feishin` |  |  |
| [Flood](https://flood.js.org/) | A modern web interface for rTorrent, qBittorrent, Transmission and Deluge. | `flood` |  |  |
| [Frigate](https://docs.frigate.video/) | A network video recorder for IP cameras with object detection that runs on your own server. This template detects on the CPU, without a GPU or accelerator. | `frigate` | nvr, cameras, security, object-detection |  |
| [gonic](https://github.com/sentriz/gonic) | A lightweight music server that speaks the Subsonic API, with a small web admin. | `gonic` |  |  |
| [Grimmory](https://github.com/grimmory-tools/grimmory) | Organize, read, annotate, and sync your entire book collection from one place. | `grimmory` |  |  |
| [Immich](https://immich.app/docs) | Self-hosted photo and video backup with mobile apps, facial recognition, and timeline search. | `immich` |  |  |
| [Jackett](https://github.com/Jackett/Jackett#readme) | A proxy that translates queries from your media apps into torrent tracker searches. | `jackett` |  |  |
| [JDownloader 2](https://github.com/jlesage/docker-jdownloader-2) | A download manager with link grabbing and one-click hosters, run in a browser. | `jdownloader` |  |  |
| [Jellyfin](https://jellyfin.org/docs/) | A free media server for streaming your own movies, shows, and music to any device. | `jellyfin` |  |  |
| [Jellyseerr](https://docs.jellyseerr.dev) | A request manager for Jellyfin, Plex, and Emby libraries, wired to Sonarr and Radarr. | `jellyseerr` |  |  |
| [Kapowarr](https://casvt.github.io/Kapowarr/) | A comic book library manager that tracks volumes, finds issues and organises files. | `kapowarr` |  |  |
| [Kavita](https://wiki.kavitareader.com/installation/docker/) | A fast, feature-rich reader server for manga, comics, and ebooks. | `kavita` |  |  |
| [Komga](https://komga.org/docs/installation/docker) | A media server for comics, manga, and digital books with a clean reading interface. | `komga` |  |  |
| [LazyLibrarian](https://lazylibrarian.gitlab.io) | A book library manager that finds, downloads and sorts ebooks and audiobooks. | `lazylibrarian` |  |  |
| [Lidarr](https://wiki.servarr.com/lidarr) | Watches your indexers for new albums from artists you follow and automatically grabs and organizes them. | `lidarr` |  |  |
| [Lightweight Music Server](https://github.com/epoupon/lms/blob/master/INSTALL.md) | Stream your own music collection from a web player or Subsonic clients. One container with a SQLite database. The first person to open it creates the administrator. | `lms` |  |  |
| [Lyrion Music Server](https://lyrion.org/) | The successor to Logitech Media Server, streaming your music to Squeezebox players and apps. | `lyrion` |  |  |
| [Manyfold](https://manyfold.app/get-started/docker) | A self-hosted manager for 3D printing model libraries with tags, previews and sharing, backed by Postgres and Redis. Create the first admin on first open. | `manyfold` |  |  |
| [Media server bundle](https://jellyfin.org/docs/) | Jellyfin, Sonarr, Radarr, Bazarr, Prowlarr, qBittorrent and Jellyseerr sharing one media folder. | `media-bundle` |  |  |
| [MediaMTX](https://github.com/bluenviron/mediamtx#readme) | A ready to use media server and proxy for RTSP, WebRTC, HLS, SRT and RTMP streams. | `mediamtx` |  |  |
| [Medusa](https://github.com/pymedusa/Medusa/wiki) | An automatic TV show downloader and library manager. | `medusa` |  |  |
| [MeTube](https://github.com/alexta69/metube) | A tidy web front end for yt-dlp: paste a link, pick a format, and download video or audio. | `metube` |  |  |
| [Movary](https://docs.movary.org/install/docker/) | A self-hosted tracker for the movies you watch and rate, with statistics and imports from Trakt, Letterboxd and Netflix. Runs on SQLite in one container. | `movary` |  |  |
| [mStream](https://mstream.io/) | A lightweight personal music streaming server with a web player and mobile apps. | `mstream` |  |  |
| [Navidrome](https://www.navidrome.org/docs/) | Stream your own music collection from a Subsonic-compatible server to any device, anywhere. | `navidrome` |  |  |
| [Notifiarr](https://notifiarr.wiki/) | Client for the Notifiarr service that relays notifications and syncs profiles for your media apps. The install form carries notifiarr.conf as an editable file and asks for your API key. | `notifiarr` |  |  |
| [NZBGet](https://nzbget.com/documentation/) | A fast, light Usenet downloader with a web interface and scripting support. | `nzbget` |  |  |
| [NZBHydra 2](https://github.com/theotherp/nzbhydra2/wiki) | A meta search for Usenet indexers that feeds Sonarr, Radarr and other tools. | `nzbhydra2` |  |  |
| [Overseerr](https://docs.overseerr.dev) | Lets your Plex users request new movies and TV shows straight from a shared web UI. | `overseerr` |  |  |
| [Owncast](https://owncast.online/docs) | Run your own live video streaming server with built-in chat, no third-party platform required. | `owncast` |  |  |
| [PhotoPrism](https://docs.photoprism.app/getting-started/docker-compose/) | An AI-powered photo management app that indexes and organizes your library as you own it. | `photoprism` |  |  |
| [Photoview](https://photoview.github.io/docs/) | A fast, simple photo gallery that indexes an existing folder tree without importing or duplicating files. | `photoview` |  |  |
| [Picsur](https://github.com/CaramelFur/Picsur) | A simple image host with on-the-fly format conversion. | `picsur` |  |  |
| [PiGallery2](https://bpatrik.github.io/pigallery2/) | A directory-first photo gallery that shows your folders as they are on disk, with search, maps and thumbnails. Photos are read from a volume, so you copy them in or mount a folder. | `pigallery2` |  |  |
| [Pinchflat](https://github.com/kieraneglin/pinchflat/wiki) | Automatically download and organize YouTube channels and playlists into your media library. | `pinchflat` |  |  |
| [Piwigo](https://piwigo.org/doc) | A mature photo gallery with albums, tags, plugins and themes. | `piwigo` |  |  |
| [Plex](https://docs.linuxserver.io/images/docker-plex/) | A media server that organizes your movies, TV, and music and streams them to any device. | `plex` |  |  |
| [PodFetch](https://podfetch-docs.samtv.fyi/) | A podcast manager that downloads episodes and plays them in the browser, with sync for podcast apps. Keeps its data in SQLite. | `podfetch` | podcast, audio, downloader |  |
| [Profilarr](https://github.com/Dictionarry-Hub/profilarr) | Manage and sync quality profiles and custom formats across Sonarr and Radarr. | `profilarr` |  |  |
| [Prowlarr](https://wiki.servarr.com/prowlarr) | An indexer manager that syncs your torrent and Usenet indexers across the whole Arr stack. | `prowlarr` |  |  |
| [qBittorrent](https://github.com/qbittorrent/qBittorrent/wiki) | A free, self-hosted BitTorrent client with a full web UI for remote download management. | `qbittorrent` |  |  |
| [qui](https://getqui.com) | A web interface for one or more qBittorrent instances. This runs qui only, so you connect it to qBittorrent servers you already have. The first visitor creates the account. | `qui` |  |  |
| [Radarr](https://wiki.servarr.com/radarr) | Watches your favorite indexers for movies and automatically grabs, sorts, and renames them. | `radarr` |  |  |
| [RomM](https://docs.romm.app/latest/) | A self-hosted retro game library manager. It scans your ROM collection, matches metadata and cover art, and lets you browse, search and play games in the browser. Runs with a bundled MariaDB database. On first open, the setup page asks you to create the admin login. | `romm` |  |  |
| [Shelfmark](https://github.com/calibrain/shelfmark) | A web app to search for books and audiobooks and send them to your library folders. | `shelfmark` |  |  |
| [SickChill](https://docs.linuxserver.io/images/docker-sickchill/) | A TV show manager that tracks series, searches indexers, hands downloads to a client and renames finished episodes. Configuration lives in a named volume. This uses the LinuxServer.io image. | `sickchill` |  |  |
| [SickGear](https://github.com/SickGear/SickGear/wiki) | An automatic TV show downloader and library manager with a modern web UI. | `sickgear` |  |  |
| [slskd](https://github.com/slskd/slskd) | A modern web client and server for the Soulseek peer to peer network, with a REST API. | `slskd` |  |  |
| [Sonarr](https://wiki.servarr.com/sonarr) | Watches your favorite indexers for new TV episodes and automatically grabs, sorts, and renames them. | `sonarr` |  |  |
| [Stash](https://docs.stashapp.cc/) | A self hosted organiser and player for your personal video library, with tags and scraping. | `stash` |  |  |
| [Stump](https://www.stumpapp.dev/) | A comics, manga and digital book server with a web reader and OPDS support. | `stump` |  |  |
| [Suwayomi](https://github.com/Suwayomi/Suwayomi-Server-docker) | A self-hosted manga reader and library server with extension sources, downloads and a web reader. Settings, the library and downloads live in one named volume. It starts without a login, so turn on Levelrail sign-in (sign-in required) for its domain before you expose it. | `suwayomi` |  |  |
| [Tdarr](https://docs.tdarr.io) | Automated media transcoding, health checks, and library-wide format standardization. | `tdarr` |  |  |
| [Transmission](https://docs.linuxserver.io/images/docker-transmission/) | A fast, lightweight BitTorrent client with a simple web interface. | `transmission` |  |  |
| [TubeSync](https://github.com/meeb/tubesync) | Syncs chosen video channels and playlists to local storage on a schedule and keeps media library files tidy. | `tubesync` |  |  |
| [Tvheadend](https://docs.tvheadend.org) | A TV streaming server and recorder for live TV, DVB tuners and IPTV. | `tvheadend` |  |  |
| [Ubooquity](https://github.com/linuxserver/docker-ubooquity) | A home server for comics and ebooks with a reader in the browser and OPDS support, packaged by the community maintainers. GPL-3.0 licensed. Set an admin password on first visit. | `ubooquity` |  |  |
| [Unmanic](https://docs.unmanic.app) | Automatically optimise and convert your media library with a plugin-driven worker queue. | `unmanic` |  |  |
| [Yamtrack](https://github.com/FuzzyGrim/Yamtrack/wiki) | A self-hosted media tracker for movies, TV, anime, manga, games, and books. | `yamtrack` |  |  |

## Monitoring

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Alertmanager](https://prometheus.io/docs/alerting/latest/alertmanager/) | Prometheus Alertmanager: groups, deduplicates and routes alerts to email, Slack, webhooks and on-call tools. | `alertmanager` |  |  |
| [Beszel](https://beszel.dev/guide/getting-started) | A lightweight server monitoring hub with historical stats for CPU, memory, disk, and network. | `beszel` |  |  |
| [Blackbox Exporter](https://github.com/prometheus/blackbox_exporter) | A Prometheus exporter that probes endpoints over HTTP, HTTPS, DNS, TCP and ICMP and reports the results as metrics. It ships with the standard probe modules. | `blackbox-exporter` |  |  |
| [Bugsink](https://www.bugsink.com/docs/) | A self-hosted, lightweight error tracking server with a Sentry-compatible SDK ingestion API. | `bugsink` |  |  |
| [Changedetection.io](https://github.com/dgtlmoon/changedetection.io/wiki) | Monitor any webpage for changes and get notified the moment content updates. | `changedetection` |  |  |
| [Checkmate](https://docs.checkmate.so) | An open-source uptime and server monitoring app with incident history and status pages. | `checkmate` |  |  |
| [Chronograf](https://docs.influxdata.com/chronograf/) | A web interface to explore, graph and alert on time series stored in InfluxDB. Add your InfluxDB connection from the first screen; it has no login of its own, so restrict who can reach it. | `chronograf` |  |  |
| [Dashdot](https://getdashdot.com/) | A clean dashboard that shows CPU, memory, network and storage use of the host it runs on. | `dashdot` |  |  |
| [Diun](https://crazymax.dev/diun/) | Watches your running containers and notifies you the moment a new image tag is published. | `diun` |  |  |
| [Dozzle](https://dozzle.dev/guide/getting-started) | A small web viewer for live container logs on this host. It reads containers and logs through a filtered Docker API proxy, never the raw socket, and has no login, so it ships private with no public domain. Reach it over the private network or an authenticated tunnel and add a domain only behind your own login. | `dozzle` |  |  |
| [Fluent Bit](https://docs.fluentbit.io/manual/) | Lightweight log and metrics processor and forwarder. The install form carries fluent-bit.conf as an editable file, so it starts listening for forwarded records with a health endpoint. | `fluent-bit` |  |  |
| [Gatus](https://github.com/TwiN/gatus#configuration) | Developer-oriented status page and health dashboard. Ships with an example endpoint; edit the config file under the app's Files to monitor your own services. | `gatus` |  |  |
| [Glances](https://nicolargo.github.io/glances/) | A cross-platform system monitor showing CPU, memory, disk, and network at a glance. | `glances` |  |  |
| [GlitchTip](https://glitchtip.com/documentation) | A lightweight, self-hosted error tracking service compatible with the Sentry SDK. | `glitchtip` |  |  |
| [Grafana](https://grafana.com/docs/grafana/latest/) | Dashboards and exploration for metrics, logs, and traces from any data source. | `grafana` |  |  |
| [Grafana (Postgres)](https://grafana.com/docs/grafana/latest/) | Grafana backed by Postgres instead of its default embedded SQLite, for multi-instance or external-DB setups. | `grafana-postgres` |  |  |
| [Grafana Alloy](https://grafana.com/docs/alloy/latest/) | A telemetry collector that scrapes metrics and ships them to Prometheus-compatible, Loki or Tempo backends. This starts with a small pipeline that scrapes its own metrics and logs them; edit the config to forward data elsewhere. | `grafana-alloy` |  |  |
| [Grafana Loki](https://grafana.com/docs/loki/latest) | A horizontally scalable log aggregation system that indexes labels, not full text, to keep storage cheap. | `loki` |  |  |
| [Grafana Mimir](https://grafana.com/docs/mimir/latest/) | Horizontally scalable long term storage for Prometheus metrics, run here as one process on local disk. The install form carries mimir.yaml as an editable file. | `mimir` |  |  |
| [Grafana OTel LGTM](https://grafana.com/docs/opentelemetry/docker-lgtm/) | An all-in-one OpenTelemetry backend with an OTLP collector, Loki logs, Tempo traces, Prometheus metrics and Grafana in one container. The Grafana admin password is generated at install. OTLP ports are not published on the host, so send telemetry from other services in this project to otel-lgtm:4317 (gRPC) or otel-lgtm:4318 (HTTP). | `otel-lgtm` |  |  |
| [Grafana Tempo](https://grafana.com/docs/tempo/latest/) | Distributed tracing backend that stores traces on local disk and accepts OTLP over gRPC and HTTP. The install form carries tempo.yaml as an editable file. | `tempo` | tracing, observability |  |
| [Graphite](https://graphite.readthedocs.io) | A time-series metrics store and graphing web app with a StatsD listener. | `graphite` |  |  |
| [Healthchecks](https://healthchecks.io/docs/self_hosted/) | Cron job and scheduled task monitoring: get alerted the moment a periodic job stops checking in. | `healthchecks` |  |  |
| [HertzBeat](https://hertzbeat.apache.org/docs/) | A real time monitoring system with agentless collection, alerts and a web console, on the embedded database with a data volume. Change the default login after the first sign in. | `hertzbeat` |  |  |
| [HyperDX](https://clickhouse.com/docs/use-cases/observability/clickstack) | An observability platform that brings logs, traces, metrics and session replays together in one search UI. MIT licensed. Runs the all-in-one image with its bundled ClickHouse, MongoDB and OpenTelemetry collector, so it needs about 2 GB of memory. On first open, the setup page asks you to create the admin login. | `hyperdx` |  |  |
| [Jaeger](https://www.jaegertracing.io/docs/) | Distributed tracing with an OTLP collector and query UI in one container, storing traces in memory. | `jaeger` | tracing, observability |  |
| [Jellystat](https://github.com/CyferShepard/Jellystat) | A statistics and history dashboard for Jellyfin with watch time, library and user insights, backed by Postgres. MIT licensed. Create the admin user on first open, then add your Jellyfin URL and an API key. | `jellystat` |  |  |
| [Kafka UI](https://docs.kafka-ui.provectus.io) | A web UI for inspecting topics, consumers and messages in Apache Kafka clusters. | `kafka-ui` |  |  |
| [Karma](https://github.com/prymitive/karma#readme) | Alert dashboard that merges and filters alerts from one or more Alertmanager instances into a single view. | `karma` |  |  |
| [Kener](https://kener.ing/docs) | A status page and uptime monitoring tool built with SvelteKit. | `kener` |  |  |
| [LibreSpeed](https://github.com/librespeed/speedtest) | A lightweight, self-hosted internet speed test with no ads, tracking, or Flash required. | `librespeed` |  |  |
| [Netdata](https://learn.netdata.cloud) | Per-second infrastructure metrics with zero configuration and a live dashboard out of the box. | `netdata` |  |  |
| [Node Exporter](https://prometheus.io/docs/guides/node-exporter/) | A Prometheus exporter for hardware and OS metrics of the host it runs on. It serves plain metrics at /metrics for a Prometheus server to scrape. | `node-exporter` |  |  |
| [OpenObserve](https://openobserve.ai/docs) | A lightweight, single-binary observability platform for logs, metrics, and traces with a built-in UI. | `openobserve` |  |  |
| [OpenSpeedTest](https://openspeedtest.com/) | A browser speed test you host yourself. It measures download and upload speed between a visitor and this server, with no account and no stored results. | `openspeedtest` |  |  |
| [OpenTelemetry Collector](https://opentelemetry.io/docs/collector/) | Receives traces, metrics and logs over OTLP HTTP using the default contrib configuration, which only prints what it receives. It has no login. | `otel-collector` |  |  |
| [Parca](https://www.parca.dev/docs/overview) | Continuous profiling server that stores CPU and memory profiles and shows them as flame graphs. It has no login, so keep it private. Profiles arrive from Parca Agent or pprof endpoints. | `parca` |  |  |
| [Parseable](https://www.parseable.com/docs) | A lightweight log analytics and observability platform in one binary. | `parseable` |  |  |
| [Prometheus](https://prometheus.io/docs/introduction/overview/) | A metrics time-series database and alerting engine built for pull-based scraping. | `prometheus` |  |  |
| [Pulse](https://github.com/rcourtman/Pulse/blob/main/docs/INSTALL.md) | A monitoring dashboard for Proxmox, Docker and Kubernetes hosts with alerts and built in SQLite history. You connect your servers after signing in with the generated password. | `pulse` |  |  |
| [Pushgateway](https://prometheus.io/docs/practices/pushing/) | A Prometheus Pushgateway that holds metrics pushed by short-lived batch jobs so a Prometheus server can scrape them. Pushed groups are kept on a persistent volume. | `pushgateway` |  |  |
| [Pyroscope](https://grafana.com/docs/pyroscope/latest/) | A continuous profiling database with a web UI and a data volume. The UI has no login, so restrict access before exposing it. Applications push profiles to port 4040. | `pyroscope` |  |  |
| [Quickwit](https://quickwit.io/docs) | A search engine for logs and traces with a REST API and a small web page, with a data volume. Send data to port 7280 from this project. The API has no login, so restrict access before exposing it. | `quickwit` | search, logs, tracing |  |
| [Scrutiny](https://github.com/AnalogJ/scrutiny/blob/master/docs/INSTALL_HUB_SPOKE.md) | Hard drive health dashboard with S.M.A.R.T. history, failure thresholds from real world drive data and an InfluxDB store, in one all-in-one container. Levelrail does not pass host disks or the raw I/O capability to containers, so this install shows the dashboard with no drives attached. Use the collector on the host to feed it real disks. | `scrutiny` |  |  |
| [SiteWatcher](https://github.com/NikKurkov/sitewatcher/blob/main/docs/usage.en.md) | Track uptime, response times, TLS certificate expiry and domain registration expiry, and publish status pages. | `sitewatcher` |  |  |
| [SmokePing](https://oss.oetiker.ch/smokeping/doc/index.en.html) | A latency and packet loss monitor that pings your targets and graphs jitter over time. GPL-2.0 licensed. Targets live in the Targets file under the config volume. There is no login, so keep it private or behind an auth proxy. | `smokeping` |  |  |
| [Speedtest Tracker](https://docs.speedtest-tracker.dev) | Runs Ookla speed tests on a schedule and charts your connection's throughput, latency, and jitter over time. | `speedtest-tracker` |  |  |
| [Statping-ng](https://github.com/statping-ng/statping-ng) | A status page and uptime monitor for sites, APIs and TCP services with alerts. | `statping-ng` |  |  |
| [Statusnook](https://statusnook.com) | Deploy a status page and start monitoring endpoints in minutes. | `statusnook` |  |  |
| [Tautulli](https://docs.tautulli.com) | Monitors your Plex server and shows who watched what, with history, stats, and notifications. | `tautulli` |  |  |
| [Telegraf](https://docs.influxdata.com/telegraf/) | Plugin driven agent that collects metrics and exposes them for Prometheus. The install form carries telegraf.conf as an editable file, so it starts with CPU, memory and disk inputs already wired. | `telegraf` |  |  |
| [UnPoller](https://unpoller.com/docs/install/docker) | Polls a UniFi controller and exposes network, client and device statistics as Prometheus metrics. The install form carries up.conf as an editable file and asks for a read-only controller login. | `unpoller` |  |  |
| [Uptime Kuma](https://github.com/louislam/uptime-kuma/wiki) | A self-hosted uptime monitor that checks websites and services on a schedule and sends alerts when they go down. Stores its data in one SQLite volume. The first visit asks you to create the admin account. | `uptime-kuma` | uptime, status-page, alerting |  |
| [Vector](https://vector.dev/docs/) | High performance observability data pipeline for logs and metrics. The install form carries vector.yaml as an editable file, so it starts with an HTTP source and a console sink. | `vector` |  |  |
| [VictoriaLogs](https://docs.victoriametrics.com/victorialogs/) | A log database with a built in web UI and low memory use, with a data volume. Send logs to port 9428 from this project. The API has no login, so restrict access before exposing it. | `victorialogs` |  |  |
| [VictoriaMetrics](https://docs.victoriametrics.com) | A fast, resource-frugal time-series database that speaks the Prometheus query and remote-write APIs. Has no authentication, so point Prometheus-style senders at victoriametrics:8428 from other services in this project, or attach a domain only behind Basic Auth. Not published on the host. | `victoriametrics` |  |  |
| [Zabbix](https://www.zabbix.com/documentation/current/en/manual/installation/containers) | Enterprise-grade network, server, and application monitoring with alerting and trend graphs. | `zabbix` |  |  |
| [Zipkin](https://zipkin.io/) | A distributed tracing system that collects timing data from your services and shows request traces. This uses in-memory storage, so traces reset when the container restarts. | `zipkin` |  |  |

## Productivity

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [AFFiNE](https://docs.affine.pro/self-host-affine/references/docker-compose-yml) | A block-based workspace combining docs, whiteboards, and databases in one self-hosted app. | `affine` |  |  |
| [An Otter Wiki](https://otterwiki.com/Installation) | A minimal wiki that stores pages as Markdown in a Git repository. | `otterwiki` |  |  |
| [AppFlowy](https://docs.appflowy.io/docs/documentation/appflowy-cloud) | A self-hosted, open-source workspace for notes and collaborative knowledge, an alternative to Notion. | `appflowy` |  |  |
| [ArchiveBox](https://github.com/ArchiveBox/ArchiveBox/wiki/Docker) | A self-hosted web archiver that saves pages as HTML, PDF, screenshots, WARC and media so links never rot. Creates the admin account on first start. | `archivebox` |  |  |
| [Baby Buddy](https://docs.baby-buddy.net/) | Track sleep, feeding, diaper changes, and growth for a baby or toddler, with charts and timers. | `babybuddy` |  |  |
| [Baikal](https://sabre.io/baikal/) | A lightweight CalDAV and CardDAV server for calendars and contacts. | `baikal` |  |  |
| [BentoPDF](https://github.com/alam00000/bentopdf) | A privacy-first PDF toolkit that merges, splits, converts and edits files entirely in the browser, with no uploads. | `bentopdf` |  |  |
| [Blinko](https://docs.blinko.space/) | A quick note app with tags, search and optional AI features, backed by Postgres. | `blinko` | notes, markdown, ai |  |
| [BookStack](https://www.bookstackapp.com/docs/) | A simple, self-hosted platform for organizing documentation into books, chapters, and pages. | `bookstack` |  |  |
| [Cal.com](https://cal.com/docs/self-hosting/installation) | Open-source scheduling infrastructure for booking meetings without the back-and-forth. | `calcom` |  |  |
| [Chhoto URL](https://github.com/SinTan1729/chhoto-url) | A very small self-hosted URL shortener with a simple web UI. | `chhoto-url` |  |  |
| [CommaFeed](https://github.com/Athou/commafeed) | A fast self-hosted RSS reader with a clean web client and keyboard shortcuts. It uses an embedded database kept on a volume. | `commafeed` |  |  |
| [ConvertX](https://github.com/C4illin/ConvertX) | A self-hosted online file converter supporting over a thousand formats. | `convertx-app` |  |  |
| [Dillinger](https://docs.linuxserver.io/images/docker-dillinger/) | An online Markdown editor with live preview, document export to HTML and PDF, and optional cloud storage links. Documents are saved in the browser. This uses the LinuxServer.io image. | `dillinger` |  |  |
| [Dnote](https://github.com/dnote/dnote/blob/master/SELF_HOSTING.md) | A simple note book for developers with a web app and a command line client that syncs. Stores everything in SQLite. | `dnote` |  |  |
| [Docmost](https://docmost.com/docs) | An open-source, Notion-style collaborative wiki and documentation workspace. | `docmost` |  |  |
| [Documenso](https://docs.documenso.com/) | An open-source document signing platform, a self-hosted alternative to DocuSign. | `documenso` |  |  |
| [DocuSeal](https://www.docuseal.co/) | A free, open-source document signing tool, a lighter alternative to DocuSign. | `docuseal` |  |  |
| [DokuWiki](https://www.dokuwiki.org/manual) | A simple, database-free wiki that stores pages as plain text files, easy to back up. | `dokuwiki` |  |  |
| [Donetick](https://docs.donetick.com) | A shared chore and task tracker for households and teams with recurring schedules. | `donetick` |  |  |
| [draw.io](https://www.drawio.com/doc/faq/docker) | A self-hosted diagramming and whiteboarding editor for flowcharts, architecture diagrams, and more. | `drawio` |  |  |
| [DumbPad](https://github.com/DumbWareio/DumbPad) | A simple notepad with auto-save and optional PIN protection. | `dumbpad` |  |  |
| [Easy!Appointments](https://easyappointments.org/docs.html) | An open-source appointment scheduler for managing bookings, staff, and services. | `easyappointments` |  |  |
| [Etherpad](https://docs.etherpad.org) | A real-time collaborative editor for documents, with plugins and a clean export story. | `etherpad` |  |  |
| [Excalidraw](https://github.com/excalidraw/excalidraw#docker) | A self-hosted virtual whiteboard for sketching diagrams that feel hand-drawn. | `excalidraw` |  |  |
| [Fider](https://fider.io) | A feedback platform for collecting and prioritizing user feature requests. | `fider` |  |  |
| [Firefox](https://github.com/jlesage/docker-firefox) | A private Firefox browser running on your server and streamed to a web page. | `firefox-browser` |  |  |
| [flatnotes](https://github.com/dullage/flatnotes/wiki) | A database-less note-taking app that keeps notes as plain Markdown files. | `flatnotes` |  |  |
| [Focalboard](https://www.focalboard.com/docs/personal-server/) | An open-source project board for tasks and sprints with Kanban, table and calendar views, stored in a single SQLite file. | `focalboard` |  |  |
| [Formbricks](https://formbricks.com/docs/self-hosting/setup/docker) | An open-source survey and experience-management platform you run on your own infrastructure. | `formbricks` |  |  |
| [FreshRSS](https://freshrss.github.io/FreshRSS/) | A lightweight, self-hosted RSS aggregator with multi-user support and a mobile-friendly API. | `freshrss` |  |  |
| [Gramps Web](https://www.grampsweb.org/install_setup/setup/) | An online genealogy system for researching and sharing family trees. | `gramps-web` |  |  |
| [Grist](https://support.getgrist.com) | A modern relational spreadsheet that combines spreadsheet flexibility with database structure. | `grist` |  |  |
| [Grocy](https://grocy.info/en/docs) | A self-hosted ERP for your household: groceries, chores, and a shopping list that stays in sync. | `grocy` |  |  |
| [HedgeDoc](https://docs.hedgedoc.org) | Real-time collaborative markdown notes you can host yourself. | `hedgedoc` |  |  |
| [HeyForm](https://docs.heyform.net/open-source/installation) | A form builder for surveys, quizzes and lead capture, with conversational forms and a MongoDB backend. | `heyform` |  |  |
| [Homebox](https://homebox.software/en/quick-start/install/) | A home inventory and organization system for tracking what you own and where it is. | `homebox` |  |  |
| [Isso](https://github.com/isso-comments/isso) | A lightweight self-hosted comment server for static sites with a small JavaScript embed. Comments live in a SQLite file on a volume. | `isso` |  |  |
| [Joplin Server](https://github.com/laurent22/joplin/blob/dev/packages/server/README.md) | A self-hosted sync server for the Joplin note-taking app, keeping notes off third-party clouds. | `joplin` |  |  |
| [Joplin Server](https://joplinapp.org/help/api/server_config/) | A self-hosted sync target for the Joplin note-taking app, replacing Dropbox or OneDrive sync. | `joplin-server` |  |  |
| [Jotty](https://github.com/fccview/jotty/blob/main/howto/DOCKER.md) | A lightweight self-hosted checklist and notes app with shared lists, categories, an API and optional single sign-on. Data lives as files in named volumes. The first account created becomes the admin. | `jotty` |  |  |
| [Kanboard](https://docs.kanboard.org) | A minimalist, keyboard-friendly kanban board for personal and team task tracking. | `kanboard` |  |  |
| [Kaneo](https://kaneo.app/docs/core) | Project management with boards, lists and Gantt charts. Runs the app with its own PostgreSQL. Create the first account on the sign up page. | `kaneo` |  |  |
| [Karakeep](https://docs.karakeep.app) | A self-hosted bookmark, note, and read-it-later manager with full-text search and tagging. | `karakeep` |  |  |
| [Kimai](https://www.kimai.org/documentation/) | A self-hosted time tracking tool for freelancers and teams, with invoicing and reporting. | `kimai` |  |  |
| [KitchenOwl](https://docs.kitchenowl.org/) | A shared grocery list, recipe and expense app for your household, with web and mobile clients. | `kitchenowl` |  |  |
| [LanguageTool](https://dev.languagetool.org/http-server) | A multilingual grammar, style and spell checking server with an HTTP API at /v2/check. LGPL-2.1 licensed. Runs the community server image in one container without the optional n-gram data. There is no web login, so keep the address private or put it behind an access rule. | `languagetool` |  |  |
| [Leantime](https://docs.leantime.io) | A goals-focused project management tool built for people who aren't professional project managers. | `leantime` |  |  |
| [LibreOffice (Remote Desktop)](https://www.libreoffice.org/discover/libreoffice/) | A full LibreOffice desktop running in a container, reachable from any browser, for editing office documents. | `libreoffice` |  |  |
| [LimeSurvey](https://www.limesurvey.org/manual/) | A mature, self-hosted online survey tool for building and analyzing anonymous surveys. | `limesurvey` |  |  |
| [LinkAce](https://www.linkace.org/docs/) | A self-hosted bookmark archive with tags, lists, link checks and a REST API. GPL-3.0 licensed. Runs on SQLite in one container. On first open, register the admin account; the public address you assign is used as the app URL, so assign the domain before the first visit. | `linkace` |  |  |
| [Linkding](https://linkding.link) | A minimal, fast bookmark manager built for keeping a personal link archive. | `linkding` |  |  |
| [Linkding Plus](https://linkding.link) | Linkding's extended image with full-page snapshot archiving bundled in, for bookmarks that must survive link rot. | `linkding-plus` |  |  |
| [Linkwarden](https://docs.linkwarden.app/self-hosting/setup) | A bookmark manager that archives full page snapshots, not just links, so pages stay readable. | `linkwarden` |  |  |
| [Mafl](https://mafl.hywax.space/) | A minimal homepage that lists your services as a tidy grid of links. It is configured from a single YAML file, and the starter file is created for you. | `mafl` |  |  |
| [Mealie](https://docs.mealie.io) | A self-hosted recipe manager and meal planner with a clean web UI and API. | `mealie` |  |  |
| [Memos](https://www.usememos.com/docs) | A lightweight, privacy-first note-taking service for jotting down quick thoughts. | `memos` |  |  |
| [MicroBin](https://microbin.eu) | A tiny self-hosted pastebin and file sharing server with expiring links. | `microbin` |  |  |
| [Miniflux](https://miniflux.app/docs/) | A minimalist, fast RSS/Atom feed reader with no bloat and a keyboard-driven UI. | `miniflux` |  |  |
| [Monica](https://github.com/monicahq/monica/blob/main/docs/installation/docker.md) | A personal CRM that remembers the people in your life, with notes, reminders, activities and relationships. | `monica` |  |  |
| [My Links](https://github.com/my-links/my-links) | A self-hosted bookmark manager with collections, shared links and favicon caching, backed by Postgres. Sign-up stays closed until the first administrator is created from a setup link in the log. | `my-links` |  |  |
| [Obsidian LiveSync (CouchDB)](https://github.com/vrtmrz/obsidian-livesync/blob/main/docs/setup_own_server.md) | A self-hosted CouchDB backend for the Obsidian LiveSync plugin, syncing your notes across devices. | `obsidian-livesync` |  |  |
| [Ontime](https://docs.getontime.no) | A browser based scheduler for live events. Build a run of show, then share timers, cue sheets and countdown views with the crew on any screen. Keeps its project data in one volume. | `ontime` |  |  |
| [openGym](https://github.com/DuarteSantos8/openGym/blob/main/docs/SELF_HOSTING.md) | A self-hosted gym and body weight tracker with routines, workout logging, progress charts and passkey sign-in. Runs a web service and an API that keeps its data in a named volume. Signup is open until you restrict it, and the first profile created becomes the admin. | `opengym` |  |  |
| [OpenProject](https://www.openproject.org/docs/) | A project management tool with work packages, Gantt charts, boards, time tracking and a wiki. This is the all-in-one image, with its database inside the same container. | `openproject` | project-management, issue-tracking |  |
| [osTicket](https://docs.osticket.com/en/latest/) | A widely used open-source support ticket system for teams handling customer requests. | `osticket` |  |  |
| [Outline](https://docs.getoutline.com) | A fast, structured team wiki and knowledge base with real-time collaborative editing. | `outline` |  |  |
| [PairDrop](https://github.com/schlagmichdoch/PairDrop) | An AirDrop-style app for sending files and messages between devices on the same network, from any browser. | `pairdrop` |  |  |
| [Paperless-ngx](https://docs.paperless-ngx.com) | Scan, index, and archive your paper documents into a searchable digital library. | `paperless-ngx` |  |  |
| [Papra](https://docs.papra.app/self-hosting/using-docker) | A document archive that stores, tags and searches your files. Runs in one container with SQLite. Create the first account on the sign up page. | `papra` |  |  |
| [Penpot](https://help.penpot.app) | An open-source design and prototyping platform, a self-hosted alternative to Figma. | `penpot` |  |  |
| [Pinry](https://docs.getpinry.com/) | A tiling image board for saving and sharing pins, self hosted. | `pinry` |  |  |
| [Plane](https://docs.plane.so/self-hosting/methods/docker-compose) | An open-source project management tool for tracking issues and cycles, an alternative to Linear and Jira. | `plane` |  |  |
| [Planka](https://docs.planka.cloud/docs/installation/docker/) | A Trello-style kanban board for visualizing and tracking work across a team. | `planka` |  |  |
| [Plik](https://github.com/root-gg/plik#readme) | A temporary file upload system with expiring, shareable links. | `plik` |  |  |
| [Poznote](https://github.com/timothepoznanski/poznote#readme) | A self-hosted note taking app with a rich editor, markdown, folders, tags, attachments and an API. Runs PHP with SQLite in one container and signs in with the username and password you set at install. | `poznote` |  |  |
| [Radicale](https://radicale.org/v3.html) | Calendar (CalDAV) and contacts (CardDAV) server. One user is created at first boot with a generated password (visible in the service environment settings, never on a process command line); it is stored as a SHA-512 hash in /var/lib/radicale/users and each user only sees their own collections. Add users by appending htpasswd lines to that file. | `radicale` |  |  |
| [Rallly](https://support.rallly.co/self-hosting/introduction) | Find a time that works for everyone with polls for scheduling meetings and events. | `rallly` |  |  |
| [Raneto](https://github.com/ryanlelek/Raneto) | A flat file knowledge base that renders a folder of Markdown files as a searchable wiki, packaged by the community maintainers. MIT licensed. Edit pages from the file volume or the built-in editor. | `raneto` |  |  |
| [Reactive Resume](https://docs.rxresu.me/) | A free resume builder with live preview, templates and PDF export, backed by Postgres. MIT licensed. Register an account on first open, uploads are stored on a local volume. | `reactive-resume` |  |  |
| [Readeck](https://readeck.org/en/docs/) | Save the readable content of web pages you want to keep, free of ads and clutter. | `readeck` |  |  |
| [Redmine](https://www.redmine.org/projects/redmine/wiki/Guide) | A mature project management and issue tracker with Gantt charts, wikis and time tracking, backed by Postgres. | `redmine` | project-management, issue-tracking |  |
| [Remark42](https://github.com/umputun/remark42) | A privacy friendly comment engine for blogs and static sites, with social login and anonymous comments. Comments are stored in a file database on a volume. | `remark42` |  |  |
| [RSSHub](https://docs.rsshub.app/deploy/) | Turns sites without a feed into RSS feeds, with thousands of ready-made routes (AGPL-3.0). The instance is open to anyone who can reach it, so restrict access. | `rsshub` |  |  |
| [Ryot](https://github.com/ignisda/ryot) | A self-hosted tracker for media, fitness, and other parts of life. | `ryot` |  |  |
| [Shaarli](https://shaarli.readthedocs.io/) | A minimalist personal bookmark manager, link sharer and microblog with no database. zlib licensed. On first open, the install page asks you to create the admin login. | `shaarli` |  |  |
| [Shiori](https://github.com/go-shiori/shiori/tree/master/docs) | A simple bookmark manager with offline archiving, built as a single Go binary. | `shiori` |  |  |
| [Shlink Web Client](https://shlink.io/documentation/shlink-web-client/) | The web interface for Shlink URL shortener servers. Static app: server addresses and API keys you add stay in your browser. | `shlink-web-client` |  |  |
| [SilverBullet](https://silverbullet.md) | A programmable, Markdown-based notes app you can extend with your own scripts and queries. | `silverbullet` |  |  |
| [SiYuan](https://github.com/siyuan-note/siyuan) | A privacy-first, self-hosted personal knowledge management app with block-based markdown notes. | `siyuan` |  |  |
| [Slash](https://github.com/yourselfhosted/slash) | A self-hosted link shortener and bookmark sharing platform with tags and full-text search. | `slash` |  |  |
| [Snapdrop](https://github.com/RobinLinus/snapdrop) | Local network file sharing in the browser, inspired by AirDrop. | `snapdrop` |  |  |
| [SparkyFitness](https://codewithcj.github.io/SparkyFitness/) | A fitness tracker for nutrition, exercise, and body measurements. | `sparkyfitness` |  |  |
| [Stirling PDF](https://docs.stirlingpdf.com) | A self-hosted, all-in-one toolkit for merging, splitting, converting, and editing PDFs. | `stirling-pdf` |  |  |
| [Super Productivity](https://github.com/johannesjo/super-productivity/wiki) | A to-do list and time tracker with timeboxing, project and task tracking, Jira and GitHub integration and a built-in pomodoro timer. The web app is static and keeps data in the browser, with optional sync. | `super-productivity` |  |  |
| [Tandoor Recipes](https://docs.tandoor.dev/install/docker/) | A recipe manager and meal planner with shopping lists and shared cookbooks. | `tandoor-recipes` |  |  |
| [Teable](https://help.teable.io/) | A spreadsheet-style visual database backed by real PostgreSQL, an Airtable alternative. | `teable` |  |  |
| [TimeTagger](https://timetagger.readthedocs.io) | A time tracker with an interactive timeline, tags, reports and a pomodoro style flow. Runs one Python container and stores records in SQLite on a named volume. Login uses a user and bcrypt hash from the install form. | `timetagger` |  |  |
| [Traggo](https://traggo.net/) | Self-hosted time tracking with tags instead of projects, a timeline and dashboards. Runs a single container with data on a volume. | `traggo` |  |  |
| [TriliumNext](https://github.com/TriliumNext/Trilium) | A hierarchical, self-hosted notebook for building a personal knowledge base, with full-text search. | `triliumnext` |  |  |
| [TriliumNext Notes](https://triliumnext.github.io/Docs/) | A hierarchical, self-hosted note-taking application built for large personal knowledge bases. | `trilium` |  |  |
| [Tududi](https://github.com/chrisvel/tududi) | A self-hosted task and project manager with areas, notes and recurring tasks. | `tududi` |  |  |
| [Twenty CRM](https://docs.twenty.com) | An open-source CRM you fully control, built to look and feel like a modern spreadsheet. | `twenty` |  |  |
| [Vert](https://github.com/vert-sh/vert) | A fast file converter for images, video, audio, and documents, processed entirely without a third-party upload. | `vert` |  |  |
| [Vikunja](https://vikunja.io/docs/) | An open-source task and project manager for teams that outgrew sticky notes. | `vikunja` |  |  |
| [Wallabag](https://doc.wallabag.org) | A read-it-later app that saves web articles in a clean, distraction-free format. | `wallabag` |  |  |
| [Wallabag with Postgres](https://doc.wallabag.org/) | A read it later app that saves web articles in a clean, distraction free format, with its data kept in a bundled Postgres database instead of SQLite. The default login is wallabag with the password wallabag, change it first. | `wallabag-postgres` |  |  |
| [WBO Whiteboard](https://github.com/lovasoa/whitebophir#readme) | A collaborative online whiteboard where many people draw at once on shared boards, with no account needed. Boards are saved as files in a named volume. | `wbo` |  |  |
| [Wekan](https://github.com/wekan/wekan/wiki) | An open-source Kanban board with swimlanes, checklists and webhooks, a self-hosted alternative to Trello. | `wekan` |  |  |
| [Wiki.js](https://docs.requarks.io) | A modern wiki with Markdown and visual editing, page permissions and full-text search, backed by Postgres. | `wikijs` | wiki, docs, knowledge-base |  |
| [WriteFreely](https://writefreely.org/docs) | A minimal blogging platform with a clean writing screen. Runs on SQLite with registration closed and federation off. | `writefreely` |  |  |
| [XWiki](https://www.xwiki.org/xwiki/bin/view/Documentation/) | Mature open source wiki and knowledge base with structured pages, permissions and extensions, backed by PostgreSQL. A setup wizard runs on the first visit. | `xwiki` |  |  |

## Security

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [2FAuth](https://docs.2fauth.app) | A web app to manage your two-factor authentication accounts and generate one-time codes. | `2fauth` |  |  |
| [Anubis](https://anubis.techaro.lol/) | A reverse proxy that makes clients pass a small proof of work before reaching your site, which blocks most scraper bots. Sits in front of one upstream you choose. The signing key is generated for you. | `anubis` |  |  |
| [Authelia](https://www.authelia.com/configuration/prologue/introduction/) | Single sign-on and two-factor portal. The admin user is created at first boot from a generated password (visible in the service environment settings, never on a process command line); more users go in /data/users.yml. Sessions are scoped to this portal's own host, so widen the cookie domain in /config/configuration.yml before protecting other apps. One-time codes are written to /data/notification.txt. | `authelia` | sso, auth, two-factor |  |
| [authentik](https://docs.goauthentik.io) | An identity provider and SSO platform with flows, policies, and support for OIDC, SAML, LDAP, and proxy auth. | `authentik` |  |  |
| [Cap](https://capjs.js.org/) | A lightweight, privacy-friendly proof-of-work CAPTCHA, an alternative to reCAPTCHA or hCaptcha. | `cap-captcha` |  |  |
| [Casdoor](https://casdoor.org/docs/overview) | A single sign-on and identity server with OAuth 2.0, OIDC and SAML, user management and a web console, backed by Postgres. | `casdoor` | sso, identity, oauth |  |
| [Cerbos](https://docs.cerbos.dev) | Stateless policy decision point for application permissions. Policies are YAML files in a named volume and applications ask it over HTTP or gRPC whether an action is allowed. | `cerbos` |  |  |
| [CrowdSec Local API](https://docs.crowdsec.net/) | Collaborative security engine run here as the local API that other agents and bouncers register with. The log reading agent and the online API are switched off. | `crowdsec` |  |  |
| [Cryptgeon](https://github.com/cupcakearmy/cryptgeon) | A self-destructing note and file sharing service inspired by PrivNote, with end-to-end encryption. | `cryptgeon` |  |  |
| [Dependency-Track](https://docs.dependencytrack.org/) | Tracks the components in your software from SBOM files and reports known vulnerabilities and license risks, backed by Postgres. | `dependency-track` | sbom, vulnerabilities, supply-chain, owasp |  |
| [Dex](https://dexidp.io/docs/) | OpenID Connect identity provider that fronts other identity sources. The install form carries config.yaml as an editable file, so it starts with a local database and the issuer address you choose. | `dex` |  |  |
| [Infisical](https://infisical.com/docs/self-hosting/overview) | An open-source secrets manager to centralize API keys, database credentials, and app config. | `infisical` |  |  |
| [Keycloak](https://www.keycloak.org/documentation) | An open-source identity and access management server with SSO, OAuth2, and SAML support. | `keycloak` |  |  |
| [Keycloak (Postgres)](https://www.keycloak.org/documentation) | Keycloak backed by Postgres instead of its default embedded database, for a real multi-instance setup. | `keycloak-postgres` |  |  |
| [lldap](https://github.com/lldap/lldap) | A lightweight LDAP server with a friendly web UI, built for homelab and small-team authentication. | `lldap` |  |  |
| [Logto](https://docs.logto.io) | Modern, developer-first customer identity: sign-in experiences, social login, and OIDC without the plumbing. | `logto` |  |  |
| [OAuth2 Proxy](https://oauth2-proxy.github.io/oauth2-proxy/) | Reverse proxy that puts an OAuth2 or OIDC login in front of any upstream. The install form carries oauth2-proxy.cfg as an editable file with a generated cookie secret, so it starts without extra flags. | `oauth2-proxy` |  |  |
| [One-Time Secret](https://docs.onetimesecret.com) | Share a password or API key through a link that self-destructs after the first view, backed by Redis. | `onetimesecret` |  |  |
| [OpenBao](https://openbao.org/docs/) | OpenBao, the open source secrets manager forked from Vault, with integrated Raft storage. It is reachable only from services in this project at openbao:8200 over plain HTTP and is not published on the host. | `openbao` |  |  |
| [OpenFGA](https://openfga.dev/docs) | Fine grained authorization server that answers whether a user may access an object, using relationship models. Runs on SQLite with an HTTP API protected by a generated preshared key. | `openfga` |  |  |
| [Passbolt](https://www.passbolt.com/docs) | An open-source password manager built for teams, compatible with the usual browser extensions. | `passbolt` |  |  |
| [Password Pusher](https://docs.pwpush.com/docs/self-hosted-configuration/) | Share passwords, notes and files through links that expire after a set number of views or days. Uses SQLite and keeps files on a volume. Anonymous pushes are allowed by default. | `password-pusher` |  |  |
| [Pocket ID](https://pocket-id.org/docs/setup/installation) | A simple, secure OIDC provider that authenticates with passkeys instead of passwords. | `pocket-id` |  |  |
| [PrivateBin](https://github.com/PrivateBin/PrivateBin/blob/master/doc/README.md) | A minimalist, encrypted pastebin where the server has zero knowledge of what you paste. | `privatebin` |  |  |
| [Step CA](https://github.com/smallstep/certificates) | A private certificate authority that issues and renews TLS and SSH certificates over ACME or a CLI. Apache-2.0 licensed. The CA password is generated for you and shown in the deployment variables. | `step-ca` |  |  |
| [SuperTokens](https://supertokens.com/docs/) | A self-hosted authentication backend with session management, social login, and passwordless, backed by Postgres. | `supertokens` |  |  |
| [Tinyauth](https://tinyauth.app/docs/getting-started) | A small login screen and forward-auth server that protects other apps behind your reverse proxy with username and password or OAuth. Runs on SQLite in one container. Users are set with a bcrypt hash in the install form. | `tinyauth` |  |  |
| [Vault](https://developer.hashicorp.com/vault/docs/deploy/run-container) | HashiCorp Vault for secrets storage, encryption as a service, and dynamic credentials, with integrated Raft storage. Vault is reachable only from services in this project at vault:8200 over plain HTTP and is not published on the host. It starts uninitialized and sealed: run vault operator init and vault operator unseal from the app console, keep the unseal keys and root token offline, and put a domain with HTTPS in front of it before anything outside this project talks to it. | `vault` |  |  |
| [Vaultwarden](https://github.com/dani-garcia/vaultwarden/wiki) | A lightweight, self-hosted password manager server compatible with the Bitwarden clients. | `vaultwarden` |  |  |
| [VoidAuth](https://voidauth.app/) | A self-hosted single sign-on and identity provider with OIDC, passkeys, user invitations and self-service profiles, backed by Postgres. Create the first admin from the invitation link printed in the container log. | `voidauth` |  |  |
| [Whoogle Search](https://github.com/benbusby/whoogle-search) | A privacy-focused front end for Google search results, with no tracking, ads, or JavaScript required. | `whoogle` |  |  |
| [Yopass](https://github.com/jhaals/yopass) | Share secrets and passwords through one-time, encrypted links. | `yopass` |  |  |
| [ZITADEL](https://zitadel.com/docs) | An identity and access management server with single sign on and OIDC. | `zitadel` |  |  |

## Starter Kits

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Background Worker + Redis Queue](https://redis.io/docs/latest/develop/data-types/lists/) | A worker process pulling jobs off a Redis-backed queue, the base shape for async job processing. | `worker-redis-queue-starter` |  |  |
| [FastAPI + PostgreSQL](https://fastapi.tiangolo.com/deployment/docker/) | A minimal Python HTTP service wired to a Postgres database, the reference pairing for a FastAPI backend. | `fastapi-postgres-starter` |  |  |
| [Next.js + PostgreSQL](https://nextjs.org/docs/app/building-your-application/deploying) | The SSR-plus-database pairing behind most Next.js apps, wired with a healthchecked Postgres. | `nextjs-postgres-starter` |  |  |
| [Nginx Reverse Proxy (Multi-Backend)](https://nginx.org/en/docs/http/ngx_http_proxy_module.html) | One Nginx entrypoint routing to two independent backend services, demonstrating depends_on across three services. | `nginx-multi-backend-starter` |  |  |
| [Node.js API + PostgreSQL](https://node-postgres.com/) | A minimal Node HTTP service wired to a Postgres database, the most common backend pairing. | `node-postgres-starter` |  |  |
| [Redis Cache Starter](https://redis.io/docs/latest/develop/connect/clients/) | A web service backed by a Redis cache, the cache-aside pattern most apps reach for first. | `redis-cache-starter` |  |  |
| [Static Site + API Backend](https://nginx.org/en/docs/) | A static frontend and a separate API service deployed together, the split most SPAs actually run. | `static-site-api-starter` |  |  |

## Storage

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [AList](https://github.com/AlistGo/alist) | A file list program that puts many storage backends, such as local disks, S3 buckets and cloud drives, behind one web page with search and previews. Keeps its settings in one volume. | `alist` |  |  |
| [Chibisafe](https://chibisafe.app/docs/intro) | A file vault for uploading and sharing files from the cloud. | `chibisafe` |  |  |
| [Cloudreve](https://docs.cloudreve.org/) | A self-hosted file management and sharing system with multiple storage backends. | `cloudreve` |  |  |
| [copyparty](https://github.com/9001/copyparty) | A portable file server with resumable uploads, a media player, and search, in a single small image. | `copyparty` |  |  |
| [Dufs](https://github.com/sigoden/dufs) | A tiny file server with uploads, downloads, search and WebDAV over one login. Apache-2.0 licensed. The admin password is generated for you. | `dufs` |  |  |
| [Duplicati](https://duplicati.readthedocs.io) | Scheduled, encrypted backups of your files to local storage, network shares, or cloud storage. | `duplicati` |  |  |
| [File Browser](https://filebrowser.org) | A simple web UI for browsing, uploading, and sharing files from your own storage. | `filebrowser` |  |  |
| [FileBrowser Quantum](https://github.com/gtsteffaniak/filebrowser/wiki) | A web file manager with a fast index, search, sharing links and per-user access. Apache-2.0 fork of FileBrowser. Runs in one container; the admin password is generated and shown in the service environment settings. | `filebrowser-quantum` |  |  |
| [FileGator](https://github.com/filegator/filegator/blob/main/docs/content/docker.md) | A web file manager for uploading, sharing and organising files on a volume, with user accounts and permissions. The admin password is generated for you. | `filegator` |  |  |
| [FileRise](https://github.com/error311/FileRise/wiki) | A web file manager with uploads, sharing and user accounts, keeping files and settings on volumes. You create the admin account on first open. | `filerise` |  |  |
| [Garage](https://garagehq.deuxfleurs.fr/documentation/quick-start/) | A lightweight S3 compatible object store built for small self-hosted setups. This template runs one node that configures its own layout, with the S3 API, a bucket web endpoint and an admin API. | `garage` |  |  |
| [Gokapi](https://gokapi.readthedocs.io) | A lightweight self-hosted file sharing server with expiring download links. | `gokapi` |  |  |
| [Kopia](https://kopia.io/docs/installation/#quick-setup-using-docker) | Fast, incremental, encrypted backups to a repository, driven from a web UI instead of a cron script. | `kopia` |  |  |
| [MinIO](https://min.io/docs/minio/linux/index.html) | S3-compatible object storage with a web console. Needs a MinIO licence key. | `minio` |  |  |
| [miniserve](https://github.com/svenstaro/miniserve) | A small file server with a web page for browsing, uploading and creating folders on a volume. It is protected by a generated password. | `miniserve` |  |  |
| [Nextcloud with Postgres and Redis](https://docs.nextcloud.com/server/latest/admin_manual/installation/) | Nextcloud file sync, sharing and collaboration on the official image with a bundled Postgres database and a Redis cache for file locking. The admin account is created on first start with the generated password. | `nextcloud-postgres` | files, cloud-storage, collaboration |  |
| [OpenList](https://doc.oplist.org) | A file list program that mounts many storage providers (local disks, S3, WebDAV, cloud drives) behind one web UI with sharing and WebDAV. Keeps its config and database in a named volume. The generated admin password is printed in the container log on first start. | `openlist` |  |  |
| [ownCloud](https://doc.owncloud.com/server/) | The classic self-hosted file sync and share platform, with MariaDB and Redis for metadata and locking. | `owncloud` |  |  |
| [ownCloud Infinite Scale](https://doc.owncloud.com/ocis/next/) | File sync and share platform in one binary with spaces, search and a modern web UI. Initializes its own config and a generated admin password on first start. | `ocis` |  |  |
| [Palmr](https://palmr.kyantech.com.br/docs/3.0-beta) | A self-hosted file sharing app. Upload files, create share links and keep the files on your own disk. Runs as one container with local file storage and no S3 bucket. | `palmr` |  |  |
| [PicoShare](https://github.com/mtlynch/picoshare#readme) | Minimalist file sharing service for sending large files by link with an optional expiry. A generated shared secret protects the upload page. | `picoshare` |  |  |
| [Pingvin Share](https://github.com/stonith404/pingvin-share) | A self-hosted, ad-free alternative to WeTransfer for sending files with expiring links. | `pingvin-share` |  |  |
| [ProjectSend](https://docs.projectsend.org) | A client file sharing portal where you upload files for named clients and groups. | `projectsend` |  |  |
| [RustFS](https://docs.rustfs.com/) | An S3-compatible object storage server written in Rust, with a web console. One container serves the S3 API on port 9000 and the console on port 9001. Access and secret keys are generated at install time. | `rustfs` |  |  |
| [Seafile](https://manual.seafile.com) | Self-hosted file sync and share with real file-level versioning and client-side encryption options. | `seafile` |  |  |
| [SeaweedFS](https://github.com/seaweedfs/seaweedfs/wiki) | A distributed file and object store with an S3 gateway, built for billions of small files. | `seaweedfs` |  |  |
| [SFTPGo](https://docs.sftpgo.com/latest/) | An SFTP, FTP/S, and WebDAV server with a web admin UI and per-user storage backends. | `sftpgo` |  |  |
| [Syncthing](https://docs.syncthing.net) | Continuous, peer-to-peer file synchronization between your own devices, no cloud in between. | `syncthing` |  |  |
| [transfer.sh](https://github.com/dutchcoders/transfer.sh) | Upload files from the command line or the browser and share the download link. Files are stored on a volume, and uploading needs the generated password. | `transfer-sh` |  |  |
| [tusd](https://tus.github.io/tusd/) | The reference server for the tus resumable upload protocol, storing files on a volume. It has no login, so anyone who can reach it can upload. | `tusd` |  |  |
| [Versity Gateway](https://github.com/versity/versitygw/wiki) | S3 compatible gateway that serves a directory on disk as object storage, with a built in web console. Objects stay ordinary files in a named volume. | `versitygw` |  |  |
| [WebDAV Server](https://github.com/hacdias/webdav#readme) | Small standalone WebDAV server with per user permissions. The install form carries config.yml as an editable file and a generated admin password. | `webdav` |  |  |
| [Zipline](https://zipline.diced.sh/docs) | A self-hosted file and screenshot host with a share-first upload flow and its own URL shortener. | `zipline` |  |  |

## Backups

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Backrest](https://garethgeorge.github.io/backrest/) | A web UI for restic backups with scheduled snapshots, retention policies and restore browsing (GPL-3.0). Create the admin user on first visit, before exposing the address publicly. | `backrest` |  |  |
| [Portabase](https://portabase.io/docs) | Schedules database backups and restores through agents you run next to each database. Runs the dashboard with its own PostgreSQL. The first account to sign up becomes the admin. | `portabase` |  |  |
| [rclone](https://rclone.org/gui/) | The rclone remote control web GUI for managing and syncing files across dozens of cloud storage providers. | `rclone` |  |  |

## Database

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [rqlite](https://rqlite.io/docs/) | A lightweight, distributed relational database built on SQLite. | `rqlite` |  |  |

## Databases

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Dgraph](https://dgraph.io/docs) | A distributed graph database with a GraphQL-native API. | `dgraph` |  |  |
| [Dolt](https://docs.dolthub.com/sql-reference/server/docker) | A MySQL compatible SQL database with Git style version control: branch, merge, diff and clone tables. Runs the SQL server with data in a named volume. Connect with any MySQL client as root using the generated password. | `dolt` |  |  |
| [DragonflyDB](https://www.dragonflydb.io/docs) | A multi-threaded, Redis and Memcached compatible in-memory data store. | `dragonfly` |  |  |
| [Electric](https://electric-sql.com/docs) | A sync engine that streams subsets of a Postgres database to web and mobile clients over HTTP, so apps can read local first. Runs with a bundled Postgres that has logical replication turned on. | `electric` |  |  |
| [Garnet](https://microsoft.github.io/garnet/docs) | A cache store from Microsoft that speaks the Redis protocol, with data persisted to a volume. A generated password is required to connect. | `garnet` |  |  |
| [GreptimeDB](https://docs.greptime.com/getting-started/installation/greptimedb-standalone/) | A time series database for metrics, logs and traces with SQL, PromQL and OpenTelemetry ingest. This runs a single standalone node with no login on the HTTP port. | `greptimedb` |  |  |
| [immudb](https://docs.immudb.io) | Append only database that can prove records were never altered, with a web console. Data lives in a named volume and the admin password is generated at install. | `immudb` |  |  |
| [Lakekeeper](https://docs.lakekeeper.io) | An Apache Iceberg REST catalog with a web page, backed by Postgres. You bring the S3 compatible storage for the table data. A login sits in front of the public address. | `lakekeeper` | iceberg, lakehouse, catalog |  |
| [LibreDB Studio](https://github.com/libredb/libredb-studio) | A browser based SQL and NoSQL client for PostgreSQL, MySQL, MongoDB, Redis and more, with a query editor, schema explorer and saved connections. MIT licensed. The admin password and session secret are generated for you and shown in the deployment variables. | `libredb-studio` |  |  |
| [Memgraph](https://memgraph.com/docs) | An in-memory graph database that speaks Cypher over the Bolt protocol. | `memgraph` |  |  |
| [ParadeDB](https://docs.paradedb.com/deploy/self-hosted/docker) | Postgres with built-in full text search (BM25) and analytics, an Elasticsearch alternative that stays inside your database. Runs one Postgres container with data in a named volume. | `paradedb` |  |  |
| [Redis Stack Server](https://redis.io/docs/latest/operate/oss_and_stack) | Redis with JSON, search, time series and probabilistic modules built in. | `redis-stack` |  |  |

## Mail

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Bichon](https://github.com/rustmailer/bichon#readme) | An email archiving server that syncs mailboxes over IMAP, stores messages locally with full text search and exports them. One Rust container with data in a named volume. Sign in with the account shown in the first run steps. | `bichon` |  |  |
| [MailDev](https://maildev.github.io/maildev/) | A local SMTP server that catches outgoing mail and shows it in a web inbox, for testing mail from your apps. Mail sent to maildev:1025 from other services in this project appears in the web page and is never delivered. | `maildev` |  |  |
| [SnappyMail](https://snappymail.eu/) | A fast, light webmail client that connects to your IMAP and SMTP servers. | `snappymail` |  |  |

## Networking

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [Blocky](https://0xerr0r.github.io/blocky/) | DNS proxy and ad blocker with caching and conditional forwarding. The install form carries config.yml as an editable file, so it starts with a small denylist and public upstream resolvers. | `blocky` |  |  |
| [CoreDNS](https://coredns.io/manual/toc/) | Plugin based DNS server on the official image. The install form carries the Corefile as an editable file, so it starts as a caching forwarder with health and readiness endpoints. | `coredns` |  |  |
| [DDNS Updater](https://github.com/qdm12/ddns-updater) | Keeps DNS records pointed at your changing public IP for many providers, with a small web page showing each record's status. The install form carries config.json as an editable file, so you add your providers there. | `ddns-updater` |  |  |
| [MyIP](https://github.com/jason5ng32/MyIP/blob/main/README.md) | An IP and network toolbox with address lookup, DNS leak, WebRTC, speed and reachability tests. One stateless container with no login. | `myip` |  |  |
| [Netronome](https://netrono.me) | Scheduled network speed tests with iperf3, LibreSpeed and Speedtest servers, plus latency and packet loss monitoring with charts. Uses SQLite. The first visitor creates the account. | `netronome` |  |  |
| [Syncthing Discovery Server](https://docs.syncthing.net/users/stdiscosrv.html) | Private global discovery server that lets your Syncthing devices find each other without the public one. Plain HTTP mode, meant to sit behind your own TLS proxy. | `syncthing-discovery` |  |  |
| [Syncthing Relay Server](https://docs.syncthing.net/users/strelaysrv.html) | Private relay server that carries Syncthing traffic between devices that cannot connect directly. Exposes a small status page. | `syncthing-relay` |  |  |
| [UpSnap](https://github.com/seriousm4x/UpSnap/wiki) | Web dashboard to wake, shut down and ping devices on your network, with scheduled wake ups and per device ports. | `upsnap` |  |  |
| [Whoami](https://github.com/traefik/whoami#readme) | A tiny web server that prints the request it received, for checking domains, TLS and proxy headers. It has no login and stores nothing. | `whoami` |  |  |
| [WireGuard Easy](https://wg-easy.github.io/wg-easy/latest/) | A WireGuard VPN server with a web UI for managing clients. | `wg-easy` |  |  |

## Social

| Template | Slogan | ID | Tags | Notes |
| --- | --- | --- | --- | --- |
| [GoToSocial](https://docs.gotosocial.org) | A lightweight ActivityPub social network server with Mastodon-compatible clients. | `gotosocial` |  |  |

{/* END GENERATED CATALOG TABLE */}

## Not verified

Every entry here passed the same structural checks the rest of the catalog gets (`internal/catalog/catalog_test.go`: Compose parse, schema validation, `ToDesiredServices` expansion). That is not the same as a live deploy. Beyond the seven `Starter Kits` templates, this catalog has not been audited entry-by-entry against a running Docker daemon as part of writing this page; treat an entry you haven't personally deployed yet as unverified until you have.

## See also

- [Templates and registry](/templates-and-registry) - how a template deploy actually works, the API/CLI/UI surface, custom templates
- [Starter kit templates](/templates) - the seven `Starter Kits` entries in depth
- [Template status](/templates-status) - measured pass rate from the local smoke run
- [Deploying apps](/deploying-apps) - using templates from the dashboard or CLI
- [ADR 015: Service template catalog reversal](https://github.com/glincker/levelrail/blob/main/adr/015-service-template-catalog-reversal.md) - why this catalog exists at all

## Verified templates

Templates that came up healthy in the last live smoke run (see [template status](/templates-status)) carry a Verified badge in the dashboard, a `verified` field in `GET /api/v1/service-templates`, and show up under `levelrail-cli templates list --verified`. The dashboard has a "Verified only" filter on the templates page.

## License, trust and verification

The same facts the public catalog shows are part of every template in your own Levelrail, in the dashboard, the CLI and the API.

- **License**: the SPDX id and its class (permissive, copyleft, network-copyleft, source-available, proprietary). A template with no recorded license shows nothing, never a guess.
- **Trust**: `listed`, `verified` or `verified_signed`. Verified means the smoke run passed for the exact image tag pinned in the template, on the architectures it names. It carries no date.
- **Architectures**: `tested` (a recorded passing run), `published` (every image lists it), `absent` or `unknown`.
- **Deprecated**: the entry stays listed and installable, with the reason and, when there is one, a link to the replacement.

`GET /api/v1/service-templates` returns these as optional fields (`license`, `listing`, `trust`, `verification`, `arch`, `status`, `status_reason`, `replaced_by`) and accepts the filters `license_class`, `verified=true`, `arch` (amd64 or arm64) and `include_deprecated=false`. Nothing is hidden unless you ask. In the CLI, `levelrail-cli templates list --license-class permissive --arch arm64` filters the same way, and `templates get <id>` prints the license, trust, verification and any deprecation notice. The dashboard templates page has matching badges and a license and architecture filter.

Two more optional fields: `needs_domain` is true for a template reached only through a domain (it declares one and publishes no host port), so it does not work on a bare IP, and `updated_at` is the date (YYYY-MM-DD) its files last changed. The list accepts `needs_domain=true|false`; the CLI equivalent is `levelrail-cli templates list --needs-domain true|false`, and the table gains DOMAIN and UPDATED columns. The dashboard shows a "Needs domain" badge, an "Updated" date and a reachability filter ("Works on an IP").

Manifest templates may carry `tags`: up to 6 lowercase slugs of at most 24 characters (letters, digits and single dashes). `GET /api/v1/service-templates` returns them as `tags` and accepts `tag=<slug>` to keep one tag; the CLI equivalents are `levelrail-cli templates list --tag <slug>` and `templates search`, which also matches tags. The dashboard searches tags, shows them as chips on each card and offers a tag filter.

## Added 2026-10-27

New templates, each booted under the platform's hardening flags (cap-drop ALL, no-new-privileges, pids limit) with a working health or login check:

- **AI**: `crawl4ai` (every API call except `/health` needs the generated token as a Bearer header), `open-notebook` (sets `API_URL` from the platform domain, so the UI works behind one public port).
- **Backups**: `backrest` (GPL-3.0). It has no login until you create the admin user on first visit, so do that before exposing the address.
- **Infrastructure**: `headscale` (no UDP, so clients relay over HTTPS).
- **Productivity**: `rsshub` (AGPL-3.0) has no access key, so restrict who can reach it; `archivebox` (MIT) creates its admin account from the generated credentials on first start.
- **Security**: `authelia`, with the admin password generated at first boot.

## Deploy link for your README

Link to `https://YOUR-INSTANCE/templates?deploy=<template-id>` to land a visitor on that template's deploy page on their own instance. An unknown id shows a not-found page with a link back to the catalog.
