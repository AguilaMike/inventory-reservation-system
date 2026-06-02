# Multi-stage build for the Reservation System SPA (T080).
#
# Stage 1 builds the static Vite bundle; stage 2 serves it with nginx and a
# SPA fallback (any unknown path → index.html so client-side routing works).
# Build context is frontend/ (see docker-compose.yml).
#
# The bundle talks to the API at VITE_API_BASE_URL, baked in at build time
# (Vite inlines import.meta.env at build). It defaults to http://localhost:8080
# — correct for `docker compose up`, because the browser reaches the backend
# via the port published on the host, not via the compose network.

# ---- builder ----
FROM node:24-alpine AS builder
WORKDIR /src

COPY package.json package-lock.json ./
# `npm install` (not `npm ci`): the lockfile is generated on the host (WSL
# glibc) and omits a couple of platform-specific OPTIONAL native deps that
# npm on node:24-alpine (musl) resolves differently (@emnapi/core,
# @emnapi/runtime). `npm ci` demands an exact lock match and fails on that
# cross-platform gap; `npm install` resolves the alpine-correct tree. Direct
# deps and their versions stay pinned by package.json + the lock.
RUN npm install --no-audit --no-fund

COPY . ./
ARG VITE_API_BASE_URL=http://localhost:8080
ENV VITE_API_BASE_URL=$VITE_API_BASE_URL
RUN npm run build

# ---- runtime ----
FROM nginx:alpine AS runtime
# SPA fallback config: serve files, fall back to index.html for unknown routes.
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=builder /src/dist /usr/share/nginx/html

EXPOSE 80
# nginx:alpine's default entrypoint/cmd starts the server in the foreground.
