# Build args (set by .github/workflows/docker-build.yml):
#   VERSION  shown in the admin footer and the startup log (default "dev")
#   UID/GID  user the server runs as; match the owner of your bind-mounted simp_app/ directory

# Build frontend
FROM node:26-alpine AS frontend-builder
ARG VERSION=dev
WORKDIR /app/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend/ .
RUN VITE_APP_VERSION="$VERSION" npm run build

# Build backend
FROM golang:1.27-alpine AS backend-builder
ARG VERSION=dev
WORKDIR /app/backend

# C toolchain for the cgo SQLite driver
RUN apk add --no-cache gcc musl-dev

COPY backend/go.* ./
RUN go mod download
COPY backend/ .

ARG TARGETARCH
ENV CGO_ENABLED=1 GOOS=linux GOARCH=${TARGETARCH}
RUN go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o simp ./cmd/main.go

# Final stage
FROM alpine:3.24
ARG UID=1000
ARG GID=1000
WORKDIR /app

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -g "$GID" simp \
    && adduser -D -H -u "$UID" -G simp simp

COPY --from=frontend-builder /app/frontend/dist /app/frontend/dist
COPY --from=backend-builder /app/backend/simp /app/simp
COPY --from=backend-builder /app/backend/frontend/static /app/frontend/static

# /app must be writable too: SQLite creates its journal file next to simp.db
RUN mkdir -p /app/logs /app/storage && chown -R simp:simp /app

# Not root: a bug in the app can no longer write anywhere in the container.
# Upgrading from an image that ran as root? Fix ownership of the bind mounts once:
#   sudo chown -R 1000:1000 ./simp_app
USER simp

EXPOSE 3000
CMD ["/app/simp"]
