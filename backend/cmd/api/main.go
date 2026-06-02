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
// Phase 3+ tasks extended this main: T041 wired US1 use cases + GET
// /items + POST /reservations, T057 wired US2 DELETE, and T065 wired the
// real WebSocket hub as the shared broadcaster and mounted GET /ws.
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

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/logging"
	pg "github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/postgres"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/ticker"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/ws"
	httpiface "github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/dto"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/handlers"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/middleware"
)

const (
	envHTTPAddr       = "HTTP_ADDR"
	envTickInterval   = "EXPIRATION_TICK_INTERVAL"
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

	signalCtx, stopSignals := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT, syscall.SIGTERM,
	)
	defer stopSignals()

	// The WebSocket hub is the real broadcaster (T065), shared by the use
	// cases, the reclaim ticker, and the GET /ws handler so every state
	// change fans out to all connected dashboards. Its Run goroutine is
	// bound to signalCtx and stops with the server.
	hub := ws.NewHub(log, time.Now, dto.WSEventPayload)
	go hub.Run(signalCtx)

	wireBusinessRoutes(router, pool, hub, log)
	startTicker(signalCtx, pool, hub, log)
	router.Get("/ws", handlers.WebSocket(hub, log))

	addr := envOrDefault(envHTTPAddr, defaultHTTPAddr)
	server := &nethttp.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: headerReadTimeout,
	}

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

// wireBusinessRoutes builds the US1/US2 use cases from the real adapters
// and registers their routes. The shared dependencies (repositories, clock,
// broadcaster) are constructed once and injected: ListInventory reads via
// the pool, ReserveItem and ReleaseReservation run inside the UnitOfWork.
// POST /reservations sits behind the Idempotency-Key middleware (T038);
// GET /items and DELETE /reservations/{id} need no middleware beyond the
// cross-cutting stack.
//
// bc is the shared ports.Broadcaster — the real WebSocket hub since T065,
// so a reserve or release fans out to every connected dashboard.
func wireBusinessRoutes(router *chi.Mux, pool *pgxpool.Pool, bc ports.Broadcaster, log *slog.Logger) {
	uow := pg.NewUnitOfWork(pool)
	itemRepo := pg.NewItemRepository(pool)
	reservationRepo := pg.NewReservationRepository()
	idempotencyRepo := pg.NewIdempotencyRepository()
	clock := ports.RealClock{}

	listInventory := usecases.NewListInventory(itemRepo)
	reserveItem := usecases.NewReserveItem(
		uow, itemRepo, reservationRepo, idempotencyRepo,
		clock, bc, dto.MarshalReservation, log,
	)
	releaseReservation := usecases.NewReleaseReservation(
		uow, itemRepo, reservationRepo, clock, bc, log,
	)

	router.Get("/items", handlers.ListInventory(listInventory, log))
	router.With(middleware.IdempotencyKey).
		Post("/reservations", handlers.CreateReservation(reserveItem, log))
	router.Delete("/reservations/{id}", handlers.ReleaseReservation(releaseReservation, log))
}

// startTicker builds the ReclaimExpired use case and launches the 5 s tick
// in a goroutine bound to ctx, so SIGINT/SIGTERM stops it together with
// the HTTP server. The interval comes from EXPIRATION_TICK_INTERVAL
// (default 5 s); an unparseable or non-positive value falls back to the
// default with a WARN rather than failing startup. bc is the shared hub
// (T065) so expirations broadcast inventory.updated / reservation.expired.
func startTicker(ctx context.Context, pool *pgxpool.Pool, bc ports.Broadcaster, log *slog.Logger) {
	reclaim := usecases.NewReclaimExpired(
		pg.NewUnitOfWork(pool),
		pg.NewItemRepository(pool),
		pg.NewReservationRepository(),
		bc,
		log,
	)
	interval := tickInterval(log)
	tk := ticker.NewTicker(reclaim, interval, log)
	go tk.Start(ctx)
}

// tickInterval resolves EXPIRATION_TICK_INTERVAL to a positive duration,
// defaulting to ticker.DefaultInterval.
func tickInterval(log *slog.Logger) time.Duration {
	raw := os.Getenv(envTickInterval)
	if raw == "" {
		return ticker.DefaultInterval
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		log.Warn("ticker.interval.invalid",
			"value", raw, "fallback", ticker.DefaultInterval.String())
		return ticker.DefaultInterval
	}
	return d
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
