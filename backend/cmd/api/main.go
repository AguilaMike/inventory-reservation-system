// Command api is the Reservation System backend entrypoint and the
// composition root for the Phase 2 foundational stack.
//
// Startup sequence:
//  1. Build the JSON slog logger from LOG_LEVEL (T011).
//  2. Open the pgxpool from DATABASE_URL + DB_* env (T010).
//  3. Apply db/migrations/ via the goose Go API (T022's same path,
//     extracted to postgres.ApplyMigrations in T023).
//  4. Apply db/seed.sql for the six demo items (idempotent via
//     ON CONFLICT, so restarts are no-ops on already-populated DBs).
//  5. Build the Chi router with the four cross-cutting middlewares
//     (T018), mount /healthz (T020) and /readyz (T021).
//  6. Start the HTTP server on HTTP_ADDR (default :8080).
//  7. On SIGINT/SIGTERM, gracefully shut down within 10 s.
//
// Phase 3+ tasks extend this main: T041 wires US1 use cases + GET
// /items + POST /reservations, T057 wires US2 DELETE, T065 swaps the
// no-op broadcaster for the real WebSocket hub and mounts /ws.
package main

import (
	"context"
	"errors"
	"log/slog"
	nethttp "net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/logging"
	pg "github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/postgres"
	httpiface "github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/handlers"
)

const (
	envHTTPAddr       = "HTTP_ADDR"
	defaultHTTPAddr   = ":8080"
	startupTimeout    = 30 * time.Second
	shutdownTimeout   = 10 * time.Second
	headerReadTimeout = 10 * time.Second
)

func main() {
	log := logging.New(os.Getenv("LOG_LEVEL"))

	pool, err := bootstrap(log)
	if err != nil {
		log.Error("startup.failed", "error", err.Error())
		os.Exit(1)
	}
	defer pool.Close()

	runServer(log, pool)
}

// bootstrap brings the database to a ready state and returns the pool
// the rest of the process owns. Takes its own startup context so a
// slow DB does not block the SIGINT handler in main.
func bootstrap(log *slog.Logger) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), startupTimeout)
	defer cancel()

	pool, err := pg.New(ctx)
	if err != nil {
		return nil, errStartup("pool", err)
	}

	migrationsDir, err := pg.FindRepoPath("db", "migrations")
	if err != nil {
		pool.Close()
		return nil, errStartup("find_migrations", err)
	}
	if err := pg.ApplyMigrations(ctx, pool, migrationsDir, log); err != nil {
		pool.Close()
		return nil, errStartup("migrations", err)
	}

	seedPath, err := pg.FindRepoPath("db", "seed.sql")
	if err != nil {
		pool.Close()
		return nil, errStartup("find_seed", err)
	}
	if err := pg.ApplySeed(ctx, pool, seedPath, log); err != nil {
		pool.Close()
		return nil, errStartup("seed", err)
	}

	return pool, nil
}

// runServer mounts the router, starts the HTTP server in a goroutine,
// and blocks until SIGINT/SIGTERM triggers a graceful shutdown.
func runServer(log *slog.Logger, pool *pgxpool.Pool) {
	router := httpiface.NewRouter(log)
	router.Get("/healthz", handlers.Healthz())
	router.Get("/readyz", handlers.Readyz(pool, log))

	addr := envOrDefault(envHTTPAddr, defaultHTTPAddr)
	server := &nethttp.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: headerReadTimeout,
	}

	signalCtx, stopSignals := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT, syscall.SIGTERM,
	)
	defer stopSignals()

	go func() {
		log.Info("server.listening", "addr", addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
			log.Error("server.listen", "error", err.Error())
			stopSignals() // unblock main so it exits non-zero
		}
	}()

	<-signalCtx.Done()
	log.Info("server.shutdown.starting", "timeout_ms", shutdownTimeout.Milliseconds())

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error("server.shutdown", "error", err.Error())
		os.Exit(1)
	}
	log.Info("server.stopped")
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// errStartup tags a startup-phase failure with the step name so the
// failure log line in main keys off "startup.<step>" without each
// callsite repeating the fmt.Errorf boilerplate.
func errStartup(step string, err error) error {
	return startupError{step: step, err: err}
}

type startupError struct {
	step string
	err  error
}

func (e startupError) Error() string { return "startup." + e.step + ": " + e.err.Error() }
func (e startupError) Unwrap() error { return e.err }
