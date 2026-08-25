# safe-komari — self-contained build: frontend -> embedded -> binary -> runtime image
# Build:  docker build -t safe-komari .
# (China network: --build-arg NPM_REGISTRY=https://registry.npmmirror.com)
FROM node:22-alpine AS frontend
ARG NPM_REGISTRY=https://registry.npmjs.org
WORKDIR /fe
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --registry=${NPM_REGISTRY}
COPY frontend/ ./
RUN npm run build

FROM golang:1.25-alpine AS backend
ARG GOPROXY=https://goproxy.cn,direct
RUN apk add --no-cache build-base git
WORKDIR /src
ENV CGO_ENABLED=1 GOFLAGS=-buildvcs=false
COPY panel/ ./
RUN rm -rf web/public/defaultTheme/dist
COPY --from=frontend /fe/dist/ web/public/defaultTheme/dist/
COPY --from=frontend /fe/komari-theme.json web/public/defaultTheme/komari-theme.json
COPY --from=frontend /fe/preview.png web/public/defaultTheme/preview.png
ARG VERSION=0.2.0
RUN go build -trimpath -ldflags="-s -w -X github.com/komari-monitor/komari/utils.CurrentVersion=${VERSION} -X github.com/komari-monitor/komari/utils.VersionHash=safe" -o /out/komari .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates curl tzdata
WORKDIR /app
COPY --from=backend /out/komari /app/komari
RUN mkdir -p /app/data && chown -R 1000:1000 /app
ENV GIN_MODE=release KOMARI_LISTEN=0.0.0.0:25774
EXPOSE 25774
USER 1000:1000
CMD ["/app/komari", "server"]
