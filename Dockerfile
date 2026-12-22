FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY extension/ extension/
COPY --from=web /src/internal/webui/dist/ internal/webui/dist/
ARG VERSION=1.7.0
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/keeptrack ./cmd/keeptrack && mkdir -p /out/data/covers

FROM scratch
COPY --from=server /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=server /out/keeptrack /keeptrack
COPY --from=server --chown=10001:10001 /out/data /data
USER 10001:10001
ENV KEEPTRACK_COVERS_DIR=/data/covers
EXPOSE 8080
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s CMD ["/keeptrack", "healthcheck"]
ENTRYPOINT ["/keeptrack"]
CMD ["serve"]
