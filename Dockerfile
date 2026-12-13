FROM golang:1.25 AS builder
WORKDIR /app
COPY go.mod go.sum ./
COPY gosandbox/go.mod gosandbox/go.sum gosandbox/
COPY godatabase/go.mod godatabase/go.sum godatabase/
COPY gocloudagent/go.mod gocloudagent/go.sum gocloudagent/
COPY gofunction/go.mod gofunction/go.sum ./gofunction/
RUN go mod download
COPY . .
# duckdb-go/v2 经 CGO 静态链接 DuckDB（go.mod: duckdb-go-bindings），必须开启 CGO；
# 产物动态依赖 libstdc++/glibc，运行时镜像与宿主系统保持一致（Ubuntu 24.04）。
RUN CGO_ENABLED=1 go build -o /out/simplebase ./cmd/simplebase

FROM ubuntu:24.04
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates libstdc++6 tzdata curl \
    && rm -rf /var/lib/apt/lists/*
COPY --from=builder /out/simplebase /simplebase
# ACP 运行时（codex-acp + codex）安装：URL 与 sha256 必须成对提供，缺一不安装。
# 不内置默认 URL 与校验值：镜像构建不做网络猜测，发布流水线显式传入并逐个校验 sha256。
# 未提供时跳过安装：实例仍可启动，ACP 探活失败后 acp_ready=false，前端明确提示
# 「运行引擎不可用」，不会静默降级到任何旧执行引擎。
ARG CODEX_URL=""
ARG CODEX_SHA256=""
ARG CODEX_ACP_URL=""
ARG CODEX_ACP_SHA256=""
# 二进制定位：上游归档里的可执行文件常带平台后缀（codex-x86_64-unknown-linux-musl），
# 所以取「名字等于 $name 或以 $name- 开头」的最浅一层文件，而不是只认精确名字。
# bwrap：codex 沙盒依赖随 codex-acp 归档一起发布（codex-resources/bwrap），
# 同时装到 PATH 与二进制旁的同名相对路径，两种查找方式都能命中。
RUN set -eu; \
    install_pinned() { \
      name="$1"; url="$2"; sha="$3"; \
      if [ -z "$url" ] || [ -z "$sha" ]; then \
        echo "skip $name: url/sha256 not provided"; return 0; \
      fi; \
      curl -fsSL "$url" -o "/tmp/$name.download"; \
      echo "$sha  /tmp/$name.download" | sha256sum -c -; \
      case "$url" in \
        *.tar.gz|*.tgz) \
          mkdir -p "/tmp/$name.d" && tar -xzf "/tmp/$name.download" -C "/tmp/$name.d"; \
          bin="$(find "/tmp/$name.d" -type f \( -name "$name" -o -name "$name-*" \) -printf '%d %p\n' | sort -n | head -n 1 | cut -d' ' -f2-)"; \
          [ -n "$bin" ] || { echo "$name binary not found in archive" >&2; exit 1; }; \
          install -m 0755 "$bin" "/usr/local/bin/$name"; \
          bwrap="$(find "/tmp/$name.d" -type f -name bwrap | head -n 1)"; \
          if [ -n "$bwrap" ]; then \
            install -m 0755 "$bwrap" /usr/local/bin/bwrap; \
            mkdir -p /usr/local/bin/codex-resources; \
            install -m 0755 "$bwrap" /usr/local/bin/codex-resources/bwrap; \
          fi; \
          ;; \
        *) install -m 0755 "/tmp/$name.download" "/usr/local/bin/$name" ;; \
      esac; \
      rm -rf "/tmp/$name.download" "/tmp/$name.d"; \
      echo "installed $name from $url"; \
    }; \
    install_pinned codex "$CODEX_URL" "$CODEX_SHA256"; \
    install_pinned codex-acp "$CODEX_ACP_URL" "$CODEX_ACP_SHA256"
RUN mkdir -p /var/lib/simplebase/data /var/lib/simplebase/cache \
    && chown -R ubuntu:ubuntu /var/lib/simplebase
ENV SIMPLEBASE_DATA_DIR=/var/lib/simplebase/data \
    SIMPLEBASE_DB_CACHE_DIR=/var/lib/simplebase/cache
USER ubuntu:ubuntu
EXPOSE 8080
ENTRYPOINT ["/simplebase"]
