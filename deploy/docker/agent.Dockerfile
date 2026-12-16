FROM golang:1.22-bookworm AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags "-s -w" \
    -o /out/agent \
    ./cmd/agent

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/agent /agent
USER 65532:65532
ENTRYPOINT ["/agent"]
