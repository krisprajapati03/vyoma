// Command seed creates LOCAL DEVELOPMENT demo data. Never run it on production.
//
//	go run ./cmd/seed
package main

import (
	"context"
	"log"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/config"
	"github.com/crew/online-pos/backend/internal/db"
	"github.com/joho/godotenv"
)

const (
	crmEmail   = "admin@crm.local"
	crmPass    = "Admin@12345"
	ownerEmail = "owner@demo.local"
	ownerPass  = "Owner@12345"
)

func main() {
	_ = godotenv.Load()
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.Env != "local" {
		log.Fatal("seed only runs when APP_ENV=local")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	crmHash, _ := auth.HashPassword(crmPass)
	ownerHash, _ := auth.HashPassword(ownerPass)

	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer tx.Rollback(ctx)

	must := func(err error) {
		if err != nil {
			log.Fatal(err)
		}
	}

	_, err = tx.Exec(ctx, `INSERT INTO crm.users (name,email,password_hash,role) VALUES ('Super Admin',$1,$2,'super_admin')
		ON CONFLICT (email) DO NOTHING`, crmEmail, crmHash)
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
			RETURNING id::text`, brandID, ownerEmail, ownerHash).Scan(&userID))
	}
	_, err = tx.Exec(ctx, `INSERT INTO core.user_outlets (user_id, outlet_id) VALUES ($1::bigint,$2::bigint) ON CONFLICT DO NOTHING`, userID, outletID)
	must(err)

	// one demo user per role so every panel can be tried (password = Role@12345, staff also get PIN 1234)
	for _, d := range []struct{ role, name, email, pass string }{
		{"manager", "Demo Manager", "manager@demo.local", "Manager@12345"},
		{"cashier", "Demo Cashier", "cashier@demo.local", "Cashier@12345"},
		{"waiter", "Demo Waiter", "waiter@demo.local", "Waiter@12345"},
		{"kitchen", "Demo Chef", "kitchen@demo.local", "Kitchen@12345"},
	} {
		h, _ := auth.HashPassword(d.pass)
		pin, _ := auth.HashPassword("1234")
		var uid string
		err := tx.QueryRow(ctx, `SELECT id::text FROM core.users WHERE lower(email)=$1`, d.email).Scan(&uid)
		if err != nil {
			must(tx.QueryRow(ctx, `
				INSERT INTO core.users (brand_id, name, email, password_hash, pin_hash, role_id)
				SELECT $1::bigint, $2, $3, $4, $5, r.id FROM core.roles r WHERE r.code=$6
				RETURNING id::text`, brandID, d.name, d.email, h, pin, d.role).Scan(&uid))
		}
		_, err = tx.Exec(ctx, `INSERT INTO core.user_outlets (user_id, outlet_id) VALUES ($1::bigint,$2::bigint) ON CONFLICT DO NOTHING`, uid, outletID)
		must(err)
	}

	must(tx.Commit(ctx))
	log.Printf("seed done.\n  CRM login   : %s / %s\n  Owner login : %s / %s\n  Staff logins: manager@ / cashier@ / waiter@ / kitchen@demo.local with Manager@12345, Cashier@12345, Waiter@12345, Kitchen@12345 (PIN 1234)",
		crmEmail, crmPass, ownerEmail, ownerPass)
}
