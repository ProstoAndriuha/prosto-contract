# syntax=docker/dockerfile:1

FROM golang:1.27.4-bookworm AS builder
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=0.1.0
ARG COMMIT=dev
ARG DATE=unknown
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.Date=${DATE}" \
    -o /out/prosto-contract ./cmd/prosto-contract

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/prosto-contract /usr/local/bin/prosto-contract
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/prosto-contract"]
