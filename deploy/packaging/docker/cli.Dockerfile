# Tiny CLI image built from a release binary. Not published by any workflow yet.
# Build: docker buildx build --platform linux/amd64 -f deploy/packaging/docker/cli.Dockerfile \
#   --build-context bin=DIR_WITH_levelrail-cli-linux-ARCH_FILES .
FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e AS stage
ARG TARGETARCH
COPY --from=bin levelrail-cli-linux-${TARGETARCH} /out/levelrail-cli
RUN chmod 0755 /out/levelrail-cli && ln -s levelrail-cli /out/lrail

# Distroless static has CA certificates and no shell; the symlink survives the directory copy.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=stage /out/ /usr/local/bin/
ENV PATH=/usr/local/bin
ENTRYPOINT ["/usr/local/bin/lrail"]
CMD ["help"]
