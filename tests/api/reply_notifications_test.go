package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"my-bbs/internal/handler/httpresponse"
	"my-bbs/internal/model"
	"my-bbs/pkg/jwt"

	"gorm.io/gorm"
)

const repliesURL = "/api/notifications/replies"
const unreadURL = "/api/notifications/unread-count"

func inboxUser(t *testing.T, db *gorm.DB, name string) (model.User, string) {
	t.Helper()
	user := model.User{Username: name, Nickname: name}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	token, err := jwt.GenerateToken(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	return user, token
}

func inboxPage(t *testing.T, r http.Handler, token, query string) httpresponse.ReplyNotificationPageResponse {
	t.Helper()
	w := doJSON(t, r, http.MethodGet, repliesURL+query, token, nil)
	var res struct {
		Data httpresponse.ReplyNotificationPageResponse
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Data.List == nil {
		t.Fatalf("list replies %q: %d %s", query, w.Code, w.Body.String())
	}
	return res.Data
}

func assertUnread(t *testing.T, r http.Handler, token string, want int64) {
	t.Helper()
	w := doJSON(t, r, http.MethodGet, unreadURL, token, nil)
	data := decodeResp(t, w)["data"]
	if w.Code != http.StatusOK || data == nil || data.(map[string]any)["count"] != float64(want) {
		t.Fatalf("unread count: %d %s, want %d", w.Code, w.Body.String(), want)
	}
}

func TestReplyNotificationsDirectDeliveryAndReadState(t *testing.T) {
	r, db := setupTestRouter(t)
	recipient, readerToken := inboxUser(t, db, "reader")
	_, writerToken := inboxUser(t, db, "writer")
	owner, ownerToken := inboxUser(t, db, "post-owner")
	post := model.Post{UserID: owner.ID, Visible: model.VisiblePublic, Title: "discussion"}
	if err := db.Create(&post).Error; err != nil {
		t.Fatal(err)
	}
	publish := func(token string, parentID uint, text string) uint {
		t.Helper()
		body := map[string]any{"content": text}
		if parentID != 0 {
			body["reply_to_comment_id"] = parentID
		}
		w := doJSON(t, r, http.MethodPost, fmt.Sprintf("/api/posts/%d/comments/create", post.ID), token, body)
		if w.Code != http.StatusOK {
			t.Fatalf("post comment: %d %s", w.Code, w.Body.String())
		}
		return uint(decodeResp(t, w)["data"].(map[string]any)["id"].(float64))
	}
	mark := func(token string, id uint, status int) {
		t.Helper()
		w := doJSON(t, r, http.MethodPut, fmt.Sprintf("/api/notifications/%d/read", id), token, nil)
		if w.Code != status {
			t.Fatalf("mark %d read: %d %s, want %d", id, w.Code, w.Body.String(), status)
		}
	}
	publish(ownerToken, 0, "owner comments on own post")
	parent := publish(readerToken, 0, "top level")
	publish(readerToken, parent, "self-reply")
	first := publish(writerToken, parent, "first")
	excerpt := strings.Repeat("界", 80)
	second := publish(writerToken, parent, excerpt+"尾")
	publish(ownerToken, first, "nested reply to writer")
	assertUnread(t, r, writerToken, 1)
	assertUnread(t, r, ownerToken, 1)
	assertUnread(t, r, readerToken, 2)
	ownerPage := inboxPage(t, r, ownerToken, "")
	if len(ownerPage.List) != 1 {
		t.Fatalf("post owner's inbox = %+v", ownerPage)
	}
	top := ownerPage.List[0]
	if top.Kind != "post_comment" || top.PostID != post.ID || top.ReplyCommentID != parent ||
		top.ReplyAuthor == nil || top.ReplyAuthor.ID != recipient.ID || top.Excerpt != "top level" {
		t.Fatalf("unexpected top-level notification: %+v", top)
	}
	mark(ownerToken, top.ID, http.StatusOK)
	assertUnread(t, r, ownerToken, 0)
	if err := db.Delete(&model.Comment{}, parent).Error; err != nil {
		t.Fatal(err)
	}
	if got := inboxPage(t, r, ownerToken, "").List; len(got) != 0 {
		t.Fatalf("deleted comment remained in post owner's inbox: %+v", got)
	}
	if err := db.Model(&recipient).Update("status", model.UserStatusMuted).Error; err != nil {
		t.Fatal(err)
	}
	page := inboxPage(t, r, readerToken, "?pageSize=1")
	if len(page.List) != 1 || !page.HasMore {
		t.Fatalf("first page = %+v", page)
	}
	n := page.List[0]
	if n.ID == 0 || n.Kind != "comment_reply" || n.PostID != post.ID || n.PostTitle != post.Title || n.ReplyCommentID != second ||
		n.ReplyAuthor == nil || n.ReplyAuthor.Username != "writer" || n.Excerpt != excerpt || n.CreateTime.IsZero() || n.ReadAt != nil {
		t.Fatalf("unexpected newest notification: %+v", n)
	}
	older := inboxPage(t, r, readerToken, fmt.Sprintf("?before=%d&pageSize=1", n.ID))
	if len(older.List) != 1 || older.HasMore || older.List[0].ReplyCommentID != first {
		t.Fatalf("older page = %+v", older)
	}
	mark(writerToken, n.ID, http.StatusNotFound)
	assertUnread(t, r, readerToken, 2)
	mark(readerToken, n.ID, http.StatusOK)
	readAt := inboxPage(t, r, readerToken, "").List[0].ReadAt
	mark(readerToken, n.ID, http.StatusOK)
	twice := inboxPage(t, r, readerToken, "").List[0].ReadAt
	if readAt == nil || twice == nil || !twice.Equal(*readAt) {
		t.Fatalf("read time changed on retry: %v, %v", readAt, twice)
	}
	assertUnread(t, r, readerToken, 1)
	if err := db.Delete(&model.Comment{}, first).Error; err != nil {
		t.Fatal(err)
	}
	assertUnread(t, r, readerToken, 0)
	mark(readerToken, older.List[0].ID, http.StatusNotFound)
	if got := inboxPage(t, r, readerToken, "").List; len(got) != 1 || got[0].ID != n.ID {
		t.Fatalf("inbox after reply deletion = %+v", got)
	}
	// The remaining unread notification belongs to the writer. Hiding the post
	// removes it from every inbox query, and restoring visibility brings it back.
	writerNotification := inboxPage(t, r, writerToken, "").List[0]
	checkHidden := func() {
		t.Helper()
		assertUnread(t, r, writerToken, 0)
		if got := inboxPage(t, r, writerToken, "").List; len(got) != 0 {
			t.Fatalf("hidden reply remained in list: %+v", got)
		}
		mark(writerToken, writerNotification.ID, http.StatusNotFound)
	}
	if err := db.Model(&post).Update("visible", model.VisiblePrivate).Error; err != nil {
		t.Fatal(err)
	}
	checkHidden()
	if err := db.Model(&post).Update("visible", model.VisiblePublic).Error; err != nil {
		t.Fatal(err)
	}
	assertUnread(t, r, writerToken, 1)
	if err := db.Delete(&post).Error; err != nil {
		t.Fatal(err)
	}
	checkHidden()
}

func TestReplyNotificationValidationAndAuthentication(t *testing.T) {
	r, db := setupTestRouter(t)
	_, token := inboxUser(t, db, "inbox-owner")
	for _, req := range []struct{ method, path string }{
		{http.MethodGet, repliesURL}, {http.MethodGet, unreadURL}, {http.MethodPut, "/api/notifications/1/read"},
	} {
		if w := doJSON(t, r, req.method, req.path, "", nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("guest %s %s = %d", req.method, req.path, w.Code)
		}
	}
	for _, query := range []string{"before=", "before=0", "before=-1", "before=abc", "before=18446744073709551616", "before=1&before=2", "pageSize=0", "pageSize=51", "pageSize=1.5"} {
		if w := doJSON(t, r, http.MethodGet, repliesURL+"?"+query, token, nil); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", query, w.Code)
		}
	}
	for _, id := range []string{"0", "-1", "abc"} {
		if w := doJSON(t, r, http.MethodPut, "/api/notifications/"+id+"/read", token, nil); w.Code != http.StatusBadRequest {
			t.Errorf("mark ID %q = %d, want 400", id, w.Code)
		}
	}
}

func TestReplyNotificationFailureRollsBackComment(t *testing.T) {
	r, db := setupTestRouter(t)
	reader, _ := inboxUser(t, db, "reader")
	_, writerToken := inboxUser(t, db, "writer")
	post := model.Post{UserID: reader.ID, Visible: model.VisiblePublic}
	if err := db.Create(&post).Error; err != nil {
		t.Fatal(err)
	}
	parent := model.Comment{PostID: post.ID, UserID: reader.ID}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TRIGGER reject_notification BEFORE INSERT ON reply_notifications BEGIN SELECT RAISE(ABORT, 'injected write failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	w := doJSON(t, r, http.MethodPost, fmt.Sprintf("/api/posts/%d/comments/create", post.ID), writerToken,
		map[string]any{"reply_to_comment_id": parent.ID, "content": "must roll back"})
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("notification insert failure = %d %s", w.Code, w.Body.String())
	}
	var count int64
	if err := db.Model(&model.Comment{}).Where("reply_to_comment_id = ?", parent.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("replies after notification write failed = %d, %v", count, err)
	}
}
