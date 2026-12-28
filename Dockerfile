# 1. Build the React app.
FROM docker.io/library/node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2. Build the Go binary with the app embedded.
FROM docker.io/library/golang:1.27-alpine AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ipam ./cmd/ipam

# 3. Runtime.
FROM docker.io/library/alpine:3
RUN apk add --no-cache ca-certificates tzdata
COPY --from=go /out/ipam /usr/local/bin/ipam
ENV IPAM_LISTEN=:8080 IPAM_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/ipam"]
