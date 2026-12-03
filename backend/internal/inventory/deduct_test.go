package inventory

import (
	"context"
	"math"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Integration test: needs DATABASE_URL pointing at a migrated + seeded database (skipped otherwise).
// Everything runs in one transaction that is rolled back at the end.
func TestDeductForOrder(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	var outlet, brand string
	if err = tx.QueryRow(ctx, `SELECT id::text, brand_id::text FROM core.outlets ORDER BY created_at LIMIT 1`).Scan(&outlet, &brand); err != nil {
		t.Fatal(err)
	}
	var cat, item, flour, oil, order string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(tx.QueryRow(ctx, `INSERT INTO catalog.categories (brand_id, name) VALUES ($1::bigint,'T cat') RETURNING id::text`, brand).Scan(&cat))
	must(tx.QueryRow(ctx, `INSERT INTO catalog.items (brand_id, category_id, name, price) VALUES ($1::bigint,$2::bigint,'T dish',10000) RETURNING id::text`, brand, cat).Scan(&item))
	must(tx.QueryRow(ctx, `INSERT INTO inventory.materials (outlet_id,name,unit,current_stock,cost_per_unit) VALUES ($1::bigint,'T flour','kg',1,5000) RETURNING id::text`, outlet).Scan(&flour))
	must(tx.QueryRow(ctx, `INSERT INTO inventory.materials (outlet_id,name,unit,current_stock,cost_per_unit) VALUES ($1::bigint,'T oil','l',10,12000) RETURNING id::text`, outlet).Scan(&oil))
	_, err = tx.Exec(ctx, `INSERT INTO inventory.recipe_lines (outlet_id,item_id,material_id,quantity) VALUES ($1::bigint,$2::bigint,$3::bigint,0.25),($1::bigint,$2::bigint,$4::bigint,0.05)`, outlet, item, flour, oil)
	must(err)
	must(tx.QueryRow(ctx, `INSERT INTO pos.orders (outlet_id, order_no, order_date, order_type, status) VALUES ($1::bigint, 99999, '2000-01-01', 'takeaway', 'paid') RETURNING id::text`, outlet).Scan(&order))
	// 3 active portions (2 + 1 lines) and 5 voided portions that must be ignored
	_, err = tx.Exec(ctx, `INSERT INTO pos.order_items (order_id,item_id,name,unit_price,quantity,status) VALUES
		($1::bigint,$2::bigint,'T dish',10000,2,'active'), ($1::bigint,$2::bigint,'T dish',10000,1,'active'), ($1::bigint,$2::bigint,'T dish',10000,5,'void')`, order, item)
	must(err)

	h := New(nil)
	must(h.DeductForOrder(ctx, tx, order))
	must(h.DeductForOrder(ctx, tx, order)) // idempotent: second call must not deduct again

	stock := func(id string) float64 {
		var s float64
		must(tx.QueryRow(ctx, `SELECT current_stock::float8 FROM inventory.materials WHERE id=$1::bigint`, id).Scan(&s))
		return s
	}
	if got := stock(flour); math.Abs(got-(1-0.75)) > 1e-9 {
		t.Fatalf("flour stock = %v, want 0.25", got)
	}
	if got := stock(oil); math.Abs(got-(10-0.15)) > 1e-9 {
		t.Fatalf("oil stock = %v, want 9.85", got)
	}
	var n int
	must(tx.QueryRow(ctx, `SELECT count(*) FROM inventory.movements WHERE type='sale' AND ref_id=$1::bigint`, order).Scan(&n))
	if n != 2 {
		t.Fatalf("sale movements = %d, want 2", n)
	}

	// negative stock is allowed and flagged by the ledger balance
	var order2 string
	must(tx.QueryRow(ctx, `INSERT INTO pos.orders (outlet_id, order_no, order_date, order_type, status) VALUES ($1::bigint, 99998, '2000-01-01', 'takeaway', 'paid') RETURNING id::text`, outlet).Scan(&order2))
	_, err = tx.Exec(ctx, `INSERT INTO pos.order_items (order_id,item_id,name,unit_price,quantity) VALUES ($1::bigint,$2::bigint,'T dish',10000,4)`, order2, item)
	must(err)
	must(h.DeductForOrder(ctx, tx, order2))
	if got := stock(flour); got >= 0 {
		t.Fatalf("flour stock = %v, want negative", got)
	}
}
