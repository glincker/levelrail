# Grafana dashboard

`levelrail-overview.json` charts what `GET /metrics` exports: deploy queue and duration,
deploys by status, reconcile lag, online agents, and CPU, memory and network per app,
node and database.

Import it in Grafana with Dashboards, New, Import, upload the file and pick your
Prometheus data source. Set up the scrape job first, see `docs/prometheus-scrape.md`. The
queries use the default `levelrail_` metric prefix.
