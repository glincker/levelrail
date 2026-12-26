# Build-error fixture for test/e2e/agent_loop_test.go: requirements.txt pins a
# version ./index does not carry, so install-deps.sh fails the build
# offline and deterministically.
FROM busybox:1.36@sha256:73aaf090f3d85aa34ee199857f03fa3a95c8ede2ffd4cc2cdb5b94e566b11662
WORKDIR /srv
COPY requirements.txt install-deps.sh ./
COPY index ./index
RUN sh install-deps.sh
EXPOSE 8080
CMD ["busybox", "httpd", "-f", "-p", "8080", "-h", "/srv/www"]
