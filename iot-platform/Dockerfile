# 智慧水务独立 Rust 物联网平台（sw-iot-server）多阶段构建 Dockerfile
# 构建上下文：./iot-platform
# 可选构建参数：--build-arg CARGO_REGISTRY=<镜像源索引地址>（留空则默认使用 crates.io）

# -------------------- 阶段 1：编译构建 --------------------
FROM rust:1.86-bookworm AS builder

# 可选自定义 Cargo 镜像源（支持稀疏索引 sparse+https://... 或 git 索引；留空使用默认 crates.io）
ARG CARGO_REGISTRY=""
RUN if [ -n "${CARGO_REGISTRY}" ]; then \
      cargo_home="${CARGO_HOME:-/usr/local/cargo}"; \
      mkdir -p "${cargo_home}"; \
      printf '[source.crates-io]\nreplace-with = "mirror"\n\n[source.mirror]\nregistry = "%s"\n' "${CARGO_REGISTRY}" > "${cargo_home}/config.toml"; \
    fi

WORKDIR /src

# 复制工作区源码并执行 release 构建（成员 crate 均采用 Rust 2021 edition）
COPY . .
RUN cargo build --release --bin sw-iot-server

# -------------------- 阶段 2：最小化运行镜像 --------------------
FROM debian:bookworm-slim

# 安装根证书、时区数据与健康检查所需的 curl，并清理 apt 缓存
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata curl \
    && rm -rf /var/lib/apt/lists/*

# 统一容器时区为 Asia/Shanghai（与 HJ 212 / SL 651 本地时间解析口径一致）
ENV TZ=Asia/Shanghai
RUN ln -snf "/usr/share/zoneinfo/${TZ}" /etc/localtime \
    && echo "${TZ}" > /etc/timezone

# 创建非 root 运行用户与用户组，降低容器运行时权限风险
RUN groupadd --system swiot \
    && useradd --system --gid swiot --home-dir /nonexistent --shell /usr/sbin/nologin swiot

# 复制编译产物并赋予可执行权限
COPY --from=builder /src/target/release/sw-iot-server /usr/local/bin/sw-iot-server
RUN chmod 0755 /usr/local/bin/sw-iot-server

USER swiot:swiot

# 暴露内部 HTTP API/探针/指标端口、HJ 212-2017 TCP 端口、SL 651-2014 TCP 端口
EXPOSE 8090 2120 6510

# 容器存活健康检查
HEALTHCHECK --interval=10s --timeout=3s --start-period=10s --retries=5 \
    CMD curl -fsS http://127.0.0.1:8090/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/sw-iot-server"]
