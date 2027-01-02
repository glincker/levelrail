# Build the binary first (scripts/plugins-build.sh does this): CGO_ENABLED=0 GOOS=linux go build -o plugin .
FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS certs
RUN apk add --no-cache ca-certificates

FROM scratch
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY plugin /plugin
ENTRYPOINT ["/plugin"]
