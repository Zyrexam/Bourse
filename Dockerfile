FROM golang:1.27.1-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
ARG VERSION=dev

RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X $(go list -m)/internal/obs.Version=${VERSION}" \
    -o /out/ ./cmd/engine ./cmd/publisher ./cmd/ledger ./cmd/gateway ./cmd/marketdata \
    ./cmd/healthcheck ./cmd/journal

    RUN mkdir -p /data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/ /usr/local/bin/
COPY --from=build --chown=nonroot:nonroot /data /var/lib/bourse
COPY --from=build --chown=nonroot:nonroot /data /backup
USER nonroot:nonroot
