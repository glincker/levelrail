package catalog

// catalogBatch3Templates is a fourth wave of the Coolify-catalog import
// (ADR 015), picked from genuine gaps against the catalog shipped so
// far. Dropped: garage/soju/opnform (bind-mounted config), plunk/
// usesend (AWS SES creds with no default), traccar (bind-mounted JDBC
// config), mixpost (boots fine, but takes over 5 minutes to migrate
// and start), and slugs already shipped under a different ID
// (docuseal, joomla, drupal, label-studio, Postgres Gitea/Forgejo/
// Keycloak, pocket-id, vikunja, outline, paperless, freshrss, n8n).
func catalogBatch3Templates() []Template {
	return []Template{
		{
			ID:                     "sure",
			Name:                   "Sure",
			Slogan:                 "A privacy-first personal finance app for tracking net worth, budgets, and investments across every account.",
			Category:               "Finance",
			DocumentationURL:       "https://github.com/we-promise/sure",
			RecommendedMemoryBytes: 1073741824, // 1024Mi
			Compose: `services:
  web:
    image: ghcr.io/we-promise/sure:0.6.7
    ports: ["3000:3000"]
    environment:
      APP_DOMAIN: ${SERVICE_FQDN_SURE:-localhost:3000}
      SECRET_KEY_BASE: $SERVICE_BASE64_64_SURE
      POSTGRES_USER: sure
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_POSTGRESQL
      POSTGRES_DB: sure
      REDIS_URL: redis://valkey:6379
      DB_HOST: postgresql
      DB_PORT: "5432"
      SELF_HOSTED: "true"
      RAILS_FORCE_SSL: "false"
      RAILS_ASSUME_SSL: "false"
      ONBOARDING_STATE: open
    volumes:
      - sure_app_storage:/rails/storage
    depends_on: [postgresql, valkey]
    healthcheck:
      test: ["CMD", "curl", "-f", "http://127.0.0.1:3000"]
      interval: 15s
      timeout: 20s
      retries: 5
      start_period: 20s
  worker:
    image: ghcr.io/we-promise/sure:0.6.7
    command: ["bundle", "exec", "sidekiq"]
    environment:
      SECRET_KEY_BASE: $SERVICE_BASE64_64_SURE
      POSTGRES_USER: sure
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_POSTGRESQL
      POSTGRES_DB: sure
      REDIS_URL: redis://valkey:6379
      DB_HOST: postgresql
      DB_PORT: "5432"
      SELF_HOSTED: "true"
    volumes:
      - sure_app_storage:/rails/storage
    depends_on: [postgresql, valkey]
  postgresql:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: sure
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_POSTGRESQL
      POSTGRES_DB: sure
    volumes:
      - sure_postgresql_data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U sure -d sure"]
      interval: 5s
      timeout: 20s
      retries: 10
  valkey:
    image: valkey/valkey:8-alpine
    command: ["valkey-server", "--appendonly", "yes"]
    volumes:
      - sure_valkey_data:/data
    healthcheck:
      test: ["CMD-SHELL", "valkey-cli ping | grep -q PONG"]
      interval: 5s
      timeout: 5s
      retries: 5
volumes:
  sure_app_storage:
    x-levelrail-shared: true
  sure_postgresql_data:
  sure_valkey_data:
`,
		},
		{
			ID:                     "vert",
			Name:                   "Vert",
			Slogan:                 "A fast file converter for images, video, audio, and documents, processed entirely without a third-party upload.",
			Category:               "Productivity",
			DocumentationURL:       "https://github.com/vert-sh/vert",
			RecommendedMemoryBytes: 134217728, // 128Mi
			// Only published under a rolling :latest tag upstream.
			Compose: `services:
  vert:
    image: ghcr.io/vert-sh/vert:latest
    ports: ["80:80"]
    environment:
      PUB_VERT_URL: ${SERVICE_URL_VERT:-http://localhost:80}
      PUB_HOSTNAME: ${SERVICE_FQDN_VERT:-localhost}
      PUB_PORT: "80"
      PUB_ENV: production
    healthcheck:
      test: ["CMD-SHELL", "wget -qO- http://127.0.0.1:80/ || exit 1"]
      interval: 10s
      timeout: 5s
      retries: 10
      start_period: 10s
`,
		},
		{
			ID:                     "organizr",
			Name:                   "Organizr",
			Slogan:                 "A unified homepage and tabbed dashboard for linking every self-hosted app behind one interface.",
			Category:               "Dashboard",
			DocumentationURL:       "https://docs.organizr.app/",
			RecommendedMemoryBytes: 134217728, // 128Mi
			Compose: `services:
  organizr:
    image: organizr/organizr:latest
    ports: ["80:80"]
    environment:
      branch: v2-master
    volumes:
      - organizr_data:/config
    healthcheck:
      test: ["CMD-SHELL", "curl -sf http://127.0.0.1:80 || exit 1"]
      interval: 10s
      timeout: 5s
      retries: 10
`,
		},
		{
			ID:                     "ollama-open-webui",
			Name:                   "Ollama + Open WebUI",
			Slogan:                 "A local LLM runtime paired with a ChatGPT-style web interface, for running open models on your own hardware.",
			Category:               "AI",
			DocumentationURL:       "https://docs.openwebui.com/",
			RecommendedMemoryBytes: 2147483648, // 2048Mi
			Compose: `services:
  ollama-api:
    image: ollama/ollama:latest
    volumes:
      - ollama_data:/root/.ollama
    healthcheck:
      test: ["CMD", "ollama", "list"]
      interval: 5s
      timeout: 30s
      retries: 10
  open-webui:
    image: ghcr.io/open-webui/open-webui:main
    ports: ["8080:8080"]
    environment:
      OLLAMA_BASE_URL: http://ollama-api:11434
    volumes:
      - open_webui_data:/app/backend/data
    depends_on: [ollama-api]
    healthcheck:
      test: ["CMD", "curl", "-f", "http://127.0.0.1:8080"]
      interval: 5s
      timeout: 30s
      retries: 10
`,
		},
		{ //nolint:gosec // SECRET_KEY_BASE below is a compose magic-var token, not a real credential
			ID:                     "campfire",
			Name:                   "Campfire",
			Slogan:                 "Basecamp's open-source group chat app: rooms, direct messages, and file sharing, self-hosted as one container.",
			Category:               "Communication",
			DocumentationURL:       "https://github.com/basecamp/once-campfire",
			RecommendedMemoryBytes: 268435456, // 256Mi
			// Only published under a rolling "main" tag upstream, no
			// versioned release yet.
			Compose: `services:
  campfire:
    image: ghcr.io/basecamp/once-campfire:main
    ports: ["80:80"]
    environment:
      SECRET_KEY_BASE: $SERVICE_BASE64_64_CAMPFIRE
      DISABLE_SSL: "true"
      SSL_DOMAIN: "false"
      SKIP_TELEMETRY: "true"
    volumes:
      - campfire_storage:/rails/storage
    healthcheck:
      test: ["CMD", "curl", "-f", "http://127.0.0.1/up"]
      interval: 10s
      timeout: 5s
      retries: 5
      start_period: 15s
`,
		},
		{ //nolint:gosec // POSTGRES_PASSWORD below is a compose magic-var token, not a real credential
			ID:                     "supertokens",
			Name:                   "SuperTokens",
			Slogan:                 "A self-hosted authentication backend with session management, social login, and passwordless, backed by Postgres.",
			Category:               "Security",
			DocumentationURL:       "https://supertokens.com/docs/",
			RecommendedMemoryBytes: 268435456, // 256Mi
			// No curl/wget in this image; GET /hello via a raw /dev/tcp
			// connection is the documented check, so it has no HTTP-probe
			// translation here (see catalog_test.go's tcpOnlyTemplates).
			Compose: `services:
  supertokens:
    image: registry.supertokens.io/supertokens/supertokens-postgresql:latest
    ports: ["3567:3567"]
    environment:
      API_KEYS: $SERVICE_HEX_32_APIKEYS
      POSTGRESQL_CONNECTION_URI: postgresql://supertokens:$SERVICE_PASSWORD_POSTGRESQL@postgres:5432/supertokens
    depends_on: [postgres]
    healthcheck:
      test: ["CMD-SHELL", "bash -c 'exec 3<>/dev/tcp/127.0.0.1/3567 && echo -e \"GET /hello HTTP/1.1\\r\\nhost: 127.0.0.1:3567\\r\\nConnection: close\\r\\n\\r\\n\" >&3 && cat <&3 | grep \"Hello\"'"]
      interval: 10s
      timeout: 5s
      retries: 5
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: supertokens
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_POSTGRESQL
      POSTGRES_DB: supertokens
    volumes:
      - supertokens_postgres_data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U supertokens -d supertokens"]
      interval: 5s
      timeout: 5s
      retries: 10
`,
		},
		{
			ID:                     "goatcounter",
			Name:                   "GoatCounter",
			Slogan:                 "A privacy-friendly, open-source web analytics platform that never tracks individual visitors.",
			Category:               "Analytics",
			DocumentationURL:       "https://www.goatcounter.com/help",
			RecommendedMemoryBytes: 134217728, // 128Mi
			Compose: `services:
  goatcounter:
    image: arp242/goatcounter:2.7
    ports: ["8080:8080"]
    volumes:
      - goatcounter_data:/home/goatcounter/goatcounter-data
    healthcheck:
      test: ["CMD-SHELL", "wget -qO- http://127.0.0.1:8080/status >/dev/null 2>&1 || exit 1"]
      interval: 10s
      timeout: 5s
      retries: 10
`,
		},
		{ //nolint:gosec // POSTGRES_PASSWORD below is a compose magic-var token, not a real credential
			ID:                     "nodebb",
			Name:                   "NodeBB",
			Slogan:                 "A modern forum platform with real-time discussions, SSO, and a plugin ecosystem, backed by Postgres.",
			Category:               "Communication",
			DocumentationURL:       "https://docs.nodebb.org/",
			RecommendedMemoryBytes: 536870912, // 512Mi
			// No curl/wget in this image; a raw /dev/tcp connect is the
			// documented check, so it has no HTTP-probe translation here
			// (see catalog_test.go's tcpOnlyTemplates). The setup.json this
			// writes at container start is NodeBB's own documented
			// non-interactive config path; $POSTGRES_PASSWORD is this
			// service's own real env var (set below), expanded by the
			// shell at container start, not a magic-var token.
			Compose: `services:
  nodebb:
    image: ghcr.io/nodebb/nodebb:latest
    ports: ["4567:4567"]
    environment:
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_POSTGRES
    volumes:
      - nodebb_build:/usr/src/app/build
      - nodebb_uploads:/usr/src/app/public/uploads
      - nodebb_config:/opt/config
    command:
      - /bin/sh
      - -c
      - |
        cat > /usr/src/app/setup.json <<EOF
        {
            "defaults": {
                "postgres": {
                    "host": "postgres",
                    "port": 5432,
                    "database": "nodebb",
                    "username": "nodebb",
                    "password": "$POSTGRES_PASSWORD"
                }
            }
        }
        EOF
        exec tini -- entrypoint.sh
    depends_on: [postgres]
    healthcheck:
      test: ["CMD-SHELL", "bash -c ':> /dev/tcp/127.0.0.1/4567' || exit 1"]
      interval: 10s
      timeout: 5s
      retries: 10
      start_period: 30s
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: nodebb
      POSTGRES_PASSWORD: $SERVICE_PASSWORD_POSTGRES
      POSTGRES_DB: nodebb
    volumes:
      - nodebb_postgres_data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U nodebb -d nodebb"]
      interval: 5s
      timeout: 5s
      retries: 10
`,
		},
		{ //nolint:gosec // SECRET_KEY/MYSQL_PASSWORD below are compose magic-var tokens, not real credentials
			ID:                     "bugsink",
			Name:                   "Bugsink",
			Slogan:                 "A self-hosted, lightweight error tracking server with a Sentry-compatible SDK ingestion API.",
			Category:               "Monitoring",
			DocumentationURL:       "https://www.bugsink.com/docs/",
			RecommendedMemoryBytes: 536870912, // 512Mi
			Compose: `services:
  web:
    image: bugsink/bugsink:2.7.3
    ports: ["8000:8000"]
    environment:
      SECRET_KEY: $SERVICE_PASSWORD_64_SECRETKEY
      CREATE_SUPERUSER: admin@example.com:$SERVICE_PASSWORD_BUGSINKADMIN
      BASE_URL: ${SERVICE_URL_BUGSINK:-http://localhost:8000}
      DATABASE_URL: mysql://bugsink:$SERVICE_PASSWORD_BUGSINK@mysql:3306/bugsink
      BEHIND_HTTPS_PROXY: "True"
    depends_on:
      mysql:
        condition: service_healthy
    healthcheck:
      test: ["CMD", "python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/health/ready')"]
      interval: 5s
      timeout: 20s
      retries: 10
  mysql:
    image: mysql:8.4
    environment:
      MYSQL_ROOT_PASSWORD: $SERVICE_PASSWORD_ROOT
      MYSQL_DATABASE: bugsink
      MYSQL_USER: bugsink
      MYSQL_PASSWORD: $SERVICE_PASSWORD_BUGSINK
    volumes:
      - bugsink_mysql_data:/var/lib/mysql
    healthcheck:
      test: ["CMD", "mysqladmin", "ping", "-h", "127.0.0.1"]
      interval: 5s
      timeout: 20s
      retries: 10
`,
		},
		{
			ID:                     "termix",
			Name:                   "Termix",
			Slogan:                 "A web-based SSH, RDP, and VNC terminal manager for organizing and connecting to every server from one dashboard.",
			Category:               "Developer Tools",
			DocumentationURL:       "https://github.com/LukeGus/Termix",
			RecommendedMemoryBytes: 268435456, // 256Mi
			Compose: `services:
  termix:
    image: ghcr.io/lukegus/termix:2.6.1
    ports: ["8080:8080"]
    environment:
      PORT: "8080"
      GUACD_HOST: guacd
      GUACD_RECORDING_PATH: /termix-data/session_recordings/guacamole
    volumes:
      - termix_data:/app/data
    depends_on: [guacd]
    healthcheck:
      test: ["CMD-SHELL", "wget -qO- http://127.0.0.1:8080/ || exit 1"]
      interval: 10s
      timeout: 5s
      retries: 10
      start_period: 15s
  guacd:
    image: guacamole/guacd:1.6.0
`,
		},
	}
}
