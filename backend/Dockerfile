# Multi-stage build for the Reservation System API (T080).
#
# Stage 1 compiles a static binary; stage 2 ships only that binary plus the
# SQL the server needs at startup (db/migrations + db/seed.sql), which the
# composition root locates via FindRepoPath walking up from the working dir.
# The build context is the repo root (see docker-compose.yml) so both
# backend/ and db/ are reachable.

# ---- builder ----
FROM golang:1.26-alpine AS builder
WORKDIR /src

# Cache module downloads separately from the source for faster rebuilds.
COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
# CGO disabled → a fully static binary that runs on alpine without libc deps.
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/api ./cmd/api

# ---- runtime ----
FROM alpine:3.20 AS runtime
WORKDIR /app

# The server applies db/migrations/ and db/seed.sql at startup. FindRepoPath
# walks up from the working dir (/app), so placing them at /app/db makes the
# very first lookup succeed.
COPY --from=builder /out/api /app/api
COPY db/ /app/db/

# Non-root for basic hardening.
RUN addgroup -S app && adduser -S app -G app
USER app

EXPOSE 8080
ENTRYPOINT ["/app/api"]
