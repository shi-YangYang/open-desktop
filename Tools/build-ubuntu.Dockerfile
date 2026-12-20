FROM golang:1.26-bookworm AS go
FROM rust:1.99-bookworm AS rust
FROM ubuntu:24.04 AS builder
ARG TARGETARCH
RUN --mount=type=cache,id=spark-sharkode-apt-${TARGETARCH},target=/var/cache/apt,sharing=locked \
    rm -f /etc/apt/apt.conf.d/docker-clean && \
    apt-get -o Acquire::Retries=5 update && \
    DEBIAN_FRONTEND=noninteractive apt-get -o Acquire::Retries=5 install -y --no-install-recommends \
    build-essential ca-certificates pkg-config libwebkit2gtk-4.1-dev libgtk-3-dev libssl-dev \
    libxdo-dev librsvg2-dev libayatana-appindicator3-dev && rm -rf /var/lib/apt/lists/*
COPY --from=go /usr/local/go /usr/local/go
COPY --from=rust /usr/local/rustup /usr/local/rustup
COPY --from=rust /usr/local/cargo /usr/local/cargo
ENV RUSTUP_HOME=/usr/local/rustup CARGO_HOME=/usr/local/cargo CARGO_NET_RETRY=6 PATH=/usr/local/go/bin:/usr/local/cargo/bin:$PATH
WORKDIR /src
COPY go.mod go.sum ./
COPY Peer/pionice/go.mod Peer/pionice/go.sum ./Peer/pionice/
RUN --mount=type=cache,id=spark-sharkode-modules,target=/root/go/pkg/mod go mod download
COPY . .
ARG PROFILE=release
ARG SPARK_DESKTOP_FLAGS
RUN --mount=type=cache,id=spark-sharkode-crates,target=/usr/local/cargo/registry \
    --mount=type=cache,id=spark-sharkode-target-${TARGETARCH},target=/app-target,sharing=locked \
    --mount=type=cache,id=spark-sharkode-modules,target=/root/go/pkg/mod \
    --mount=type=cache,id=spark-sharkode-go-${TARGETARCH},target=/root/.cache/go-build \
    cargo build --locked --manifest-path Desktop/src-tauri/Cargo.toml --target-dir /app-target --profile "$PROFILE" && \
    if [ "$PROFILE" = dev ]; then PROFILE=debug; fi && cp "/app-target/$PROFILE/spark-sharkode" /client
FROM scratch
COPY --from=builder /client /spark-sharkode
