FROM alpine:3.22
ARG VERSION
ARG REVISION
LABEL org.opencontainers.image.title="Say It" \
      org.opencontainers.image.source="https://github.com/Uniseem/say-it" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"
RUN addgroup -g 10001 -S sayit && adduser -S -D -u 10001 -G sayit sayit \
    && mkdir -p /data && chown sayit:sayit /data && chmod 700 /data
WORKDIR /opt/say-it
COPY say-it-server codex Codex-LICENSE.txt Codex-NOTICE.txt commit.txt version.txt ./
USER 10001:10001
ENV SAYIT_DEPLOYMENT=compose
EXPOSE 27863
HEALTHCHECK --interval=15s --timeout=4s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:27863/api/status || exit 1
ENTRYPOINT ["/opt/say-it/say-it-server"]
CMD ["-listen", "0.0.0.0:27863", "-data", "/data"]
