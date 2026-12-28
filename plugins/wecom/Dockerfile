# Build the binary first (scripts/plugins-build.sh does this): CGO_ENABLED=0 GOOS=linux go build -o plugin .
FROM alpine:3.20@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc AS certs
RUN apk add --no-cache ca-certificates

FROM scratch
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY plugin /plugin
ENTRYPOINT ["/plugin"]
