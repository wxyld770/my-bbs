package service_test

import (
	"context"
	"errors"
	"testing"

	"my-bbs/internal/cache"
	"my-bbs/internal/model"
	"my-bbs/internal/repository"
	"my-bbs/internal/repository/gormrepo"
	"my-bbs/internal/service"
	"my-bbs/pkg/bizerr"
	"my-bbs/pkg/pagination"
	"my-bbs/tests/testutil"

	"gorm.io/gorm"
)

func TestCommentCacheQueriesAndVisibility(t *testing.T) {
	ctx := context.Background()
	db := testutil.NewTestDB(t)
	users := gormrepo.NewUserRepository(db)
	posts := gormrepo.NewPostRepository(db)
	comments := gormrepo.NewCommentRepository(db)
	author := model.User{Username: "reader", Status: model.UserStatusNormal}
	if err := users.CreateUser(ctx, &author); err != nil {
		t.Fatal(err)
	}
	post := model.Post{UserID: author.ID, Visible: model.VisiblePublic}
	if err := posts.CreatePost(ctx, &post); err != nil {
		t.Fatal(err)
	}
	c := cache.NewPostCountCache(testutil.NewTestRedis(t))
	svc := service.NewCommentServiceWithCountCache(comments, posts, users, c)
	target, err := svc.CreateComment(ctx, post.ID, author.ID, "target")
	if err != nil {
		t.Fatal(err)
	}
	queries := 0
	if err := db.Callback().Query().Before("gorm:query").Register("test:count_comment_reads", func(tx *gorm.DB) {
		if !tx.DryRun {
			queries++
		}
	}); err != nil {
		t.Fatal(err)
	}
	page := func() ([]model.Comment, error) {
		result, err := svc.ListComments(ctx, post.ID, pagination.Query{})
		return result.List, err
	}
	at := func() ([]model.Comment, error) {
		result, err := svc.GetCommentContext(ctx, post.ID, repository.CommentWindowQuery{CommentID: target.ID})
		return result.List, err
	}
	assertRead := func(read func() ([]model.Comment, error), size, calls int) {
		t.Helper()
		queries = 0
		rows, err := read()
		if err != nil || len(rows) != size || queries != calls {
			t.Fatalf("rows=%d err=%v queries=%d, want %d rows and %d queries", len(rows), err, queries, size, calls)
		}
	}
	assertRead(page, 1, 3)
	assertRead(page, 1, 1)
	assertRead(at, 1, 4)
	assertRead(at, 1, 1)
	parent, err := svc.CreateComment(ctx, post.ID, author.ID, "another")
	if err != nil {
		t.Fatal(err)
	}
	assertRead(page, 2, 2)
	assertRead(at, 2, 4)
	if err := svc.DeleteComment(ctx, target.ID, author.ID); err != nil {
		t.Fatal(err)
	}
	assertRead(page, 1, 2)
	if _, err := at(); !errors.Is(err, bizerr.ErrCommentNotFound) {
		t.Fatalf("deleted target: %v", err)
	}
	reply, err := svc.CreateCommentWithReply(ctx, post.ID, author.ID, "reply", &parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	// The page contains parent and reply. The cursor window contains just
	// the reply. Neither may expose quotes after a missed invalidation.
	replyPage := func() ([]model.Comment, error) {
		result, err := svc.ListComments(ctx, post.ID, pagination.Query{PageNo: 1, PageSize: 2})
		return result.List, err
	}
	assertRead(replyPage, 2, 3)
	assertRead(replyPage, 2, 2)
	atReply := func() ([]model.Comment, error) {
		result, err := svc.GetCommentContext(ctx, post.ID, repository.CommentWindowQuery{
			After: &repository.CommentPosition{ID: parent.ID, CreateTime: parent.CreateTime},
		})
		return result.List, err
	}
	assertRead(atReply, 1, 3)
	assertRead(atReply, 1, 2)
	if err := comments.SoftDelete(ctx, parent.ID); err != nil {
		t.Fatal(err)
	}
	for _, read := range []func() ([]model.Comment, error){atReply, replyPage} {
		rows, err := read()
		if err != nil || len(rows) != 1 || rows[0].ID != reply.ID || rows[0].ReplyTo == nil ||
			!rows[0].ReplyTo.Deleted || rows[0].ReplyTo.Excerpt != "" || rows[0].ReplyTo.User != nil {
			t.Fatalf("cached deleted parent exposed: %+v, %v", rows, err)
		}
	}
	if err := posts.UpdatePostVisible(ctx, post.ID, model.VisiblePrivate); err != nil {
		t.Fatal(err)
	}
	if _, err := page(); !errors.Is(err, bizerr.ErrPostNotFound) {
		t.Fatalf("cached private post: %v", err)
	}
}
