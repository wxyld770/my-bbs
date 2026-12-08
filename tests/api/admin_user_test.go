package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"my-bbs/internal/model"
	"my-bbs/pkg/bizerr"
)

func TestAPI_AdminRecoveryLeavesPasswordAndSessionsIntactUntilUserConfirms(t *testing.T) {
	r, db := setupTestRouter(t)
	username := strings.Repeat("界", 25)
	email := "muted-reader@example.test"
	targetToken := registerAndLoginAdminTestUser(t, r, username)
	ordinaryToken := registerAndLoginAdminTestUser(t, r, "reset-ordinary")
	adminToken := loginAdminTestUser(t, r, adminTestUsername, "password1")
	targetID := adminTestCurrentUserID(t, r, targetToken)
	if err := db.Model(&model.User{}).Where("id = ?", targetID).Updates(map[string]any{"email": email, "email_verified_at": time.Now(), "status": model.UserStatusMuted}).Error; err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/users/%d/reset-password", targetID)
	assertAdminBizError(t, doJSON(t, r, http.MethodPost, path, ordinaryToken, nil), bizerr.ErrForbidden)
	w := doJSON(t, r, http.MethodPost, path, adminToken, nil)
	if w.Code != http.StatusAccepted || strings.Contains(w.Body.String(), email) || decodeResp(t, w)["data"] != nil {
		t.Fatalf("admin dispatch returned %d %s", w.Code, w.Body.String())
	}
	if w := doJSON(t, r, http.MethodGet, "/api/user/me", targetToken, nil); w.Code != http.StatusOK {
		t.Fatalf("dispatch revoked original session: %d", w.Code)
	}
	secondToken := loginAPIUser(t, r, username, "password1")
	code := waitForRecoveryMail(t, r, db, email)
	input := map[string]string{"username": username, "email": email, "email_code": code, "new_password": "recovered-password"}
	if w := doJSON(t, r, http.MethodPost, recoveryConfirmPath, "", input); w.Code != http.StatusOK {
		t.Fatalf("recipient confirm: %d %s", w.Code, w.Body.String())
	}
	for _, old := range []string{targetToken, secondToken} {
		assertAdminBizError(t, doJSON(t, r, http.MethodGet, "/api/user/me", old, nil), bizerr.ErrInvalidToken)
	}
	assertAdminBizError(t, doJSON(t, r, http.MethodPost, "/api/login", "", map[string]string{"username": username, "password": "password1"}), bizerr.ErrLoginFailed)
	newToken := loginAPIUser(t, r, username, input["new_password"])
	assertAdminBizError(t, doJSON(t, r, http.MethodPost, "/api/user/profile", newToken, map[string]string{"nickname": "changed"}), bizerr.ErrUserMuted)
}

func TestAPI_AdminPasswordResetPermissionAndTargetErrors(t *testing.T) {
	t.Run("configured admin accounts are protected including self", func(t *testing.T) {
		r, _ := setupTestRouterWithAdminUsers(t, "admin", "moderator")
		adminToken := loginAdminTestUser(t, r, "admin", "password1")
		moderatorToken := loginAdminTestUser(t, r, "moderator", "password1")
		moderatorID := adminTestCurrentUserID(t, r, moderatorToken)
		adminID := adminTestCurrentUserID(t, r, adminToken)

		w := doJSON(t, r, http.MethodPost, fmt.Sprintf("/api/users/%d/reset-password", moderatorID), adminToken, nil)
		assertAdminBizError(t, w, bizerr.ErrAdminCannotManageAdmin)

		w = doJSON(t, r, http.MethodPost, fmt.Sprintf("/api/users/%d/reset-password", adminID), adminToken, nil)
		assertAdminBizError(t, w, bizerr.ErrAdminCannotManageAdmin)

		if token := loginAdminTestUser(t, r, "admin", "password1"); token == "" {
			t.Fatal("rejected self reset must preserve the administrator password")
		}
	})

	t.Run("missing and invalid target", func(t *testing.T) {
		r, _ := setupTestRouter(t)
		adminToken := loginAdminTestUser(t, r, adminTestUsername, "password1")

		w := doJSON(t, r, http.MethodPost, "/api/users/999999/reset-password", adminToken, nil)
		assertAdminBizError(t, w, bizerr.ErrUserNotFound)
		w = doJSON(t, r, http.MethodPost, "/api/users/not-a-number/reset-password", adminToken, nil)
		assertAdminBizError(t, w, bizerr.ErrInvalidUserID)
	})
}
