// Command seed creates LOCAL DEVELOPMENT demo data. It refuses to touch any database that is not on this PC.
// No password is written in the code: you choose it each time.
//
//	SEED_PASSWORD='something-long' go run ./cmd/seed             (PowerShell: $env:SEED_PASSWORD='...'; go run ./cmd/seed)
//	SEED_PIN=4821 is optional: gives the demo staff that quick-login PIN.
package main

import (
	"context"
	"log"
	"os"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/config"
	"github.com/crew/online-pos/backend/internal/db"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

const (
	crmEmail   = "admin@crm.local"
	ownerEmail = "owner@demo.local"
)

// isLocalDB is true only for a database running on this computer, whatever APP_ENV says.
func isLocalDB(url string) bool {
	c, err := pgxpool.ParseConfig(url)
	if err != nil {
		return false
	}
	switch c.ConnConfig.Host {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func main() {
	_ = godotenv.Load()
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.Env != "local" || !isLocalDB(cfg.DatabaseURL) {
		log.Fatal("seed only runs when APP_ENV=local and DATABASE_URL points to this computer")
	}
	password, pin := os.Getenv("SEED_PASSWORD"), os.Getenv("SEED_PIN")
	if len(password) < 10 {
		log.Fatal("set SEED_PASSWORD (at least 10 characters) for the demo logins")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	must := func(err error) {
		if err != nil {
			log.Fatal(err)
		}
	}

	hash, err := auth.HashPassword(password)
	must(err)
	var pinHash *string
	if pin != "" {
		h, err := auth.HashPassword(pin)
		must(err)
		pinHash = &h
	}

	tx, err := pool.Begin(ctx)
	must(err)
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `INSERT INTO crm.users (name,email,password_hash,role) VALUES ('Super Admin',$1,$2,'super_admin')
		ON CONFLICT (email) DO NOTHING`, crmEmail, hash)
	must(err)

	var brandID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM core.brands WHERE name='Demo Cafe'`).Scan(&brandID)
	if err != nil {
		must(tx.QueryRow(ctx, `INSERT INTO core.brands (name, owner_name, phone) VALUES ('Demo Cafe','Demo Owner','9999999999') RETURNING id::text`).Scan(&brandID))
	}

	var outletID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM core.outlets WHERE brand_id=$1::bigint AND code='MAIN'`, brandID).Scan(&outletID)
	if err != nil {
		must(tx.QueryRow(ctx, `INSERT INTO core.outlets (brand_id, code, name, city, state_code, status, qr_enabled)
			VALUES ($1::bigint,'MAIN','Demo Cafe - Main','Mumbai','27','active',true) RETURNING id::text`, brandID).Scan(&outletID))
	}

	var userID string
	err = tx.QueryRow(ctx, `SELECT id::text FROM core.users WHERE lower(email)=$1`, ownerEmail).Scan(&userID)
	if err != nil {
		must(tx.QueryRow(ctx, `
			INSERT INTO core.users (brand_id, name, email, password_hash, role_id)
			SELECT $1::bigint, 'Demo Owner', $2, $3, r.id FROM core.roles r WHERE r.code='owner'
			RETURNING id::text`, brandID, ownerEmail, hash).Scan(&userID))
	}
	_, err = tx.Exec(ctx, `INSERT INTO core.user_outlets (user_id, outlet_id) VALUES ($1::bigint,$2::bigint) ON CONFLICT DO NOTHING`, userID, outletID)
	must(err)

	// one demo user per role so every panel can be tried
	for _, d := range []struct{ role, name, email string }{
		{"manager", "Demo Manager", "manager@demo.local"},
		{"cashier", "Demo Cashier", "cashier@demo.local"},
		{"waiter", "Demo Waiter", "waiter@demo.local"},
		{"kitchen", "Demo Chef", "kitchen@demo.local"},
	} {
		var uid string
		err := tx.QueryRow(ctx, `SELECT id::text FROM core.users WHERE lower(email)=$1`, d.email).Scan(&uid)
		if err != nil {
			must(tx.QueryRow(ctx, `
				INSERT INTO core.users (brand_id, name, email, password_hash, pin_hash, role_id)
				SELECT $1::bigint, $2, $3, $4, $5, r.id FROM core.roles r WHERE r.code=$6
				RETURNING id::text`, brandID, d.name, d.email, hash, pinHash, d.role).Scan(&uid))
		}
		_, err = tx.Exec(ctx, `INSERT INTO core.user_outlets (user_id, outlet_id) VALUES ($1::bigint,$2::bigint) ON CONFLICT DO NOTHING`, uid, outletID)
		must(err)
	}

	must(tx.Commit(ctx))
	log.Printf("seed done: %s (CRM), %s and manager/cashier/waiter/kitchen@demo.local, all with your SEED_PASSWORD (existing users keep their old one)",
		crmEmail, ownerEmail)
}
