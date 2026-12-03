package crm

import (
	"crypto/rand"
	"math/big"
	"strings"
	"time"
)

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' || n > 100000000 {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// likePattern escapes % and _ for an ILIKE search.
func likePattern(s string) string {
	s = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
	return "%" + s + "%"
}

// ---------------- random credentials ----------------

const pwAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789"

func randInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err)
	}
	return int(v.Int64())
}

// tempPassword makes a random 14 character password: upper, lower, digit and a symbol are guaranteed.
func tempPassword() string {
	b := make([]byte, 0, 14)
	b = append(b, "ABCDEFGHJKLMNPQRSTUVWXYZ"[randInt(24)], "abcdefghijkmnpqrstuvwxyz"[randInt(24)],
		"23456789"[randInt(8)], "@#$%"[randInt(4)])
	for len(b) < 14 {
		b = append(b, pwAlphabet[randInt(len(pwAlphabet))])
	}
	// shuffle
	for i := len(b) - 1; i > 0; i-- {
		j := randInt(i + 1)
		b[i], b[j] = b[j], b[i]
	}
	return string(b)
}

func tempPIN() string {
	b := make([]byte, 6)
	for i := range b {
		b[i] = byte('0' + randInt(10))
	}
	return string(b)
}

// ---------------- India time ----------------

var ist = time.FixedZone("IST", 5*3600+1800)

func todayIST() string { return time.Now().In(ist).Format("2006-01-02") }

// financialYear: 2025-04-01..2026-03-31 -> "25-26"
func financialYear(t time.Time) string {
	t = t.In(ist)
	y := t.Year()
	if t.Month() < time.April {
		y--
	}
	return twoDigits(y) + "-" + twoDigits(y+1)
}

func twoDigits(y int) string {
	y %= 100
	return string([]byte{byte('0' + y/10), byte('0' + y%10)})
}

// effStatus: a trial/active/past_due subscription whose ends_at has passed is shown as expired.
const effStatus = `CASE WHEN s.status IN ('trial','active','past_due') AND s.ends_at < now() THEN 'expired' ELSE s.status END`

// curSub is a LATERAL join giving the current subscription of brand b (alias b): the latest
// non-cancelled one, else the latest cancelled one.
const curSub = `LEFT JOIN LATERAL (
	SELECT s.id, s.plan_id, s.billing_cycle, s.starts_at, s.ends_at, s.status AS raw_status, ` + effStatus + ` AS eff, s.extra_users,
	       p.name AS plan_name, p.code AS plan_code, p.price_monthly, p.price_yearly, p.max_outlets, p.max_users,
	       p.extra_user_monthly, p.extra_user_yearly
	FROM crm.subscriptions s JOIN crm.plans p ON p.id=s.plan_id
	WHERE s.brand_id=b.id ORDER BY (s.status<>'cancelled') DESC, s.created_at DESC LIMIT 1) cs ON true`

// addCycle adds one billing cycle to a time.
func addCycle(t time.Time, cycle string) time.Time {
	if cycle == "yearly" {
		return t.AddDate(1, 0, 0)
	}
	return t.AddDate(0, 1, 0)
}

// gst18 returns the 18% GST of an amount in paise, rounded half up.
func gstOf(amount int64, bp int) int64 { return (amount*int64(bp) + 5000) / 10000 }
