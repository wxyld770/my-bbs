package api_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"my-bbs/internal/emailverify"
	"my-bbs/internal/model"
	"my-bbs/internal/modules/user"
	"my-bbs/internal/router"
	"my-bbs/pkg/bcrypt"
	"my-bbs/pkg/bizerr"
	"my-bbs/tests/testutil"

	"github.com/gin-gonic/gin"
)

type mailTestRouter struct {
	*gin.Engine
	outbox *testMailbox
}

type testMailbox struct {
	codes sync.Map
}

func (m *testMailbox) Send(_ context.Context, address, purpose, code string) (string, error) {
	m.codes.Store(address, code)
	return "test-provider-id", nil
}

func TestAPI_BindLegacyMutedUserAndKeepEmailPrivate(t *testing.T) {
	r, db := setupTestRouter(t)
	hashed, err := bcrypt.HashPassword("password1")
	if err != nil {
		t.Fatal(err)
	}
	user := &model.User{Username: "legacy", Password: hashed}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(user).Update("status", model.UserStatusMuted).Error; err != nil {
		t.Fatal(err)
	}
	token := loginAPIUser(t, r, "legacy", "password1")
	other := loginAPIUser(t, r, "admin", "password1")
	email := "reader+wild@example.com"
	input := map[string]string{
		"current_password": "wrong", "email": strings.ToUpper(email), "request_id": rand.Text(),
	}
	post := func(path, jwt string, body any) int {
		return doJSON(t, r, http.MethodPost, path, jwt, body).Code
	}
	if status := post("/api/user/email/code", token, input); status != http.StatusBadRequest {
		t.Fatalf("incorrect password status %d", status)
	}
	input["current_password"] = "password1"
	w := doJSON(t, r, http.MethodPost, "/api/user/email/code", token, input)
	if w.Code != http.StatusOK {
		t.Fatalf("bind code %d %s", w.Code, w.Body.String())
	}
	code, ok := r.outbox.codes.Load(email)
	if !ok {
		t.Fatal("binding email not received at canonical address")
	}
	proof := map[string]string{"verification_id": decodeResp(t, w)["data"].(map[string]any)["verification_id"].(string), "email": email, "email_code": code.(string)}
	duplicate := doJSON(t, r, http.MethodPost, "/api/user/email/code", other, map[string]string{
		"current_password": "password1", "email": email, "request_id": rand.Text(),
	})
	if duplicate.Code != 429 || duplicate.Header().Get("Retry-After") == "" {
		t.Fatalf("expected same-email cooldown across accounts: %d %s", duplicate.Code, duplicate.Body.String())
	}
	if status := post("/api/user/email/bind", other, proof); status == 200 {
		t.Fatal("another user was able to consume binding code")
	}
	for range 2 {
		if status := post("/api/user/email/bind", token, proof); status != 200 {
			t.Fatalf("muted legacy user binding or retry failed: %d", status)
		}
	}
	me := doJSON(t, r, http.MethodGet, "/api/user/me", token, nil)
	privateProfile := decodeResp(t, me)["data"].(map[string]any)["user"].(map[string]any)
	if privateProfile["email_verified"] != true || privateProfile["masked_email"] != "r***@example.com" || strings.Contains(me.Body.String(), email) {
		t.Fatalf("unexpected private profile %s", me.Body.String())
	}
	public := doJSON(t, r, http.MethodGet, fmt.Sprintf("/api/users/%d", user.ID), "", nil)
	if public.Code != 200 || strings.Contains(public.Body.String(), "email") {
		t.Fatalf("public profile %d %s", public.Code, public.Body.String())
	}
	input["email"] = "replacement@example.com"
	w = doJSON(t, r, http.MethodPost, "/api/user/email/code", token, input)
	assertAdminBizError(t, w, bizerr.ErrEmailAlreadyBound)
	if err := db.First(user, user.ID).Error; err != nil || user.Status != model.UserStatusMuted || user.EmailVerifiedAt == nil ||
		user.Email == nil || *user.Email != email || user.EmailVerifiedAt.After(time.Now()) {
		t.Fatalf("unexpected persisted state %v", err)
	}
}

