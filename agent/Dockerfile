# syntax=docker/dockerfile:1
# safe-komari-agent 镜像：构建时从 GitHub Release 下载并强制 sha256 校验
# 本地构建:  docker build -t safe-komari-agent .
# 国内构建:  docker build --build-arg GH_PROXY=https://ghfast.top -t safe-komari-agent .
FROM alpine:3.21 AS fetch
ARG SAFE_VERSION=v0.2.0
ARG SAFE_SHA256=6782adf629b6b410ea41add7317de3c650408b3a92aaafed135fac0b483b0d53
ARG GH_PROXY=""
RUN apk add --no-cache curl ca-certificates
RUN set -e; \
    if [ "$SAFE_VERSION" = "latest" ]; then \
      url="https://github.com/0x9977/safe-komari/releases/latest/download/safe-komari-agent-linux-amd64"; \
    else \
      url="https://github.com/0x9977/safe-komari/releases/download/${SAFE_VERSION}/safe-komari-agent-linux-amd64"; \
    fi; \
    if [ -n "$GH_PROXY" ]; then url="${GH_PROXY%/}/${url}"; fi; \
    echo "downloading: $url"; \
    curl -fsSL --retry 3 -o /safe-agent "$url"; \
    echo "$SAFE_SHA256  /safe-agent" | sha256sum -c -; \
    chmod 755 /safe-agent

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
COPY --from=fetch /safe-agent /usr/local/bin/safe-agent
# 运行参数经环境变量注入（AGENT_ENDPOINT / AGENT_TOKEN），或直接用 command 传 CLI 参数
ENTRYPOINT ["/usr/local/bin/safe-agent"]
CMD ["--help"]
