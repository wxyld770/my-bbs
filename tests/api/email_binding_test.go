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

func registrationPayload(t *testing.T, h http.Handler, username, password, nickname, invitation string) map[string]string {
	t.Helper()
	r := h.(*mailTestRouter)
	email := username + "@example.com"
	w := doJSON(t, r, http.MethodPost, "/api/register/email-code", "", map[string]string{
		"username": username, "invite_code": invitation, "email": email, "request_id": rand.Text(),
	})
	if w.Code != http.StatusOK {
		t.Fatalf("request registration code: %d %s", w.Code, w.Body.String())
	}
	receipt := decodeResp(t, w)["data"].(map[string]any)
	code, ok := r.outbox.codes.Load(email)
	if !ok {
		t.Fatal("registration email not received")
	}
	return map[string]string{
		"username": username, "password": password, "nickname": nickname, "invite_code": invitation,
		"email": email, "email_code": code.(string), "verification_id": receipt["verification_id"].(string),
	}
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
	invite := generateAPIInvitation(t, r, other)
	duplicate := doJSON(t, r, http.MethodPost, "/api/register/email-code", "", map[string]string{"username": "new-reader", "invite_code": invite, "email": email, "request_id": rand.Text()})
	if duplicate.Code != 429 || duplicate.Header().Get("Retry-After") == "" {
		t.Fatalf("expected cross-route cooldown: %d %s", duplicate.Code, duplicate.Body.String())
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

func TestAPI_RegisterRequiresEmailProofAndRollsBackInvitation(t *testing.T) {
	r, db := setupTestRouter(t)
	admin := loginAPIUser(t, r, "admin", "password1")
	invitation := generateAPIInvitation(t, r, admin)
	payload := registrationPayload(t, r, "email-owner", "password1", "", invitation)
	mailboxCode := payload["email_code"]
	delete(payload, "email_code")
	w := doJSON(t, r, http.MethodPost, "/api/register", "", payload)
	if w.Code != 400 {
		t.Fatalf("registration without email proof %d", w.Code)
	}
	payload["email_code"] = mailboxCode
	payload["email"] = "another@example.com"
	w = doJSON(t, r, http.MethodPost, "/api/register", "", payload)
	if w.Code != 400 {
		t.Fatalf("registration with mismatched email %d", w.Code)
	}
	var ticket model.Invitation
	if err := db.Where("code = ?", invitation).Take(&ticket).Error; err != nil || ticket.UsedAt != nil {
		t.Fatalf("invitation consumed despite rejected registration: %v", err)
	}
	payload["email"] = "email-owner@example.com"
	for range 2 {
		w = doJSON(t, r, http.MethodPost, "/api/register", "", payload)
		if w.Code != 200 {
			t.Fatalf("register/retry failed %d %s", w.Code, w.Body.String())
		}
	}
	var count int64
	if err := db.Model(&model.User{}).Where("email = ?", payload["email"]).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("account count %d, err=%v", count, err)
	}
}

func TestAPI_MailUnavailablePreservesLegacyLoginAndRequiresVerifiedRegistration(t *testing.T) {
	db := testutil.NewTestDB(t)
	testutil.InitJWT(t)
	r := router.SetupRouter(router.RouterDeps{Modules: []router.RouteRegister{
		user.Initialize(db, testutil.NewTestRedis(t), nil),
	}})
	password, err := bcrypt.HashPassword("password1")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.User{Username: "legacy", Password: password}).Error; err != nil {
		t.Fatal(err)
	}
	token := loginAPIUser(t, r, "legacy", "password1")
	w := doJSON(t, r, http.MethodGet, "/api/user/me", token, nil)
	if w.Code != 200 {
		t.Fatalf("legacy profile %d", w.Code)
	}
	profile := decodeResp(t, w)["data"].(map[string]any)["user"].(map[string]any)
	if profile["email_verified"] != false {
		t.Fatalf("legacy binding status %v", profile["email_verified"])
	}
	w = doJSON(t, r, http.MethodPost, "/api/register", "", map[string]string{"username": "without-email", "password": "password1", "invite_code": "TEST01"})
	if w.Code != 400 {
		t.Fatalf("registration without verified email %d", w.Code)
	}
	w = doJSON(t, r, http.MethodPost, "/api/user/email/code", token, map[string]string{"email": "legacy@example.com", "current_password": "password1", "request_id": rand.Text()})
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
