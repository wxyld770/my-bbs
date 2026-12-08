package emailverify

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type testSender struct {
	mu    sync.Mutex
	codes []string
	fail  error
}

func (s *testSender) Send(_ context.Context, _, _, code string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.codes = append(s.codes, code)
	return "test-provider-id", s.fail
}

type fixture struct {
	service *Service
	mail    *testSender
	redis   *miniredis.Miniredis
	now     time.Time
}

func setup(t *testing.T) *fixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "mail.sqlite")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	pool.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&Budget{}, &Delivery{}); err != nil {
		t.Fatal(err)
	}
	f := &fixture{now: time.Date(2026, 12, 8, 12, 0, 0, 0, beijing), mail: &testSender{}, redis: miniredis.RunT(t)}
	persist := redis.NewClient(&redis.Options{Addr: f.redis.Addr()})
	t.Cleanup(func() { _ = persist.Close() })
	f.service = New(db, persist, f.mail, []byte(strings.Repeat("k", 32)))
	f.service.now = func() time.Time { return f.now }
	if err := db.Create(&Budget{ID: 1, TotalRemaining: 1000, BudgetDate: f.now.Format(time.DateOnly), DailyLimit: 100}).Error; err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) advance(d time.Duration) {
	f.now = f.now.Add(d)
	f.redis.FastForward(d)
}

func testFlow(i int) Flow {
	return Flow{Purpose: "bind", Subject: fmt.Sprintf("user %d", i), Email: fmt.Sprintf("member%d@example.com", i)}
}

func testID(i int) string { return fmt.Sprintf("mail-request-%08d", i) }

func (f *fixture) expectRetry(t *testing.T, fctx Flow, i int, ip string, seconds int) {
	t.Helper()
	_, err := f.service.Send(t.Context(), fctx, testID(i), ip)
	var retry *RetryError
	if !errors.As(err, &retry) || retry.Seconds != seconds {
		t.Fatalf("retry for %ds: %v", seconds, err)
	}
}

func TestSharedQuotasAndBeijingRollover(t *testing.T) {
	f := setup(t)
	f.now = time.Date(2026, 12, 8, 23, 59, 40, 0, beijing)
	flow := testFlow(1)
	if _, err := f.service.Send(t.Context(), flow, testID(1), "ip"); err != nil {
		t.Fatal(err)
	}
	f.advance(30 * time.Second)
	flow.Subject = "old-member"
	flow.Purpose = "recover"
	f.expectRetry(t, flow, 2, "other IP", 30)
	f.advance(30 * time.Second)
	for i := 2; i <= 6; i++ {
		if _, err := f.service.Send(t.Context(), flow, testID(i), "other IP"); err != nil {
			t.Fatal(err)
		}
		f.advance(time.Minute)
	}
	tomorrow := time.Date(2026, 12, 10, 0, 0, 0, 0, beijing)
	f.expectRetry(t, flow, 7, "third IP", waitSeconds(tomorrow.Sub(f.now)))
	var b Budget
	if err := f.service.db.First(&b).Error; err != nil || b.TotalRemaining != 994 {
		t.Fatalf("balance %+v %v", b, err)
	}
	if len(f.mail.codes) != 6 {
		t.Fatal("throttled delivery was submitted")
	}
}

func TestRollingHourAndSiteDailyCap(t *testing.T) {
	f := setup(t)
	for i := 0; i < 100; i++ {
		if _, err := f.service.Send(t.Context(), testFlow(i), testID(i), fmt.Sprintf("ip%d", i/20)); err != nil {
			t.Fatal(i, err)
		}
		if i == 19 {
			f.advance(5 * time.Second)
			f.expectRetry(t, testFlow(200), 200, "ip0", 3595)
		}
	}
	f.expectRetry(t, testFlow(201), 201, "other", int(12*time.Hour/time.Second)-5)
	if len(f.mail.codes) != 100 {
		t.Fatal("daily cap not enforced")
	}
}

