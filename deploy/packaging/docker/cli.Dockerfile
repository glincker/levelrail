# Tiny CLI image built from a release binary. Not published by any workflow yet.
# Build: docker buildx build --platform linux/amd64 -f deploy/packaging/docker/cli.Dockerfile \
#   --build-context bin=DIR_WITH_levelrail-cli-linux-ARCH_FILES .
FROM alpine:3.20@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc AS stage
ARG TARGETARCH
COPY --from=bin levelrail-cli-linux-${TARGETARCH} /out/levelrail-cli
RUN chmod 0755 /out/levelrail-cli && ln -s levelrail-cli /out/lrail

# Distroless static has CA certificates and no shell; the symlink survives the directory copy.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=stage /out/ /usr/local/bin/
ENV PATH=/usr/local/bin
ENTRYPOINT ["/usr/local/bin/lrail"]
CMD ["help"]
