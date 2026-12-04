package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"my-bbs/internal/model"
	"my-bbs/pkg/bizerr"
)

func TestAPI_PostDetailRevalidation(t *testing.T) {
	r, _ := setupTestRouter(t)
	author := loginAPIUser(t, r, adminTestUsername, "password1")
	other := registerAndLoginAdminTestUserWithInviter(t, r, author, "reader")
	id := createAdminTestPost(t, r, author, "changes")
	path := fmt.Sprintf("/api/posts/%d", id)

	get := func(token string, validators ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for _, validator := range validators {
			req.Header.Add("If-None-Match", validator)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	changed := func(token, oldTag string) string {
		t.Helper()
		w := get(token, oldTag)
		tag := w.Header().Get("ETag")
		if w.Code != http.StatusOK || len(tag) < 2 || tag[0] != '"' || tag[len(tag)-1] != '"' || tag == oldTag {
			t.Fatalf("detail status=%d tag=%q (previous %q), body=%s", w.Code, tag, oldTag, w.Body.String())
		}
		if data := decodeResp(t, w)["data"]; data == nil {
			t.Fatal("changed detail has no data")
		}
		if w.Header().Get("Cache-Control") != "private, no-cache" || w.Header().Get("Vary") != "Authorization" {
			t.Fatalf("unexpected cache headers: %v", w.Header())
		}
		return tag
	}
	write := func(method, path, token string, body any) {
		t.Helper()
		w := doJSON(t, r, method, path, token, body)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: status=%d body=%s", method, path, w.Code, w.Body.String())
		}
	}

	publicTag := changed("", "")
	for _, validators := range [][]string{
		{publicTag}, {"W/" + publicTag}, {"*"}, {`"old,tag", W/` + publicTag}, {`"old"`, publicTag},
	} {
		w := get("", validators...)
		if w.Code != http.StatusNotModified || w.Body.Len() != 0 || w.Header().Get("ETag") != publicTag ||
			w.Header().Get("Cache-Control") != "private, no-cache" || w.Header().Get("Vary") != "Authorization" {
			t.Fatalf("revalidate %v: status=%d headers=%v body=%s", validators, w.Code, w.Header(), w.Body.String())
		}
	}

	write(http.MethodPost, fmt.Sprintf("/api/posts/update/%d", id), author, map[string]string{"content": "edited"})
	publicTag = changed("", publicTag)
	write(http.MethodPut, path+"/like", other, nil)
	publicTag = changed("", publicTag)
	// Counts are identical for these readers. Only the second viewer has liked the post.
	readerTag := changed(other, publicTag)
	if w := get(other, readerTag); w.Code != http.StatusNotModified {
		t.Fatalf("unchanged reader detail status=%d", w.Code)
	}
	write(http.MethodPost, path+"/comments/create", other, map[string]string{"content": "reply"})
	readerTag = changed(other, readerTag)
	write(http.MethodPost, fmt.Sprintf("/api/posts/visible/%d", id), author, map[string]any{"visible": model.VisiblePrivate})
	privateTag := changed(author, publicTag)
	for _, denied := range []struct{ token, tag string }{
		{"", publicTag}, {other, readerTag}, {other, privateTag}, {"", "*"},
	} {
		assertAdminBizError(t, get(denied.token, denied.tag), bizerr.ErrPostNotFound)
	}
	if w := get(author, privateTag); w.Code != http.StatusNotModified {
		t.Fatalf("private author revalidation status=%d", w.Code)
	}
	write(http.MethodPost, fmt.Sprintf("/api/posts/del/%d", id), author, nil)
	assertAdminBizError(t, get(author, privateTag), bizerr.ErrPostNotFound)
}
