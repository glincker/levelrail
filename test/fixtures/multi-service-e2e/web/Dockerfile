# One of two sibling fixtures (see ../worker/Dockerfile) used by
# test/e2e/multi_service_test.go: proves build.BaseDirectory scopes each
# fanned-out service to its own subdirectory of one shared checkout,
# the way a real monorepo app.yaml would.
FROM busybox:1.36@sha256:73aaf090f3d85aa34ee199857f03fa3a95c8ede2ffd4cc2cdb5b94e566b11662

WORKDIR /srv
RUN echo "hello from levelrail e2e multi web" > index.html

EXPOSE 8080

# 8080 needs no root privilege to bind, so this doesn't run as root.
USER nobody

CMD ["busybox", "httpd", "-f", "-p", "8080", "-h", "/srv"]