func TestAPI_RegisterWithoutMailBudgetThenBindEmail(t *testing.T) {
	r, db := setupTestRouter(t)
	admin := loginAPIUser(t, r, "admin", "password1")
	invitation := generateAPIInvitation(t, r, admin)
	const username, email = "new-reader", "new-reader@example.com"
	w := doJSON(t, r, http.MethodPost, "/api/register/email-code", "", map[string]string{
		"username": username, "invite_code": invitation, "email": email, "request_id": rand.Text(),
	})
	if w.Code != http.StatusNotFound {
		t.Fatalf("retired public mail endpoint returned %d", w.Code)
	}
	if err := db.Model(&emailverify.Budget{}).Where("id = 1").Update("total_remaining", 0).Error; err != nil {
		t.Fatal(err)
	}
	payload := map[string]string{"username": username, "password": "password1", "invite_code": invitation, "email": email}
	w = doJSON(t, r, http.MethodPost, "/api/register", "", payload)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unverified registration email returned %d", w.Code)
	}
	delete(payload, "email")
	w = doJSON(t, r, http.MethodPost, "/api/register", "", payload)
	if w.Code != http.StatusOK {
		t.Fatalf("register without mail: %d %s", w.Code, w.Body.String())
	}
	var account model.User
	if err := db.Where("username = ?", username).Take(&account).Error; err != nil || account.Email != nil || account.EmailVerifiedAt != nil {
		t.Fatalf("expected unbound account: %v", err)
	}
	var count int64
	if err := db.Model(&emailverify.Delivery{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("registration mail deliveries=%d err=%v", count, err)
	}
	r.outbox.codes.Range(func(address, _ any) bool {
		t.Errorf("unexpected registration email to %v", address)
		return false
	})

	token := loginAPIUser(t, r, username, "password1")
	if err := db.Model(&emailverify.Budget{}).Where("id = 1").Update("total_remaining", 1).Error; err != nil {
		t.Fatal(err)
	}
	w = doJSON(t, r, http.MethodPost, "/api/user/email/code", token, map[string]string{
		"email": email, "current_password": "password1", "request_id": rand.Text(),
	})
	if w.Code != http.StatusOK {
		t.Fatalf("request binding code: %d %s", w.Code, w.Body.String())
	}
	code, ok := r.outbox.codes.Load(email)
	if !ok {
		t.Fatal("expected a binding email")
	}
	w = doJSON(t, r, http.MethodPost, "/api/user/email/bind", token, map[string]any{
		"email": email, "email_code": code, "verification_id": decodeResp(t, w)["data"].(map[string]any)["verification_id"],
	})
	if w.Code != http.StatusOK {
		t.Fatalf("bind email: %d %s", w.Code, w.Body.String())
	}
	if err := db.First(&account, account.ID).Error; err != nil || account.Email == nil || *account.Email != email || account.EmailVerifiedAt == nil {
		t.Fatalf("expected verified account: %v", err)
	}
}

func TestAPI_MailUnavailablePreservesVerifiedAccountAndAllowsRegistration(t *testing.T) {
	db := testutil.NewTestDB(t)
	testutil.InitJWT(t)
	r := router.SetupRouter(router.RouterDeps{Modules: []router.RouteRegister{
		user.Initialize(db, testutil.NewTestRedis(t), nil),
	}})
	password, err := bcrypt.HashPassword("password1")
	if err != nil {
		t.Fatal(err)
	}
	email, verified := "legacy@example.com", time.Now()
	legacy := model.User{Username: "legacy", Password: password, Email: &email, EmailVerifiedAt: &verified}
	if err := db.Create(&legacy).Error; err != nil {
		t.Fatal(err)
	}
	token := loginAPIUser(t, r, "legacy", "password1")
	w := doJSON(t, r, http.MethodGet, "/api/user/me", token, nil)
	if w.Code != 200 {
		t.Fatalf("legacy profile %d", w.Code)
	}
	profile := decodeResp(t, w)["data"].(map[string]any)["user"].(map[string]any)
	if profile["email_verified"] != true || profile["masked_email"] != "l***@example.com" {
		t.Fatalf("legacy profile lost verified email: %v", profile)
	}
	if err := db.Create(&model.Invitation{CreatorID: legacy.ID, Code: "TEST01"}).Error; err != nil {
		t.Fatal(err)
	}
	w = doJSON(t, r, http.MethodPost, "/api/register", "", map[string]string{"username": "without-email", "password": "password1", "invite_code": "TEST01"})
	if w.Code != http.StatusOK {
		t.Fatalf("registration without mail service: %d %s", w.Code, w.Body.String())
	}
	fresh := loginAPIUser(t, r, "without-email", "password1")
	w = doJSON(t, r, http.MethodPost, "/api/user/email/code", fresh, map[string]string{"email": "new@example.com", "current_password": "password1", "request_id": rand.Text()})
	if w.Code != 503 {
		t.Fatalf("email service not configured returned %d", w.Code)
	}
}

func TestAPI_PasswordChangeInvalidatesUnconsumedBindingCode(t *testing.T) {
	r, _ := setupTestRouter(t)
	old := loginAPIUser(t, r, "admin", "password1")
	email := "admin-after-change@example.com"
	w := doJSON(t, r, http.MethodPost, "/api/user/email/code", old, map[string]string{
		"email": email, "current_password": "password1", "request_id": rand.Text(),
	})
	if w.Code != 200 {
		t.Fatalf("binding send status %d", w.Code)
	}
	id := decodeResp(t, w)["data"].(map[string]any)["verification_id"]
	code, _ := r.outbox.codes.Load(email)
	w = doJSON(t, r, http.MethodPost, "/api/user/password", old, map[string]string{"old_password": "password1", "new_password": "password2"})
	if w.Code != 200 {
		t.Fatal("change password failed")
	}
	fresh := loginAPIUser(t, r, "admin", "password2")
	w = doJSON(t, r, http.MethodPost, "/api/user/email/bind", fresh, map[string]any{"email": email, "verification_id": id, "email_code": code})
	if w.Code != 400 {
		t.Fatalf("old binding challenge in fresh session returned %d", w.Code)
	}
}
