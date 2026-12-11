FROM --platform=$BUILDPLATFORM oven/bun:1.4.5 AS web-builder

WORKDIR /src/web-admin

COPY web-admin/package.json web-admin/bun.lock ./
RUN bun install --frozen-lockfile

COPY web-admin/ ./
RUN bun run build

FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine3.24 AS go-builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=web-builder /src/web-admin/dist ./internal/platform/webui/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags webui -trimpath -ldflags="-s -w" -o /out/payment-gateway ./cmd/server

FROM alpine:3.25.0

# Keep the minimal runtime image on the latest patch level of Alpine 3.24 so
# it does not ship known HIGH/CRITICAL vulnerabilities between base rebuilds
# (openssl, busybox, musl, ...).
RUN apk upgrade --no-cache

WORKDIR /app
COPY --from=go-builder /out/payment-gateway /app/payment-gateway
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.md /licenses/

USER 65532:65532
EXPOSE 8080

ENTRYPOINT ["/app/payment-gateway"]
