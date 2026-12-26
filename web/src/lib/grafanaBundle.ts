// Mirrors `metrics grafana` in the CLI; no token is ever written to these files.
const PANELS = [
  ['CPU', 'cpu_percent', 'percent'],
  ['Memory', 'memory_usage_bytes', 'bytes'],
  ['Network received', 'network_rx_bytes', 'bytes'],
  ['Network sent', 'network_tx_bytes', 'bytes'],
  ['Restarts', 'container_restart_count', 'short'],
] as const

export interface GrafanaBundleFile {
  name: string
  mime: string
  text: string
}

export function grafanaBundle(server: string): GrafanaBundleFile[] {
  const base = server.replace(/\/+$/, '')
  const datasources = `# Grafana provisioning/datasources. Set LEVELRAIL_TOKEN (read ability) in Grafana's environment.
apiVersion: 1
datasources:
  - name: Levelrail logs
    type: loki
    access: proxy
    url: ${JSON.stringify(`${base}/api/v1/loki`)}
    basicAuth: true
    basicAuthUser: levelrail
    secureJsonData:
      basicAuthPassword: \${LEVELRAIL_TOKEN}
  - name: Levelrail metrics
    type: prometheus
    access: proxy
    url: http://prometheus:9090
`
  const prometheus = `# Add to prometheus.yml. Put a token with the read ability in the credentials file.
remote_read:
  - url: ${JSON.stringify(`${base}/api/v1/prometheus/read`)}
    read_recent: true
    authorization:
      credentials_file: /etc/prometheus/levelrail.token
`
  const dashboard = {
    title: 'Levelrail app',
    uid: 'levelrail-app',
    schemaVersion: 39,
    time: { from: 'now-6h', to: 'now' },
    templating: {
      list: [{ name: 'service', type: 'textbox', label: 'App name' }],
    },
    panels: PANELS.map(([title, metric, unit], i) => ({
      id: i + 1,
      type: 'timeseries',
      title,
      gridPos: { h: 8, w: 12, x: (i % 2) * 12, y: Math.floor(i / 2) * 8 },
      datasource: 'Levelrail metrics',
      fieldConfig: { defaults: { unit } },
      targets: [
        { refId: 'A', expr: `levelrail_${metric}{service="$service"}` },
      ],
    })),
  }
  return [
    {
      name: 'levelrail-datasources.yaml',
      mime: 'application/yaml',
      text: datasources,
    },
    {
      name: 'levelrail-prometheus.yml',
      mime: 'application/yaml',
      text: prometheus,
    },
    {
      name: 'levelrail-dashboard.json',
      mime: 'application/json',
      text: `${JSON.stringify(dashboard, null, 2)}\n`,
    },
  ]
}

// ref: 24511ccf44b7
