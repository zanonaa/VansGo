# syntax=docker/dockerfile:1.7@sha256:a57df69d0ea827fb7266491f2813635de6f17269be881f696fbfdf2d83dda33e
ARG APP_VERSION=unknown
ARG VCS_REF=unknown

# Runtime Node is retained for the official pinned PXPIPE package, bundled
# at build time; no dashboard-time download is needed in this image.
# Step 1: build da SPA com Vite na plataforma nativa do builder.
FROM --platform=$BUILDPLATFORM node:22-alpine@sha256:0a7108bf6c7bf5de370ffb1a3ed6be93d405b43ff159f681a8d18c0e2bc2e402 AS spa-builder
WORKDIR /app

ENV COREPACK_ENABLE_DOWNLOAD_PROMPT=0 \
    PNPM_HOME=/pnpm
ENV PATH="${PNPM_HOME}:${PATH}"
RUN corepack enable && corepack prepare "pnpm@9.15.9" --activate

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY frontend/package.json ./frontend/package.json
RUN --mount=type=cache,target=/pnpm/store \
  pnpm install --frozen-lockfile --store-dir=/pnpm/store

COPY frontend ./frontend
RUN pnpm run build && test -f frontend/dist/index.html \
  && grep -q '\.flex{' frontend/dist/assets/*.css \
  && grep -q '\.grid{' frontend/dist/assets/*.css

# Step 2: build do backend Go. Cross-compile nativo: o stage roda na
# plataforma do builder (BUILDPLATFORM) e GOARCH compila para o alvo — arm64
# sai sem emulação QEMU.
# Digest multi-arch do manifest verificado no Docker Hub (Fase 6).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine@sha256:d200d2dd76b03a99b52651fd1325aff7dcd35422c35c01bac56571b0507f3deb AS go-builder
ARG TARGETARCH
# A versão calculada no CI precisa entrar no arquivo embutido por
# //go:embed. Sem isso o binário sempre reportava 2.0.0 e o /api/version não
# acompanhava o build publicado.
ARG APP_VERSION=unknown
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend ./
RUN if [ "$APP_VERSION" != "unknown" ]; then printf '%s\n' "$APP_VERSION" > internal/http/handlers/app-version.txt; fi \
  && CGO_ENABLED=0 GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/vansgo ./cmd/api

# Download official release artifacts on the builder host; no Rust compilation.
FROM --platform=$BUILDPLATFORM alpine:3.24@sha256:be2656061b536c1883c4034790e21d0a09c5aaaf51968b89368a3c0371ea2c9a AS rtk-builder
ARG TARGETARCH
RUN apk add --no-cache curl
WORKDIR /out
RUN case "$TARGETARCH" in \
      amd64) artifact=rtk-x86_64-unknown-linux-musl.tar.gz; hash=79aa5b89c69566bbfeceb66c8a27cfbe52237fc7ee3e683115f43745a3262d21 ;; \
      arm64) artifact=rtk-aarch64-unknown-linux-gnu.tar.gz; hash=e8c2e1787f46017ea7c5a711b2bc6a7f7cf61c7ad69385b4c1e4daff1135dcd1 ;; \
      *) exit 1 ;; esac \
    && fetch() { for i in 1 2 3 4 5; do curl -fsSL "$1" -o "$2" && return 0; sleep $((i * 8)); done; return 1; } \
    && fetch "https://github.com/rtk-ai/rtk/releases/download/v0.46.0/$artifact" /tmp/rtk.tar.gz \
    && echo "$hash  /tmp/rtk.tar.gz" | sha256sum -c - \
    && tar -xzf /tmp/rtk.tar.gz \
    && fetch https://raw.githubusercontent.com/rtk-ai/rtk/8dae5a750fe307d1fee105a2ff4a9d1ca54ac791/LICENSE LICENSE \
    && echo '4044ade9c21d8b084d3d16a03375cf3b7e166b946a327bb37a3fbbdb53287cfd  LICENSE' | sha256sum -c -

# Official PXPIPE runtime, pinned with npm integrity hashes.
FROM node:22-alpine@sha256:0a7108bf6c7bf5de370ffb1a3ed6be93d405b43ff159f681a8d18c0e2bc2e402 AS token-savers
WORKDIR /opt/token-savers
COPY docker/token-savers/package.json docker/token-savers/package-lock.json ./
RUN npm ci --omit=dev --no-audit --no-fund \
    && node --input-type=module -e "import('./node_modules/pxpipe-proxy/dist/core/library.js').then(m => { if (typeof m.transformAnthropicMessages !== 'function') process.exit(1) })"

# Antigravity CLI (`agy`), pinned per-arch from the official release manifest
# (same artifacts the install.sh fetches; checksums are the manifest's sha512).
# The provider antigravity-acp spawns `agy acp` per request (ACP over stdio).
# Credentials live in $DATA_DIR/antigravity-cli (the DATA_DIR volume; the Go
# client passes --gemini-dir $DATA_DIR, which keeps the token off the
# container's ephemeral HOME). ~360MB on disk, glibc, no extra runtime deps.
# Binary name inside the tar is "antigravity"; installed as /usr/local/bin/agy.
FROM --platform=$BUILDPLATFORM alpine:3.24@sha256:be2656061b536c1883c4034790e21d0a09c5aaaf51968b89368a3c0371ea2c9a AS agy-builder
ARG TARGETARCH
RUN apk add --no-cache curl
WORKDIR /out
RUN case "$TARGETARCH" in \
      amd64) url=https://storage.googleapis.com/antigravity-public/antigravity-cli/1.6.4-4620199824064512/linux-x64/cli_linux_x64.tar.gz;  hash=ec5844c3130cd78b9ccdb10ec9bf6f6ec960933b4cc3efe7c23c6a80b4635591d2a4b3cc9d8e25c5afe0b60adddca3452cbea67112bade42f09240ad5e1d3272 ;; \
      arm64) url=https://storage.googleapis.com/antigravity-public/antigravity-cli/1.6.4-4620199824064512/linux-arm/cli_linux_arm64.tar.gz; hash=4ccca64dd7eb8aafcc0513350f4d7f3b46c71c2a71751eca329a0c492b4c59fe627d9e741786dcba0fb02c70143747392eb1380573ce0629690868afee409265 ;; \
      *) echo "unsupported TARGETARCH: $TARGETARCH" >&2; exit 1 ;; esac \
    && fetch() { for i in 1 2 3 4 5; do curl -fsSL "$1" -o "$2" && return 0; sleep $((i * 8)); done; return 1; } \
    && fetch "$url" /tmp/agy.tar.gz \
    && echo "$hash  /tmp/agy.tar.gz" | sha512sum -c - \
    && tar -xzf /tmp/agy.tar.gz \
    && test -f /out/antigravity \
    && mv /out/antigravity /out/agy \
    && chmod 755 /out/agy

# Step 3: runner alpine puro: binário Go + dist. A migração do volume legado
# roda dentro do binário no boot (backend/internal/database/legacy_migration.go).
FROM node:26-trixie-slim@sha256:e4db4c914bf8ad241bd24804fc25d272d89bad97e68cdc8a1414862790a02c39 AS runner
ARG APP_VERSION
ARG VCS_REF
WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends gosu ca-certificates tzdata wget libgcc-s1 python3-venv \
   && rm -rf /var/lib/apt/lists/* \
   && ln -s /usr/sbin/gosu /usr/local/bin/su-exec \
   && groupmod -n app node && usermod -l app -g app node \
   && mkdir -p /app/data && chown -R app:app /app/data

# Headroom embutido (token-saver): mesmo lock com hashes do sidecar oficial
# (headroom-ai[proxy]==0.41.0 via uv), agora instalado em venv dentro da
# própria imagem. O supervisor Go (backend/internal/http/handlers/
# headroom_process.go) spawn/gerencia o proxy no boot — sem sidecar. O
# processo só existe quando o dashboard liga o toggle: RAM extra só quando
# ativo, o peso fica no disco da imagem.
# Slimming medido (2026-12-18, teste de proxy boot + chat real através do
# proxy → upstream OK): litellm (159MB) é dependência opcional usada só
# para precificar tokens — import lazy com fallback graciosamente degradado
# (headroom/proxy/cost.py usa find_spec/try-import); boto3/botocore (35MB)
# pertencem ao extra 'bedrock', não presente no requirements.in. Sem eles,
# savings=none para modelos custom — que litellm não sabia precificar de
# qualquer forma. __pycache__/tests das libs são peso morto. O smoke final
# espelha o boot-check do upstream (cli/proxy.py ensure_proxy_dependencies):
# se um upgrade do headroom-ai tornar algum módulo removido obrigatório,
# o build falha aqui em vez de quebrar o proxy em produção. transformers/
# onnxruntime/numpy NÃO podem sair: exigidos pelo boot-check do upstream.
COPY --from=rtk-builder /out/rtk /usr/local/bin/rtk
COPY --from=rtk-builder /out/LICENSE /usr/share/licenses/rtk/LICENSE
COPY --from=token-savers /opt/token-savers /opt/token-savers
COPY docker/headroom/requirements.txt /opt/headroom/requirements.txt
RUN python3 -m venv /opt/headroom-venv \
  && /opt/headroom-venv/bin/pip install --no-cache-dir --require-hashes -r /opt/headroom/requirements.txt \
  && /opt/headroom-venv/bin/pip uninstall -y -q litellm boto3 botocore s3transfer jmespath \
  && find /opt/headroom-venv -type d -name "__pycache__" -prune -exec rm -rf {} + \
  && find /opt/headroom-venv -type d \( -name tests -o -name test \) -prune -exec rm -rf {} + \
  && ln -sf /opt/headroom-venv/bin/headroom /usr/local/bin/headroom \
  && test -x /opt/headroom-venv/bin/headroom \
  && chown -R app:app /opt/headroom-venv /opt/headroom \
  && rm /opt/headroom/requirements.txt \
  && /opt/headroom-venv/bin/python -c "from headroom.cli.proxy import ensure_proxy_dependencies as e; e()"
# Antigravity CLI (provider antigravity-acp). Depois do venv de propósito: o
# binário muda a cada release do agy e não pode invalidar a camada de 7 min do
# headroom. Sanity-check na build: precisa executar no runner (glibc) e
# responder à versão.
COPY --from=agy-builder /out/agy /usr/local/bin/agy
RUN agy --version
COPY --from=go-builder /out/vansgo /app/vansgo
COPY --from=spa-builder /app/frontend/dist /app/spa
COPY docker/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh /app/vansgo && rtk --version

ENV PXPIPE_PACKAGE_ROOT=/opt/token-savers/node_modules/pxpipe-proxy
# Paridade das ENV do sidecar oficial: beacon/telemetry desligados e bind
# sem auth permitido — o proxy gerenciado escuta apenas em loopback do
# próprio container (nunca publicado), alcançado pelo supervisor Go.
ENV HEADROOM_ALLOW_UNAUTHENTICATED_BIND=1 \
    HEADROOM_COMPRESS_ALLOW_REMOTE=1 \
    HEADROOM_BEACON=off \
    HEADROOM_TELEMETRY=off \
    DO_NOT_TRACK=1
ENV PORT=20128 \
    DATA_DIR=/app/data \
    SPA_DIR=/app/spa \
    RELEASE_BUILD_ID=${VCS_REF}

EXPOSE 20128
ENTRYPOINT ["/entrypoint.sh"]
CMD ["/app/vansgo"]
