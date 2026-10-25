# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/trading-engine ./cmd/trading-engine

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=builder /out/trading-engine /app/trading-engine
COPY examples/ /app/examples/
EXPOSE 9090
ENTRYPOINT ["/app/trading-engine"]
CMD ["serve", "-rules", "examples/rules.json", "-data", "examples/sample_prices.csv", "-addr", ":9090"]
