package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/config"
	"github.com/crew/online-pos/backend/internal/crm"
	"github.com/crew/online-pos/backend/internal/db"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/crew/online-pos/backend/internal/mail"
	"github.com/crew/online-pos/backend/internal/notify"
	"github.com/crew/online-pos/backend/internal/orders"
	"github.com/crew/online-pos/backend/internal/push"
	"github.com/crew/online-pos/backend/internal/qr"
	"github.com/crew/online-pos/backend/internal/razorpay"
	"github.com/crew/online-pos/backend/internal/realtime"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/joho/godotenv"
)

func main() {
	_ = godotenv.Load() // optional .env file for local development

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	if err := db.Migrate("migrations", cfg.MigrateURL); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	tokens := auth.NewTokens(cfg.JWTSecret, cfg.AccessTTL)
	ipAccess := auth.NewIPAccess(pool)
	authH := auth.NewHandler(pool, tokens, cfg.RefreshTTL, ipAccess)
	authH.Reset = auth.PasswordReset{CRMURL: cfg.CRMURL, AdminEmail: cfg.CRMAdminResetEmail, LogLink: cfg.Env == "local"}
	if cfg.BrevoAPIKey != "" && cfg.MailFrom != "" {
		authH.Reset.Send = mail.Brevo{APIKey: cfg.BrevoAPIKey, From: cfg.MailFrom}.Send
	}
	guard := auth.NewGuard(pool, tokens, ipAccess)
	hub := realtime.NewHub()
	notifier := notify.New(pool, hub)
	pusher, err := push.New(ctx, pool, cfg.PushContact)
	if err != nil {
		log.Fatalf("push: %v", err)
	}
	notifier.Push = pusher
	vault := razorpay.NewVault(cfg.JWTSecret)
	ordersH := orders.New(pool, notifier)
	d := &Deps{DB: pool, Cfg: cfg, Tokens: tokens, Guard: guard, Auth: authH, IP: ipAccess, Hub: hub, Notifier: notifier, Orders: ordersH,
		Push: pusher, Vault: vault, QR: qr.New(pool, ordersH, notifier, vault, cfg.RazorpayURL)}

	r := chi.NewRouter()
	r.Use(middleware.RequestID, auth.ClientIPMiddleware(cfg.ClientIPHeader, cfg.ClientIPSkip), middleware.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.CORSOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Authorization", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	health := func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			httpx.Error(w, http.StatusServiceUnavailable, "database down")
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
	// livez never touches the database. The keep-alive ping and the "wake the server" call use it, so they
	// do not keep a scale-to-zero database (Neon, Prisma) awake 24 hours a day.
	livez := func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
	r.Get("/livez", livez)
	r.Get("/api/livez", livez)
	r.Get("/health", health)
	r.Get("/api/health", health) // reachable through the frontend's /api proxy, so the app can poll it while the server wakes up

	r.Route("/api", func(r chi.Router) {
		// live events stream: long-lived, so it sits OUTSIDE the request timeout (it is guarded by a one-time ticket)
		r.Get("/stream", hub.Stream)

		r.Group(func(r chi.Router) {
			r.Use(middleware.Timeout(30 * time.Second))
			// ---- POS staff auth
			r.Post("/auth/login", authH.Login)
			r.Post("/auth/pin-login", authH.PinLogin)
			r.Post("/auth/refresh", authH.Refresh)
			r.Post("/auth/logout", authH.Logout)

			// ---- CRM staff auth
			r.Post("/crm/auth/login", authH.CRMLogin)
			r.Post("/crm/auth/forgot-password", authH.CRMForgotPassword)
			r.Post("/crm/auth/reset-password", authH.CRMResetPassword)

			// ---- public (customer QR menu)
			registerPublic(r, d)

			// ---- restaurant staff: every request re-checks the user and permissions in the database
			r.Group(func(r chi.Router) {
				r.Use(guard.RequireUser())
				registerBrandRoutes(r, d)

				r.Group(func(r chi.Router) {
					r.Use(guard.Outlet())
					registerOutletRoutes(r, d)
					registerOrders(r, d)
					registerInventory(r, d)
					registerHR(r, d)
					registerReports(r, d)
					registerLoyalty(r, d)
				})
			})

			// ---- CRM staff (your company)
			r.Group(func(r chi.Router) {
				r.Use(tokens.Require(auth.KindCRM))
				r.Get("/crm/me", func(w http.ResponseWriter, r *http.Request) {
					c := auth.FromContext(r.Context())
					httpx.JSON(w, http.StatusOK, map[string]any{"id": c.Subject, "role": c.Role})
				})
				registerCRM(r, d)
			})
		})
	})

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go keepAlive(ctx)
	go d.QR.RunPayments(ctx)           // finds payments of guests who closed the page right after paying
	go crm.New(pool).RunLifecycle(ctx) // lead stages follow each restaurant's subscription (trial ended, not renewed...)
	go func() {
		log.Printf("API listening on %s (%s)", cfg.HTTPAddr, cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
