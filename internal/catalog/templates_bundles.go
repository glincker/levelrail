package catalog

// Bundles are several apps from this catalog with one media volume between them.
// Image tags match the single app templates; keep them in step.
func bundleTemplates() []Template {
	// ref: 8c8ec11e0efa
	return []Template{
		{
			ID:                     "media-bundle",
			Name:                   "Media server bundle",
			Slogan:                 "Jellyfin, Sonarr, Radarr, Bazarr, Prowlarr, qBittorrent and Jellyseerr sharing one media folder.",
			Description:            "Every app that handles files sees the same folder at /data. Set the download path in qBittorrent to /data/downloads, the library folders in Sonarr and Radarr to /data/tv and /data/movies, and add the same two folders in Jellyfin. qBittorrent prints a temporary admin password in its log on first start. The torrent peer port is not published. Each app can get a public address when deployed, and Jellyfin, Sonarr, Radarr, Bazarr, Prowlarr and Jellyseerr let the first visitor become the admin (Bazarr has no login until you turn it on), so open each one and set a password right away.",
			Category:               "Media",
			DocumentationURL:       "https://jellyfin.org/docs/",
			RecommendedMemoryBytes: 4294967296,
			Compose: `services:
  volume-owner:
    image: busybox:1.37
    command: ["sh", "-c", "mkdir -p /data/downloads /data/movies /data/tv && chown 1000:1000 /data /data/downloads /data/movies /data/tv"]
    volumes:
      - media:/data
  jellyfin:
    image: lscr.io/linuxserver/jellyfin:10.11.8
    ports: ["8096:8096"]
    environment:
      PUID: "1000"
      PGID: "1000"
      TZ: "Etc/UTC"
    depends_on:
      volume-owner:
        condition: service_completed_successfully
    volumes:
      - jellyfin_config:/config
      - media:/data
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS -o /dev/null http://127.0.0.1:8096/health || wget -q -O /dev/null http://127.0.0.1:8096/health || exit 1"]
      interval: 30s
      timeout: 5s
      retries: 3
  sonarr:
    image: lscr.io/linuxserver/sonarr:4.0.12
    ports: ["8989:8989"]
    environment:
      PUID: "1000"
      PGID: "1000"
      TZ: "Etc/UTC"
    depends_on:
      volume-owner:
        condition: service_completed_successfully
    volumes:
      - sonarr_config:/config
      - media:/data
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS -o /dev/null http://127.0.0.1:8989/ping"]
      interval: 10s
      timeout: 5s
      retries: 3
  radarr:
    image: lscr.io/linuxserver/radarr:6.4.4
    ports: ["7878:7878"]
    environment:
      PUID: "1000"
      PGID: "1000"
      TZ: "Etc/UTC"
    depends_on:
      volume-owner:
        condition: service_completed_successfully
    volumes:
      - radarr_config:/config
      - media:/data
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS -o /dev/null http://127.0.0.1:7878/ping"]
      interval: 10s
      timeout: 5s
      retries: 3
  bazarr:
    image: lscr.io/linuxserver/bazarr:1.5.1
    ports: ["6767:6767"]
    environment:
      PUID: "1000"
      PGID: "1000"
      TZ: "Etc/UTC"
    depends_on:
      volume-owner:
        condition: service_completed_successfully
    volumes:
      - bazarr_config:/config
      - media:/data
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS -o /dev/null http://127.0.0.1:6767/ping"]
      interval: 10s
      timeout: 5s
      retries: 3
      start_period: 30s
  qbittorrent:
    image: lscr.io/linuxserver/qbittorrent:5.0.3
    ports: ["8080:8080"]
    environment:
      PUID: "1000"
      PGID: "1000"
      TZ: "Etc/UTC"
    depends_on:
      volume-owner:
        condition: service_completed_successfully
    volumes:
      - qbittorrent_config:/config
      - media:/data
    healthcheck:
      test: ["CMD-SHELL", "wget -q -O- http://127.0.0.1:8080/ || exit 1"]
      interval: 30s
      timeout: 5s
      retries: 3
    # From outside the container the WebUI answers 401 (the localhost auth bypass only covers the in-container check), so 401 counts as serving.
    x-levelrail-healthcheck:
      kind: http
      path: /
      port: 8080
      expect_status: "200-299,401"
      interval: 10s
      timeout: 5s
      retries: 6
      start_period: 20s
  prowlarr:
    image: lscr.io/linuxserver/prowlarr:2.6.5
    ports: ["9696:9696"]
    environment:
      PUID: "1000"
      PGID: "1000"
      TZ: "Etc/UTC"
    volumes:
      - prowlarr_config:/config
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS -o /dev/null http://127.0.0.1:9696/ping"]
      interval: 10s
      timeout: 5s
      retries: 3
  jellyseerr:
    image: fallenbagel/jellyseerr:2.7.3
    ports: ["5055:5055"]
    volumes:
      - jellyseerr_config:/app/config
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS -o /dev/null http://127.0.0.1:5055/api/v1/status || wget -q -O /dev/null http://127.0.0.1:5055/api/v1/status || exit 1"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 30s
volumes:
  media:
    x-levelrail-shared: true
  jellyfin_config:
  sonarr_config:
  radarr_config:
  bazarr_config:
  qbittorrent_config:
  prowlarr_config:
  jellyseerr_config:
`,
		},
		{
			ID:                     "smart-home-bundle",
			Name:                   "Smart home bundle",
			Slogan:                 "Home Assistant, Mosquitto and Node-RED sharing one media folder.",
			Description:            "Home Assistant and Node-RED see the same folder at /media. Inside the bundle the MQTT broker is reached at the host name mosquitto on port 1883, with the generated user and password from the app environment. The broker port is not published, and USB radios are not passed through. Node-RED signs in as admin with the generated NODERED password. Home Assistant can get a public address and lets the first visitor become the owner, so create your account right away.",
			Category:               "Automation",
			DocumentationURL:       "https://www.home-assistant.io/docs/",
			RecommendedMemoryBytes: 2147483648,
			Compose: `services:
  volume-owner:
    image: busybox:1.37
    command: ["sh", "-c", "chown 1000:1000 /media"]
    volumes:
      - media:/media
  home-assistant:
    image: ghcr.io/home-assistant/home-assistant:2025.10.2
    ports: ["8123:8123"]
    depends_on:
      volume-owner:
        condition: service_completed_successfully
    volumes:
      - home_assistant_config:/config
      - media:/media
    healthcheck:
      test: ["CMD-SHELL", "wget -q -O- http://127.0.0.1:8123/ || exit 1"]
      interval: 30s
      timeout: 5s
      retries: 3
  mosquitto:
    image: eclipse-mosquitto:2.0.20
    ports: ["1883:1883"]
    environment:
      MQTT_USER: $SERVICE_USER_MQTT
      MQTT_PASSWORD: $SERVICE_PASSWORD_MQTT
    command: ["sh", "-c", "mosquitto_passwd -b -c /tmp/passwd \"$MQTT_USER\" \"$MQTT_PASSWORD\" && chown mosquitto:mosquitto /tmp/passwd && printf 'listener 1883\\nallow_anonymous false\\npassword_file /tmp/passwd\\npersistence true\\npersistence_location /mosquitto/data/\\n' > /tmp/mosquitto.conf && exec mosquitto -c /tmp/mosquitto.conf"]
    volumes:
      - mosquitto_data:/mosquitto/data
    healthcheck:
      test: ["CMD-SHELL", "mosquitto_pub -h 127.0.0.1 -u \"$MQTT_USER\" -P \"$MQTT_PASSWORD\" -t healthcheck -m ping -q 0 || exit 1"]
      interval: 10s
      timeout: 5s
      retries: 5
      start_period: 10s
  nodered:
    image: nodered/node-red:4.1.15-22
    ports: ["1880:1880"]
    command: ["--settings", "/etc/node-red/settings.js"]
    environment:
      NODE_RED_PASSWORD: $SERVICE_PASSWORD_NODERED
    configs:
      - source: nodered_settings
        target: /etc/node-red/settings.js
    depends_on:
      volume-owner:
        condition: service_completed_successfully
    volumes:
      - nodered_data:/data
      - media:/media
    healthcheck:
      test: ["CMD-SHELL", "curl -fsS -o /dev/null http://127.0.0.1:1880/"]
      interval: 10s
      timeout: 5s
      retries: 3
volumes:
  media:
    x-levelrail-shared: true
  home_assistant_config:
  mosquitto_data:
  nodered_data:
configs:
  nodered_settings:
    content: |
      const bcrypt = require(require.resolve("bcryptjs", { paths: ["/usr/src/node-red"] }));
      if (!process.env.NODE_RED_PASSWORD) throw new Error("NODE_RED_PASSWORD is not set");
      module.exports = {
        flowFile: "flows.json",
        adminAuth: {
          type: "credentials",
          users: [{ username: "admin", password: bcrypt.hashSync(process.env.NODE_RED_PASSWORD, 10), permissions: "*" }],
        },
      };
`,
		},
	}
}
