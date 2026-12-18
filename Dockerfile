# syntax=docker/dockerfile:1
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal internal
COPY cmd cmd
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOMAXPROCS=1 GOMEMLIMIT=300MiB go build -trimpath -o /out/ ./cmd/...

FROM scratch AS base
USER 65532:65532
ENTRYPOINT ["/service"]

FROM base AS orders
COPY --from=build /out/orders /service

FROM base AS payments
COPY --from=build /out/payments /service

FROM base AS gateway
COPY --from=build /out/gateway /service
COPY web /web
ADD --chmod=0444 --checksum=sha256:b164c5a22535e40dae08c00271674a67e437ec195098c55fcedf8ffac7ac3c88 https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.36.0/swagger-ui-bundle.js /web/swagger/bundle.js
ADD --chmod=0444 --checksum=sha256:7eb9f5a125e4bc9b3f0b71869b66d1a3d7c501f972f53d44ef91c2ae6c5bda5e https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.36.0/swagger-ui.css /web/swagger/ui.css
ADD --chmod=0444 --checksum=sha256:cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30 https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.36.0/LICENSE /web/swagger/LICENSE
ADD --chmod=0444 --checksum=sha256:0d20d1adef18aee3f40dd258172155521ce702ac445cb5f7b7d60ed32dad2fb2 https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.36.0/NOTICE /web/swagger/NOTICE
