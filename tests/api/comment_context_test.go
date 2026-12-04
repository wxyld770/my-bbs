package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"my-bbs/internal/handler/httpresponse"
	"my-bbs/internal/model"
	"my-bbs/pkg/bizerr"
)

func TestCommentContextWindowAndContinuation(t *testing.T) {
	r, db := setupTestRouter(t)
	post := model.Post{UserID: 1, Visible: model.VisiblePublic}
	if err := db.Create(&post).Error; err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/posts/%d/comments/context?", post.ID)
	created := time.Date(2026, 5, 1, 12, 0, 0, 123000000, time.UTC)
	comments := make([]model.Comment, 70)
	for i := range comments {
		comments[i] = model.Comment{BaseModel: model.BaseModel{CreateTime: created}, PostID: post.ID, UserID: 1, Content: strconv.Itoa(i + 1)}
	}
	if err := db.CreateInBatches(&comments, 25).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Comment{}).Where("post_id = ? AND id >= ?", post.ID, comments[65].ID).UpdateColumn("create_time", nil).Error; err != nil {
		t.Fatal(err)
	}

	read := func(query string) httpresponse.CommentContextResponse {
		t.Helper()
		w := doJSON(t, r, http.MethodGet, base+query, "", nil)
		var res struct {
			Data httpresponse.CommentContextResponse
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
			t.Fatalf("read %q: %d %s", query, w.Code, w.Body.String())
		}
		return res.Data
	}
	assertRows := func(page httpresponse.CommentContextResponse, ordinals ...int) {
		t.Helper()
		if len(ordinals) != len(page.List) {
			t.Fatalf("window got %d rows, want %d: %+v", len(page.List), len(ordinals), page)
		}
		for i, ordinal := range ordinals {
			row := page.List[i]
			if row.ID != comments[ordinal-1].ID || row.User == nil || row.User.Username != "admin" {
				t.Fatalf("row %d = %+v, want comment %d with author", i, row, ordinal)
			}
		}
	}
	span := func(first, last int) []int {
		var rows []int
		for i := first; i <= last; i++ {
			rows = append(rows, i)
		}
		return rows
	}
	middle := read(fmt.Sprintf("commentId=%d", comments[34].ID))
	assertRows(middle, span(25, 45)...)
	if middle.Before == nil || middle.After == nil {
		t.Fatalf("expected two continuation cursors: %+v", middle)
	}
	// Both cursors must still work after their sort boundaries are soft-deleted.
	if err := db.Delete(&model.Comment{}, []uint{comments[24].ID, comments[44].ID}).Error; err != nil {
		t.Fatal(err)
	}
	previous := read("before=" + *middle.Before)
	assertRows(previous, span(5, 24)...)
	if previous.Before == nil || previous.After != nil {
		t.Fatalf("unexpected previous cursors: %+v", previous)
	}
	first := read("before=" + *previous.Before)
	assertRows(first, append(span(66, 70), span(1, 4)...)...)
	if first.Before != nil || first.After != nil {
		t.Fatalf("unexpected first cursors: %+v", first)
	}
	last := read("after=" + *middle.After)
	assertRows(last, span(46, 65)...)
	if last.Before != nil || last.After != nil {
		t.Fatalf("unexpected last cursors: %+v", last)
	}
	legacy := read(fmt.Sprintf("commentId=%d", comments[67].ID))
	assertRows(legacy, append(span(66, 70), span(1, 8)...)...)
	if legacy.Before != nil || legacy.After == nil {
		t.Fatalf("unexpected NULL target cursors: %+v", legacy)
	}
	// Place a before cursor exactly on a NULL boundary, then read past it.
	nearStart := read(fmt.Sprintf("commentId=%d", comments[7].ID))
	if nearStart.Before == nil {
		t.Fatal("missing before cursor for NULL boundary")
	}
	assertRows(read("before="+*nearStart.Before), 66, 67)

	other := model.Post{UserID: 1, Visible: model.VisiblePublic}
	if err := db.Create(&other).Error; err != nil {
		t.Fatal(err)
	}
	assertError := func(path string, status, code int) {
		t.Helper()
		w := doJSON(t, r, http.MethodGet, path, "", nil)
		var res struct{ Code int }
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != status || (code != 0 && res.Code != code) {
			t.Fatalf("%s = %d %s, want %d / %d", path, w.Code, w.Body.String(), status, code)
		}
	}
	otherBase := fmt.Sprintf("/api/posts/%d/comments/context?", other.ID)
	assertError(otherBase+fmt.Sprintf("commentId=%d", comments[34].ID), http.StatusNotFound, bizerr.ErrCommentNotFound.Code)
	assertError(base+fmt.Sprintf("commentId=%d", comments[24].ID), http.StatusNotFound, bizerr.ErrCommentNotFound.Code)
	assertError(otherBase+"after="+*middle.After, http.StatusBadRequest, 0)
	for _, invalid := range []string{"", "commentId=0", "commentId=2&before=x", "commentId=1&commentId=2", "after=bad", "unknown=1"} {
		assertError(base+invalid, http.StatusBadRequest, 0)
	}
	if err := db.Model(&post).UpdateColumn("visible", model.VisiblePrivate).Error; err != nil {
		t.Fatal(err)
	}
	assertError(base+"after="+*middle.After, http.StatusNotFound, bizerr.ErrPostNotFound.Code)
	assertError(base+fmt.Sprintf("commentId=%d", comments[34].ID), http.StatusNotFound, bizerr.ErrPostNotFound.Code)
	if err := db.Delete(&other).Error; err != nil {
		t.Fatal(err)
	}
	assertError(otherBase+"commentId=1", http.StatusNotFound, bizerr.ErrPostNotFound.Code)
}

func TestCommentContextBeyondOffsetLimit(t *testing.T) {
	r, db := setupTestRouter(t)
	post := model.Post{UserID: 1, Visible: model.VisiblePublic}
	if err := db.Create(&post).Error; err != nil {
		t.Fatal(err)
	}
	const total = 5035
	comments := make([]model.Comment, total)
	created := time.Now().Truncate(time.Millisecond)
	for i := range comments {
		comments[i] = model.Comment{BaseModel: model.BaseModel{CreateTime: created}, PostID: post.ID, UserID: 1}
	}
	if err := db.CreateInBatches(&comments, 100).Error; err != nil {
		t.Fatal(err)
	}
	target := comments[total-12]
	w := doJSON(t, r, http.MethodGet, fmt.Sprintf("/api/posts/%d/comments/context?commentId=%d", post.ID, target.ID), "", nil)
	var res struct {
		Data httpresponse.CommentContextResponse
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("deep context = %d %s", w.Code, w.Body.String())
	}
	if len(res.Data.List) != 21 || res.Data.List[10].ID != target.ID || res.Data.Before == nil || res.Data.After == nil {
		t.Fatalf("unexpected deep window: %+v", res.Data)
	}
}
