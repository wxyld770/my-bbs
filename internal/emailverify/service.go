// Package emailverify issues and consumes one-time e-mail challenges.
package emailverify

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"time"

	"my-bbs/pkg/bizerr"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const (
	codeLifetime = 5 * time.Minute
	cooldown     = time.Minute
	maxAttempts  = 5
)

var (
	// ErrRejected means the provider definitively did not accept this message.
	// A network timeout, for example, must not be classified as a rejection.
	ErrRejected    = errors.New("mail provider rejected message")
	ErrInvalidCode = bizerr.ErrBadRequest.WithMessage("验证码无效或已过期")
	unavailable    = bizerr.ErrServiceUnavailable.WithMessage("邮件验证暂不可用，请稍后再试")
	validID        = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)
	validCode      = regexp.MustCompile(`^[0-9]{6}$`)
)

func ValidRequestID(id string) bool { return validID.MatchString(id) }

type Sender interface {
	Send(ctx context.Context, email, purpose, code string) (providerID string, err error)
}

type Flow struct {
	Purpose string
	Subject string
	Email   string
}

type Receipt struct {
	VerificationID string `json:"verification_id"`
	RetryAfter     int    `json:"retry_after"`
}

// RetryError carries the wait time for the Retry-After header.
type RetryError struct {
	Seconds int
	Reason  string
}

func (e *RetryError) Error() string { return e.Reason }
func (e *RetryError) Unwrap() error { return bizerr.ErrTooManyRequests.WithMessage(e.Reason) }

type Service struct {
	db      *gorm.DB
	persist redis.Cmdable
	sender  Sender
	key     []byte
	now     func() time.Time
}

func New(db *gorm.DB, persist redis.Cmdable, sender Sender, key []byte) *Service {
	return &Service{db: db, persist: persist, sender: sender, key: append([]byte(nil), key...), now: time.Now}
}

func (s *Service) configured() bool {
	return s != nil && s.db != nil && s.persist != nil && s.sender != nil && len(s.key) >= 32
}

