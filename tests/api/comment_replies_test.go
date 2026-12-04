package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"my-bbs/internal/handler/httpresponse"
	"my-bbs/internal/model"
	"my-bbs/pkg/bizerr"
)

func TestCommentRepliesAreShallowAndRespectDeletedParents(t *testing.T) {
	r, db := setupTestRouter(t)
	token := loginAPIUser(t, r, "admin", "password1")
	writer := model.User{Username: "writer", Nickname: "原作者", Status: model.UserStatusNormal}
	if err := db.Create(&writer).Error; err != nil {
		t.Fatal(err)
	}
	post := model.Post{UserID: writer.ID, Visible: model.VisiblePublic}
	if err := db.Create(&post).Error; err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/posts/%d/comments", post.ID)
	content := strings.Repeat("界", 80) + "不属于摘要"
	parent := model.Comment{UserID: writer.ID, PostID: post.ID, Content: content}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	publish := func(target uint, text string) httpresponse.CommentResponse {
		t.Helper()
		body := map[string]any{"content": text}
		if target != 0 {
			body["reply_to_comment_id"] = target
		}
		w := doJSON(t, r, http.MethodPost, base+"/create", token, body)
		var res struct{ Data httpresponse.CommentResponse }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
			t.Fatalf("publish = %d %s", w.Code, w.Body.String())
		}
		return res.Data
	}
	child := publish(parent.ID, "reply")
	grandchild := publish(child.ID, "another reply")
	topLevel := publish(0, "top level")
	assertRef := func(row httpresponse.CommentResponse, id uint, by, excerpt string) {
		t.Helper()
		ref := row.ReplyTo
		if ref == nil || ref.ID != id || ref.Deleted || ref.User == nil || ref.User.Nickname != by || ref.Excerpt != excerpt {
			t.Fatalf("comment %d got reference %+v, expected target %d, %q, %q", row.ID, ref, id, by, excerpt)
		}
	}
	assertRef(child, parent.ID, writer.Nickname, strings.Repeat("界", 80))
	assertRef(grandchild, child.ID, "admin", child.Content)
	if topLevel.ReplyTo != nil {
		t.Fatalf("top-level comment references %+v", topLevel.ReplyTo)
	}
	read := func(path string) map[uint]httpresponse.CommentResponse {
		t.Helper()
		w := doJSON(t, r, http.MethodGet, path, "", nil)
		var res struct {
			Data struct {
				List []httpresponse.CommentResponse
			}
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
			t.Fatalf("read = %d %s", w.Code, w.Body.String())
		}
		rows := make(map[uint]httpresponse.CommentResponse, len(res.Data.List))
		for _, row := range res.Data.List {
			rows[row.ID] = row
		}
		return rows
	}
	contextPage := fmt.Sprintf("%s/context?commentId=%d", base, child.ID)
	if err := db.Model(&writer).Update("nickname", "现昵称").Error; err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{base + "?pageNo=2&pageSize=1", contextPage} {
		assertRef(read(path)[child.ID], parent.ID, "现昵称", strings.Repeat("界", 80))
	}
	assertErr := func(postID, target uint, code int) {
		t.Helper()
		body := map[string]any{"content": "must fail", "reply_to_comment_id": target}
		w := doJSON(t, r, http.MethodPost, fmt.Sprintf("/api/posts/%d/comments/create", postID), token, body)
		if w.Code != http.StatusNotFound || int(decodeResp(t, w)["code"].(float64)) != code {
			t.Fatalf("reply to %d on post %d = %d %s", target, postID, w.Code, w.Body.String())
		}
	}
	other := model.Post{UserID: writer.ID, Visible: model.VisiblePublic}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	assertErr(other.ID, parent.ID, bizerr.ErrCommentNotFound.Code)
	if err := db.Delete(&parent).Error; err != nil {
		t.Fatal(err)
	}
	assertErr(post.ID, parent.ID, bizerr.ErrCommentNotFound.Code)
	for _, path := range []string{base, contextPage} {
		rows := read(path)
		ref := rows[child.ID].ReplyTo
		if ref == nil || ref.ID != parent.ID || !ref.Deleted || ref.User != nil || ref.Excerpt != "" || rows[child.ID].Content != child.Content {
			t.Fatalf("reply after parent deletion = %+v, target = %+v", rows[child.ID], ref)
		}
		assertRef(rows[grandchild.ID], child.ID, "admin", child.Content)
	}
	if err := db.Model(&post).Update("visible", model.VisiblePrivate).Error; err != nil {
		t.Fatal(err)
	}
	assertErr(post.ID, child.ID, bizerr.ErrPostNotFound.Code)
	if err := db.Delete(&post).Error; err != nil {
		t.Fatal(err)
	}
	assertErr(post.ID, child.ID, bizerr.ErrPostNotFound.Code)
}
