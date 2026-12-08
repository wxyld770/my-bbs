package api_test

import (
	"crypto/rand"
	"net/http"
	"testing"
	"time"

	"my-bbs/internal/emailverify"
	"my-bbs/internal/model"

	"gorm.io/gorm"
)

const (
	recoveryCodePath    = "/api/password-recovery/code"
	recoveryConfirmPath = "/api/password-recovery/confirm"
)

// Fake transport can receive the mail just before the worker commits acceptance.
func waitForRecoveryMail(t *testing.T, r *mailTestRouter, db *gorm.DB, email string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if code, ok := r.outbox.codes.Load(email); ok {
			var accepted int64
			if err := db.Model(&emailverify.Delivery{}).Where("state = ?", "accepted").Count(&accepted).Error; err != nil {
				t.Fatal(err)
			}
			if accepted != 0 {
				return code.(string)
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("recovery mail was not accepted")
	return ""
}

func TestAPI_PublicRecoveryUsesVerifiedPairAndConsumesCodeOnce(t *testing.T) {
	r, db := setupTestRouter(t)
	const username = "registered-reader"
	const email = "verified@example.test"
	target := registerAndLoginAdminTestUser(t, r, username)
	id := adminTestCurrentUserID(t, r, target)
	if err := db.Model(&model.User{}).Where("id = ?", id).Updates(map[string]any{"email": email, "email_verified_at": time.Now()}).Error; err != nil {
		t.Fatal(err)
	}

	var acceptedBody string
	for _, pair := range []struct{ username, email string }{
		{"unknown-reader", email}, {"admin", email}, {username, "other@example.test"}, {username, email},
	} {
		w := doJSON(t, r, http.MethodPost, recoveryCodePath, "", map[string]string{"username": pair.username, "email": pair.email, "request_id": rand.Text()})
		if w.Code != http.StatusAccepted {
			t.Fatalf("request: %d %s", w.Code, w.Body.String())
		}
		if acceptedBody == "" {
			acceptedBody = w.Body.String()
		}
		if w.Body.String() != acceptedBody || decodeResp(t, w)["data"] != nil {
			t.Fatal("request response revealed account eligibility")
		}
	}
	code := waitForRecoveryMail(t, r, db, email)
	var count int64
	if err := db.Model(&emailverify.Delivery{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("deliveries=%d err=%v", count, err)
	}
	if w := doJSON(t, r, http.MethodGet, "/api/user/me", target, nil); w.Code != http.StatusOK {
		t.Fatalf("send revoked session: %d", w.Code)
	}

	confirm := func(username, email, code, password string) (int, string) {
		w := doJSON(t, r, http.MethodPost, recoveryConfirmPath, "", map[string]string{"username": username, "email": email, "email_code": code, "new_password": password})
		return w.Code, w.Body.String()
	}
	status, invalid := confirm("unknown-reader", email, code, "new-password")
	if status != http.StatusBadRequest {
		t.Fatalf("unknown account confirm status %d", status)
	}
	if s, msg := confirm(username, "other@example.test", code, "new-password"); s != status || msg != invalid {
		t.Fatalf("wrong email produced distinguishable error: %d %s", s, msg)
	}
	if s, msg := confirm(username, email, code, "new-password"); s != http.StatusOK {
		t.Fatalf("confirm: %d %s", s, msg)
	}
	if s, msg := confirm(username, email, code, "different-password"); s != status || msg != invalid {
		t.Fatalf("replayed code: %d %s", s, msg)
	}
	loginAPIUser(t, r, username, "new-password")
}
