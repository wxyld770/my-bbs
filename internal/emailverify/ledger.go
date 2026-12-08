package emailverify

import (
	"context"
	"errors"
	"time"

	"my-bbs/pkg/bizerr"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	reserved        = "reserved"
	accepted        = "accepted"
	unknown         = "unknown"
	rejected        = "rejected"
	siteDailyLimit  = 100
	emailDailyLimit = 5
	ipHourlyLimit   = 20
)

var beijing = time.FixedZone("Asia/Shanghai", 8*3600)

// A grant specifies the remaining lifetime balance and a possibly smaller
// first-day allowance. Subsequent days share the remainder and the site cap.
type Budget struct {
	ID             uint8  `gorm:"primaryKey;autoIncrement:false"`
	TotalRemaining uint64 `gorm:"not null"`
	BudgetDate     string `gorm:"type:char(10);not null"`
	DailyLimit     uint   `gorm:"not null"`
}

func (Budget) TableName() string { return "email_send_budgets" }

type Delivery struct {
	ID         uint64     `gorm:"primaryKey"`
	RequestID  string     `gorm:"size:64;not null;uniqueIndex"`
	FlowKey    string     `gorm:"type:char(64);not null;index:idx_delivery_flow,priority:1"`
	EmailKey   string     `gorm:"type:char(64);not null;index:idx_delivery_email,priority:1"`
	IPKey      string     `gorm:"column:ip_key;type:char(64);not null;index:idx_delivery_ip,priority:1"`
	State      string     `gorm:"size:12;not null;index:idx_delivery_flow,priority:2;index:idx_delivery_day,priority:2"`
	ProviderID string     `gorm:"size:128;not null"`
	CreatedAt  time.Time  `gorm:"precision:3;not null;index:idx_delivery_email,priority:2;index:idx_delivery_ip,priority:2;index:idx_delivery_day,priority:1"`
	ConsumedAt *time.Time `gorm:"precision:3"`
}

func (Delivery) TableName() string { return "email_deliveries" }

// All quota mutations serialize on the singleton. A missing operator grant
// must not silently recreate a spent allocation.
func lockBudget(tx *gorm.DB) (Budget, error) {
	var b Budget
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(&b, "id = ?", 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return b, unavailable
	}
	return b, err
}

func waitSeconds(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return int((d + time.Second - 1) / time.Second)
}

func (s *Service) reserve(ctx context.Context, d *Delivery) (bool, error) {
	fresh := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		b, err := lockBudget(tx)
		if err != nil {
			return err
		}
		var prev Delivery
		err = tx.Where("request_id = ?", d.RequestID).Take(&prev).Error
		if err == nil {
			if prev.FlowKey != d.FlowKey || prev.EmailKey != d.EmailKey {
				return bizerr.ErrConflict.WithMessage("发信请求编号已使用")
			}
			*d = prev
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		now := s.now().UTC().Truncate(time.Millisecond)
		local := now.In(beijing)
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, beijing)
		tomorrow := day.Add(24 * time.Hour)
		start, err := time.ParseInLocation(time.DateOnly, b.BudgetDate, beijing)
		if err != nil || b.TotalRemaining == 0 || day.Before(start) {
			return unavailable
		}
		dayCap := uint(siteDailyLimit)
		if day.Equal(start) {
			dayCap = min(dayCap, b.DailyLimit)
		}
		// Include failed and uncertain attempts in per-address/IP throttles:
		// definitive rejections release budget but cannot create a retry loop.
		var latest Delivery
		err = tx.Select("created_at").Where("email_key = ? AND created_at > ?", d.EmailKey, now.Add(-cooldown)).Order("created_at DESC").Take(&latest).Error
		if err == nil {
			return &RetryError{waitSeconds(latest.CreatedAt.Add(cooldown).Sub(now)), "发送过于频繁，请稍后重试"}
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var sent int64
		if err := tx.Model(&Delivery{}).Where("email_key = ? AND created_at >= ?", d.EmailKey, day.UTC()).Count(&sent).Error; err != nil {
			return err
		}
		if sent >= emailDailyLimit {
			return &RetryError{waitSeconds(tomorrow.Sub(now)), "该邮箱今日发信次数已用完"}
		}
		// The 20th most recent call determines when the next call is permitted.
		var boundary Delivery
		err = tx.Select("created_at").Where("ip_key = ? AND created_at > ?", d.IPKey, now.Add(-time.Hour)).Order("created_at DESC").Offset(ipHourlyLimit - 1).Take(&boundary).Error
		if err == nil {
			return &RetryError{waitSeconds(boundary.CreatedAt.Add(time.Hour).Sub(now)), "此网络发信过于频繁，请稍后重试"}
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.Model(&Delivery{}).Where("created_at >= ? AND state <> ?", day.UTC(), rejected).Count(&sent).Error; err != nil {
			return err
		}
		if sent >= int64(dayCap) {
			return &RetryError{waitSeconds(tomorrow.Sub(now)), "今日发信额度已用完"}
		}
		d.CreatedAt = now
		if err := tx.Create(d).Error; err != nil {
			return err
		}
		fresh = true
		return tx.Model(&b).UpdateColumn("total_remaining", gorm.Expr("total_remaining - 1")).Error
	})
	return fresh, err
}

func (s *Service) finalize(ctx context.Context, d Delivery, state, providerID string) error {
	// Once the request is on the wire its billing result survives a client
	// disconnect. Shutdown or DB failure still leaves a conservative reservation.
	finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.db.WithContext(finalCtx).Transaction(func(tx *gorm.DB) error {
		b, err := lockBudget(tx)
		if err != nil {
			return err
		}
		res := tx.Model(&Delivery{}).Where("id = ? AND state = ?", d.ID, reserved).Updates(map[string]any{"state": state, "provider_id": providerID})
		if res.Error != nil {
			return res.Error
		}
		if state == rejected && res.RowsAffected == 1 {
			return tx.Model(&b).UpdateColumn("total_remaining", gorm.Expr("total_remaining + 1")).Error
		}
		return nil
	})
}
