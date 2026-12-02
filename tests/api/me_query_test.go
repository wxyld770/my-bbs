package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"my-bbs/internal/model"

	"gorm.io/gorm"
)

func TestMeUsesOneFreshUserLookupPerRequest(t *testing.T) {
	r, db := setupTestRouter(t)
	token := loginAPIUser(t, r, "admin", "password1")
	var lookups int
	if err := db.Callback().Query().Before("gorm:query").Register("test:count_me_queries", func(tx *gorm.DB) {
		if tx.Statement.Table == "users" {
			lookups++
		}
	}); err != nil {
		t.Fatal(err)
	}
	read := func(want string) {
		t.Helper()
		lookups = 0
		w := doJSON(t, r, http.MethodGet, "/api/user/me", token, nil)
		if w.Code != http.StatusOK || lookups != 1 {
			t.Fatalf("me status=%d user lookups=%d; want 200 and 1", w.Code, lookups)
		}
		var res struct {
			Data struct{ User struct{ Nickname string } }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Data.User.Nickname != want {
			t.Fatalf("unexpected user response: %s", w.Body.String())
		}
	}
	read("admin")
	if err := db.Model(&model.User{}).Where("username = ?", "admin").Update("nickname", "edited").Error; err != nil {
		t.Fatal(err)
	}
	read("edited")
}
