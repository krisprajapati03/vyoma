package main

import (
	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/config"
	"github.com/crew/online-pos/backend/internal/notify"
	"github.com/crew/online-pos/backend/internal/orders"
	"github.com/crew/online-pos/backend/internal/realtime"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps is handed to every module's register function.
type Deps struct {
	DB     *pgxpool.Pool
	Cfg    *config.Config
	Tokens *auth.Tokens
	Guard  *auth.Guard
	Auth   *auth.Handler
	IP     *auth.IPAccess

	Hub      *realtime.Hub
	Notifier *notify.Notifier
	Orders   *orders.Handler
}
