# Single-container build: the Go API also serves the built React UI.
# Used by Render and Fly.io (see render.yaml / fly.toml). Build from the repo root:
#   docker build -t moneyball .

FROM node:22-alpine AS ui
WORKDIR /ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci
COPY ui/ .
RUN npm run build

FROM golang:1.25 AS api
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=api /out/server /server
COPY --from=ui /ui/dist /app/public
COPY backend/config/config.yaml /etc/moneyball/config.yaml
ENV MONEYBALL_CONFIG=/etc/moneyball/config.yaml \
    MONEYBALL_SERVER_STATICDIR=/app/public
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/server"]
