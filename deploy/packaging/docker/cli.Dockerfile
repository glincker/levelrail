# Tiny CLI image built from a release binary. Not published by any workflow yet.
# Build: docker buildx build --platform linux/amd64 -f deploy/packaging/docker/cli.Dockerfile \
#   --build-context bin=DIR_WITH_levelrail-cli-linux-ARCH_FILES .
FROM alpine:3.20 AS stage
ARG TARGETARCH
COPY --from=bin levelrail-cli-linux-${TARGETARCH} /out/levelrail-cli
RUN chmod 0755 /out/levelrail-cli && ln -s levelrail-cli /out/lrail

# Distroless static has CA certificates and no shell; the symlink survives the directory copy.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=stage /out/ /usr/local/bin/
ENV PATH=/usr/local/bin
ENTRYPOINT ["/usr/local/bin/lrail"]
CMD ["help"]
