# Runtime-error fixture for test/e2e/agent_loop_test.go: builds fine, but the
# container exits at start until GREETING is set.
FROM busybox:1.36@sha256:73aaf090f3d85aa34ee199857f03fa3a95c8ede2ffd4cc2cdb5b94e566b11662
COPY start.sh /start.sh
EXPOSE 8080
CMD ["sh", "/start.sh"]
