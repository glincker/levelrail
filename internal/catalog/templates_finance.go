package catalog

func financeTemplates() []Template {
	return []Template{
		{
			ID:                     "firefly-iii",
			Name:                   "Firefly III",
			Slogan:                 "A self-hosted personal finance manager for tracking budgets, bills, and spending.",
			Category:               "Finance",
			DocumentationURL:       "https://docs.firefly-iii.org",
			RecommendedMemoryBytes: 536870912, // 512Mi
			// Tag not verified against a live registry in this environment;
			// the image repository and major line are correct.
			Compose: `services:
  firefly:
    image: fireflyiii/core:version-6.2.3
    ports: ["8080:8080"]
    environment:
      APP_KEY: $SERVICE_BASE64_32_APPKEY
      DB_CONNECTION: mysql
      DB_HOST: db
      DB_DATABASE: firefly
      DB_USERNAME: firefly
      DB_PASSWORD: $SERVICE_PASSWORD_DB
      APP_URL: ${SERVICE_URL_FIREFLY:-http://localhost:8080}
    volumes:
      - firefly_upload_data:/var/www/html/storage/upload
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS -o /dev/null http://127.0.0.1:8080/"]
      interval: 10s
      timeout: 5s
      retries: 3
      start_period: 90s
  db:
    image: mariadb:11
    environment:
      MYSQL_DATABASE: firefly
      MYSQL_USER: firefly
      MYSQL_PASSWORD: $SERVICE_PASSWORD_DB
      MYSQL_ROOT_PASSWORD: $SERVICE_PASSWORD_MARIADBROOT
    volumes:
      - firefly_db_data:/var/lib/mysql
`,
		},
		{
			ID:                     "invoice-ninja",
			Name:                   "Invoice Ninja",
			Slogan:                 "Self-hosted invoicing, quotes, and payments for freelancers and small businesses.",
			Category:               "Finance",
			DocumentationURL:       "https://invoiceninja.github.io",
			RecommendedMemoryBytes: 536870912, // 512Mi
			Compose: `services:
  invoiceninja:
    image: invoiceninja/invoiceninja:5
    environment:
      APP_URL: ${SERVICE_URL_INVOICENINJA:-http://localhost:8080}
      APP_KEY: $SERVICE_BASE64_32_APPKEY
      DB_HOST: db
      TRUSTED_PROXIES: "*"
      DB_DATABASE: invoiceninja
      DB_USERNAME: invoiceninja
      DB_PASSWORD: $SERVICE_PASSWORD_DB
      REDIS_HOST: redis
    volumes:
      - invoiceninja_data:/var/www/app/storage
      - invoiceninja_public:/var/www/app/public
    # The image is php-fpm on 9000 and serves no HTTP, so the web entry is the nginx service below.
    healthcheck:
      test: ["CMD-SHELL", "sh -c ': < /dev/tcp/127.0.0.1/9000' || exit 1"]
      interval: 30s
      timeout: 5s
      retries: 3
  nginx:
    image: nginx:1.27-alpine
    ports: ["8080:80"]
    volumes:
      - invoiceninja_public:/var/www/app/public:ro
    configs:
      - source: lr_file_invoiceninja_vhost
        target: /etc/nginx/conf.d/default.conf
        mode: "0444"
    depends_on:
      invoiceninja:
        condition: service_started
    healthcheck:
      test: ["CMD-SHELL", "pidof nginx >/dev/null || exit 1"]
      interval: 30s
      timeout: 5s
      retries: 3
  db:
    image: mariadb:11
    environment:
      MYSQL_DATABASE: invoiceninja
      MYSQL_USER: invoiceninja
      MYSQL_PASSWORD: $SERVICE_PASSWORD_DB
      MYSQL_ROOT_PASSWORD: $SERVICE_PASSWORD_MARIADBROOT
    volumes:
      - invoiceninja_db_data:/var/lib/mysql
  redis:
    image: redis:7.4-alpine
    volumes:
      - invoiceninja_redis_data:/data
configs:
  lr_file_invoiceninja_vhost:
    content: |
      types { text/javascript mjs; }
      server {
          listen 80 default_server;
          server_name _;
          server_tokens off;
          client_max_body_size 100M;
          root /var/www/app/public/;
          index index.php;
          location / {
              try_files $uri $uri/ /index.php?$query_string;
          }
          location ~* /storage/.*\.php$ {
              return 503;
          }
          location ~ \.php$ {
              fastcgi_split_path_info ^(.+\.php)(/.+)$;
              fastcgi_pass invoiceninja:9000;
              fastcgi_index index.php;
              include fastcgi_params;
              fastcgi_param SCRIPT_FILENAME $document_root$fastcgi_script_name;
              fastcgi_intercept_errors off;
              fastcgi_buffer_size 16k;
              fastcgi_buffers 4 16k;
          }
      }
volumes:
  invoiceninja_public:
    x-levelrail-shared: true
`,
		},
		{
			ID:                     "actual-budget",
			Name:                   "Actual Budget",
			Slogan:                 "A local-first, envelope-style budgeting app with optional multi-device sync.",
			Category:               "Finance",
			DocumentationURL:       "https://actualbudget.org/docs/install/docker/",
			RecommendedMemoryBytes: 268435456, // 256Mi
			Compose: `services:
  actual:
    image: actualbudget/actual-server:26.9.0
    ports: ["5006:5006"]
    volumes:
      - actual_data:/data
    healthcheck:
      test: ["CMD-SHELL", "node /app/src/scripts/health-check.js"]
      interval: 10s
      timeout: 5s
      retries: 3
`,
		},
	}
}