// All callers provide the canonical email, and derive Subject on the server.
func (s *Service) fingerprint(fields ...string) string {
	hash := hmac.New(sha256.New, s.key)
	for _, f := range fields {
		fmt.Fprintf(hash, "%d:", len(f))
		hash.Write([]byte(f))
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func (s *Service) Send(ctx context.Context, flow Flow, requestID, ip string) (Receipt, error) {
	if !s.configured() {
		return Receipt{}, unavailable
	}
	if !ValidRequestID(requestID) || flow.Email == "" || flow.Subject == "" || (flow.Purpose != "bind" && flow.Purpose != "recover") {
		return Receipt{}, bizerr.ErrBadRequest.WithMessage("发信请求无效")
	}
	delivery := Delivery{RequestID: requestID, FlowKey: s.fingerprint("flow", flow.Purpose, flow.Subject), EmailKey: s.fingerprint("email", flow.Email), IPKey: s.fingerprint("ip", ip), State: reserved}
	fresh, err := s.reserve(ctx, &delivery)
	if err != nil {
		return Receipt{}, err
	}
	if !fresh {
		return s.receipt(delivery)
	}

	value, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return Receipt{}, s.failBeforeSend(ctx, delivery, err)
	}
	code := fmt.Sprintf("%06d", value.Int64())
	// Stage the short-lived secret before the network call. Only a delivery
	// marked accepted in the ledger can ever be used for account changes.
	digest := s.fingerprint("otp", requestID, code)
	ttl := delivery.CreatedAt.Add(codeLifetime).Sub(s.now())
	if ttl.Milliseconds() < 1 {
		return Receipt{}, s.failBeforeSend(ctx, delivery, ErrInvalidCode)
	}
	if err := stageOTP.Run(ctx, s.persist, []string{s.otpKey(delivery.FlowKey, delivery.EmailKey, requestID)}, digest, ttl.Milliseconds()).Err(); err != nil {
		return Receipt{}, s.failBeforeSend(ctx, delivery, err)
	}
	providerID, sendErr := s.sender.Send(ctx, flow.Email, flow.Purpose, code)
	state := accepted
	if sendErr != nil {
		state = unknown
		if errors.Is(sendErr, ErrRejected) {
			state = rejected
		}
	}
	if err := s.finalize(ctx, delivery, state, providerID); err != nil {
		return Receipt{}, err
	}
	delivery.State = state
	return s.receipt(delivery)
}

func (s *Service) failBeforeSend(ctx context.Context, d Delivery, cause error) error {
	if err := s.finalize(ctx, d, rejected, ""); err != nil {
		return err
	}
	return errors.Join(unavailable, cause)
}

func (s *Service) receipt(d Delivery) (Receipt, error) {
	switch d.State {
	case accepted:
		if !s.now().Before(d.CreatedAt.Add(codeLifetime)) {
			return Receipt{}, ErrInvalidCode
		}
		return Receipt{VerificationID: d.RequestID, RetryAfter: waitSeconds(d.CreatedAt.Add(cooldown).Sub(s.now()))}, nil
	case reserved, unknown:
		return Receipt{}, bizerr.ErrServiceUnavailable.WithMessage("发信结果待确认，请稍后使用同一请求重试")
	default:
		return Receipt{}, unavailable
	}
}

func (s *Service) otpKey(flowKey, emailKey, id string) string {
	return "email:otp:" + s.fingerprint("challenge", flowKey, emailKey, id)
}

var stageOTP = redis.NewScript(`
redis.call('HSET', KEYS[1], 'digest', ARGV[1], 'failed', '0')
return redis.call('PEXPIRE', KEYS[1], ARGV[2])
`)

var verifyOTP = redis.NewScript(`
local digest = redis.call('HGET', KEYS[1], 'digest')
if not digest then return 0 end
if digest == ARGV[1] then return 1 end
if redis.call('HINCRBY', KEYS[1], 'failed', 1) >= tonumber(ARGV[2]) then
    redis.call('DEL', KEYS[1])
end
return 0
`)

// Consume permits the binding screen to acknowledge an already successful bind.
func (s *Service) Consume(ctx context.Context, flow Flow, id, code string, apply func(*gorm.DB) error) error {
	return s.consume(ctx, flow, id, code, nil, apply)
}

func (s *Service) consume(ctx context.Context, flow Flow, id, code string, prepare func() error, apply func(*gorm.DB) error) error {
	if !s.configured() {
		return unavailable
	}
	if !ValidRequestID(id) || !validCode.MatchString(code) || apply == nil {
		return ErrInvalidCode
	}
	flowKey, emailKey := s.fingerprint("flow", flow.Purpose, flow.Subject), s.fingerprint("email", flow.Email)
	// Wrong accounts or purposes have separate Redis keys, so their attempts
	// cannot consume the intended recipient's verification attempts.
	key := s.otpKey(flowKey, emailKey, id)
	ok, err := verifyOTP.Run(ctx, s.persist, []string{key}, s.fingerprint("otp", id, code), strconv.Itoa(maxAttempts)).Int()
	if err != nil {
		return errors.Join(unavailable, err)
	}
	if ok != 1 {
		return ErrInvalidCode
	}
	// Password hashing requires a valid proof and runs outside the shared budget lock.
	if prepare != nil {
		if err := prepare(); err != nil {
			return err
		}
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the same row as send finalization so that a newer challenge cannot
		// become active between selection of the latest delivery and commit.
		if _, err := lockBudget(tx); err != nil {
			return err
		}
		d, err := latestAccepted(tx, flowKey)
		if err != nil {
			return err
		}
		now := s.now()
		if d.RequestID != id || d.EmailKey != emailKey || !now.Before(d.CreatedAt.Add(codeLifetime)) {
			return ErrInvalidCode
		}
		if d.ConsumedAt != nil {
			if flow.Purpose == "recover" {
				return ErrInvalidCode
			}
			return nil
		}
		if err := apply(tx); err != nil {
			return err
		}
		return tx.Model(&d).Update("consumed_at", now.UTC()).Error
	})
}

func latestAccepted(db *gorm.DB, flowKey string) (Delivery, error) {
	var d Delivery
	err := db.Where("flow_key = ? AND state = ?", flowKey, accepted).Order("id DESC").Take(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return d, ErrInvalidCode
	}
	return d, err
}

// Recovery can be completed on a different device or after an administrator
// sent the mail. Resolve the receipt server-side; Consume rechecks it under lock.
func (s *Service) ConsumeRecovery(ctx context.Context, flow Flow, code string, prepare func() error, apply func(*gorm.DB) error) error {
	if !s.configured() {
		return unavailable
	}
	if flow.Purpose != "recover" || !validCode.MatchString(code) {
		return ErrInvalidCode
	}
	d, err := latestAccepted(s.db.WithContext(ctx), s.fingerprint("flow", flow.Purpose, flow.Subject))
	if err != nil {
		return err
	}
	if d.ConsumedAt != nil || !s.now().Before(d.CreatedAt.Add(codeLifetime)) {
		return ErrInvalidCode
	}
	return s.consume(ctx, flow, d.RequestID, code, prepare, apply)
}
