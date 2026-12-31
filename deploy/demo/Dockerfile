# Read-only hosted demo as a container: the released binary plus a shell for the reseed entrypoint.
# Build context is deploy/demo. Each stable release bumps LEVELRAIL_VERSION once its image is published.
ARG LEVELRAIL_VERSION=2.1.6
FROM ghcr.io/glincker/levelrail:${LEVELRAIL_VERSION} AS bin

FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
RUN adduser -D -u 10001 demo && mkdir -p /data && chown demo /data
COPY --from=bin /app/levelrail /usr/local/bin/levelrail
COPY --from=bin /app/brand.yaml /app/brand.yaml
COPY container-entrypoint.sh /usr/local/bin/container-entrypoint.sh
USER demo
WORKDIR /app
# Seeding at build keeps container starts cheap. Pass a new DEMO_SEED_STAMP to
# reseed on a cached rebuild; a seed older than APP_DEMO_SEED_MAX_AGE is redone at start.
ARG DEMO_SEED=1
ARG DEMO_SEED_STAMP=""
USER root
RUN mkdir -p /opt/demo-seed && chown demo /opt/demo-seed
USER demo
RUN echo "$DEMO_SEED_STAMP" >/dev/null \
	&& APP_DATA_DIR=/opt/demo-seed APP_DEMO_MODE=1 levelrail demo seed --seed "$DEMO_SEED" \
	&& echo "$DEMO_SEED" >/opt/demo-seed/.seed \
	&& date +%s >/opt/demo-seed/.seeded-at
ENV APP_DEMO_MODE=1 APP_DEMO_CONTAINER=1 APP_HTTP_ADDR=0.0.0.0:8080 APP_DEMO_RESET_INTERVAL=24h \
	APP_DEMO_SEED_DIR=/opt/demo-seed APP_DEMO_SEED_MAX_AGE=24h DEMO_SEED=$DEMO_SEED \
	APP_STATUS_PAGE_SAMPLE_INTERVAL=5m
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/container-entrypoint.sh"]
