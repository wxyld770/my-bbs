package emailverify

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// CI provisions this disposable database with the actual production DDL.
// Two independent connection pools simulate separate application processes.
func TestMariaDBQuotaLastSlot(t *testing.T) {
	dsn := os.Getenv("EMAIL_QUOTA_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated MariaDB test database is not configured")
	}
	open := func() *gorm.DB {
		t.Helper()
		db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		pool, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = pool.Close() })
		var database string
		if err := db.Raw("SELECT DATABASE()").Scan(&database).Error; err != nil || database != "my_bbs_mail_ci" {
			t.Fatal("EMAIL_QUOTA_TEST_DSN must select the dedicated my_bbs_mail_ci DB")
		}
		return db
	}
	a, b := open(), open()
	for _, table := range []string{"email_deliveries", "email_send_budgets"} {
		if err := a.Exec("DELETE FROM " + table).Error; err != nil {
			t.Fatal(err)
		}
	}
	grant := Budget{ID: 1, TotalRemaining: 1, BudgetDate: time.Now().In(beijing).Format(time.DateOnly), DailyLimit: 1}
	if err := a.Create(&grant).Error; err != nil {
		t.Fatal(err)
	}
	mail := &testSender{}
	mini := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	key := []byte(strings.Repeat("k", 32))
	services := []*Service{New(a, client, mail, key), New(b, client, mail, key)}
	flows := []Flow{testFlow(0), testFlow(1)}
	flows[1].Purpose = "recover"
	results := make([]error, len(services))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, s := range services {
		wg.Go(func() {
			<-start
			_, results[i] = s.Send(context.Background(), flows[i], testID(i), string(rune('A'+i)))
		})
	}
	close(start)
	wg.Wait()
	if len(mail.codes) != 1 || (results[0] == nil) == (results[1] == nil) {
		t.Fatalf("submissions=%d results=%v", len(mail.codes), results)
	}
	winner := 0
	if results[0] != nil {
		winner = 1
	}
	var budget Budget
	if err := b.First(&budget).Error; err != nil || budget.TotalRemaining != 0 {
		t.Fatalf("budget after replay %+v: %v", budget, err)
	}
	// Ensure there is an accepted recovery challenge even when binding won
	// the first slot, then release both independent consumers simultaneously.
	if winner == 0 {
		if err := a.Model(&budget).Updates(map[string]any{"total_remaining": 1, "daily_limit": 2}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := services[1].Send(t.Context(), flows[1], testID(1), "B"); err != nil {
			t.Fatal(err)
		}
	}
	var mutations atomic.Int32
	code := mail.codes[len(mail.codes)-1]
	start = make(chan struct{})
	for i, s := range services {
		wg.Go(func() {
			<-start
			results[i] = s.ConsumeRecovery(t.Context(), flows[1], code, nil, func(*gorm.DB) error {
				mutations.Add(1)
				return nil
			})
		})
	}
	close(start)
	wg.Wait()
	if mutations.Load() != 1 || (results[0] == nil) == (results[1] == nil) ||
		(!errors.Is(results[0], ErrInvalidCode) && !errors.Is(results[1], ErrInvalidCode)) {
		t.Fatalf("recovery mutations=%d results=%v", mutations.Load(), results)
	}
}