func TestProviderFailuresAndSingleUse(t *testing.T) {
	f := setup(t)
	flow := testFlow(0)
	ctx := t.Context()
	a, err := f.service.Send(ctx, flow, testID(0), "ip")
	if err != nil || a.RetryAfter != 60 {
		t.Fatal(a, err)
	}
	first := f.mail.codes[0]
	if _, err := f.service.Send(ctx, flow, testID(0), "ip"); err != nil || len(f.mail.codes) != 1 {
		t.Fatal("duplicate was sent", err)
	}
	f.advance(time.Minute)
	f.mail.fail = ErrRejected
	if _, err := f.service.Send(ctx, flow, testID(1), "ip"); err == nil {
		t.Fatal("expected failure")
	}
	f.expectRetry(t, flow, 2, "ip", 60)
	f.advance(time.Minute)
	f.mail.fail = context.DeadlineExceeded
	if _, err := f.service.Send(ctx, flow, testID(2), "ip"); err == nil {
		t.Fatal("unknown result accepted")
	}
	if _, err := f.service.Send(ctx, flow, testID(2), "ip"); err == nil || len(f.mail.codes) != 3 {
		t.Fatal("unknown result retried")
	}
	var b Budget
	if err := f.service.db.First(&b).Error; err != nil || b.TotalRemaining != 998 {
		t.Fatalf("unexpected balance %+v: %v", b, err)
	}
	mutations := 0
	errRollback := errors.New("temporary failure")
	if err := f.service.Consume(ctx, flow, a.VerificationID, first, func(*gorm.DB) error { return errRollback }); !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.service.Consume(ctx, flow, a.VerificationID, first, func(*gorm.DB) error { mutations++; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if mutations != 1 {
		t.Fatal("duplicate account mutation")
	}
}

func TestOTPContextSupersessionAndStrikeLimit(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	flow := testFlow(1)
	r1, err := f.service.Send(ctx, flow, testID(1), "ip")
	if err != nil {
		t.Fatal(err)
	}
	code1 := f.mail.codes[0]
	never := func(*gorm.DB) error { t.Fatal("invalid challenge mutated account"); return nil }
	for _, other := range []Flow{{Purpose: "register", Subject: flow.Subject, Email: flow.Email}, {Purpose: "bind", Subject: "another", Email: flow.Email}, {Purpose: "bind", Subject: flow.Subject, Email: "another@example.com"}} {
		if err := f.service.Consume(ctx, other, r1.VerificationID, code1, never); !errors.Is(err, ErrInvalidCode) {
			t.Fatal(err)
		}
	}
	f.advance(time.Minute)
	r2, err := f.service.Send(ctx, flow, testID(2), "ip")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.Consume(ctx, flow, r1.VerificationID, code1, never); !errors.Is(err, ErrInvalidCode) {
		t.Fatal(err)
	}
	code2 := f.mail.codes[1]
	wrong := "000000"
	if wrong == code2 {
		wrong = "000001"
	}
	for i := 0; i < 5; i++ {
		if err := f.service.Consume(ctx, flow, r2.VerificationID, wrong, never); !errors.Is(err, ErrInvalidCode) {
			t.Fatal(err)
		}
	}
	if err := f.service.Consume(ctx, flow, r2.VerificationID, code2, never); !errors.Is(err, ErrInvalidCode) {
		t.Fatal(err)
	}
	f.advance(time.Minute)
	r3, err := f.service.Send(ctx, flow, testID(3), "ip")
	if err != nil {
		t.Fatal(err)
	}
	f.advance(5 * time.Minute)
	if err := f.service.Consume(ctx, flow, r3.VerificationID, f.mail.codes[2], never); !errors.Is(err, ErrInvalidCode) {
		t.Fatal(err)
	}
}

func TestRecoveryProofRequiresLatestAcceptedChallenge(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	flow := testFlow(7)
	flow.Purpose = "recover"
	applyCount := 0
	apply := func(*gorm.DB) error { applyCount++; return nil }
	if _, err := f.service.Send(ctx, flow, testID(7), "ip"); err != nil {
		t.Fatal(err)
	}
	firstCode := f.mail.codes[0]
	f.advance(time.Minute)
	f.mail.fail = ErrRejected
	if _, err := f.service.Send(ctx, flow, testID(8), "ip"); err == nil {
		t.Fatal("expected rejection")
	}
	prepareErr := errors.New("new password rejected")
	if err := f.service.ConsumeRecovery(ctx, flow, firstCode, func() error { return prepareErr }, apply); !errors.Is(err, prepareErr) {
		t.Fatalf("latest accepted challenge changed after rejection: %v", err)
	}
	f.advance(time.Minute)
	f.mail.fail = nil
	if _, err := f.service.Send(ctx, flow, testID(9), "ip"); err != nil {
		t.Fatal(err)
	}
	binding := flow
	binding.Purpose = "bind"
	code := f.mail.codes[2]
	if err := f.service.ConsumeRecovery(ctx, binding, code, nil, apply); !errors.Is(err, ErrInvalidCode) {
		t.Fatal("binding proof accepted for recovery", err)
	}
	// Hold a valid proof during preparation while a newer delivery is accepted.
	err := f.service.ConsumeRecovery(ctx, flow, code, func() error {
		f.advance(time.Minute)
		_, err := f.service.Send(ctx, flow, testID(10), "ip")
		return err
	}, apply)
	if !errors.Is(err, ErrInvalidCode) || applyCount != 0 {
		t.Fatal("superseded challenge committed", err, applyCount)
	}
	code = f.mail.codes[3]
	if err := f.service.ConsumeRecovery(ctx, flow, code, nil, apply); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConsumeRecovery(ctx, flow, code, nil, apply); !errors.Is(err, ErrInvalidCode) || applyCount != 1 {
		t.Fatal("replayed recovery proof", err, applyCount)
	}
}

type delayedFirst struct {
	Sender
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (d *delayedFirst) Send(ctx context.Context, email, purpose, code string) (string, error) {
	first := false
	d.once.Do(func() { first = true; close(d.started) })
	if first {
		select {
		case <-d.release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return d.Sender.Send(ctx, email, purpose, code)
}

func TestDelayedProviderCannotReactivateSupersededCode(t *testing.T) {
	f := setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	provider := &delayedFirst{Sender: f.mail, started: make(chan struct{}), release: make(chan struct{})}
	f.service.sender = provider
	flow := testFlow(0)
	firstResult := make(chan error, 1)
	go func() { _, err := f.service.Send(ctx, flow, testID(0), "ip"); firstResult <- err }()
	<-provider.started
	f.advance(time.Minute)
	if _, err := f.service.Send(ctx, flow, testID(1), "ip"); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	if err := <-firstResult; err != nil {
		t.Fatal(err)
	}
	if err := f.service.Consume(ctx, flow, testID(0), f.mail.codes[1], func(*gorm.DB) error { t.Fatal("old code reactivated"); return nil }); !errors.Is(err, ErrInvalidCode) {
		t.Fatal(err)
	}
	if err := f.service.Consume(ctx, flow, testID(1), f.mail.codes[0], func(*gorm.DB) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestInitialDayGrantAndUnavailableBudget(t *testing.T) {
	f := setup(t)
	db := f.service.db
	if err := db.Model(&Budget{}).Where("id = 1").Updates(map[string]any{"daily_limit": 1, "total_remaining": 2}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Send(t.Context(), testFlow(1), testID(1), "ip"); err != nil {
		t.Fatal(err)
	}
	f.expectRetry(t, testFlow(2), 2, "ip", 12*3600)
	f.advance(24 * time.Hour)
	if _, err := f.service.Send(t.Context(), testFlow(2), testID(2), "ip"); err != nil {
		t.Fatal(err)
	}
	f.advance(24 * time.Hour)
	if _, err := f.service.Send(t.Context(), testFlow(3), testID(3), "ip"); err == nil {
		t.Fatal("exhausted lifetime budget reset")
	}
	if err := db.Delete(&Budget{}, 1).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Send(t.Context(), testFlow(3), testID(3), "ip"); err == nil || len(f.mail.codes) != 2 {
		t.Fatal("missing budget allowed sending")
	}
}
