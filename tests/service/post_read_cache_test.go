package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"my-bbs/internal/cache"
	"my-bbs/internal/model"
	"my-bbs/internal/repository/gormrepo"
	"my-bbs/internal/service"
	"my-bbs/pkg/bizerr"
	"my-bbs/pkg/pagination"
	"my-bbs/tests/testutil"

	"gorm.io/gorm"
)

func TestPublicDetailDetectsMissedEditsInSameMillisecond(t *testing.T) {
	ctx := context.Background()
	db := testutil.NewTestDB(t)
	tick := time.Now().Truncate(time.Millisecond)
	db = db.Session(&gorm.Session{NowFunc: func() time.Time { return tick }})
	users := gormrepo.NewUserRepository(db)
	posts := gormrepo.NewPostRepository(db)
	post := model.Post{UserID: 1, Visible: model.VisiblePublic, Content: "first"}
	if err := posts.CreatePost(ctx, &post); err != nil {
		t.Fatal(err)
	}
	redis := testutil.NewTestRedis(t)
	read := func(want string) time.Time {
		t.Helper()
		// A new service cannot remember any failed invalidation on the writer.
		svc := service.NewPostServiceWithCountCache(posts, users, gormrepo.NewCommentRepository(db), gormrepo.NewLikeRepository(db), cache.NewPostCountCache(redis))
		detail, err := svc.GetPostByID(ctx, post.ID, 0)
		if err != nil || detail.Post.Content != want {
			t.Fatalf("detail=%+v err=%v, want %q", detail, err, want)
		}
		return detail.Post.UpdateTime
	}
	version := read("first")
	for _, content := range []string{"second", "third"} {
		if err := posts.UpdatePost(ctx, post.ID, nil, &content); err != nil {
			t.Fatal(err)
		}
		next := read(content)
		if next.Sub(version) != time.Millisecond {
			t.Fatalf("version advance = %s, want 1ms", next.Sub(version))
		}
		version = next
	}
}

func TestCachedPostReadsReuseQueriesAndRespectVisibility(t *testing.T) {
	ctx := context.Background()
	db := testutil.NewTestDB(t)
	users := gormrepo.NewUserRepository(db)
	posts := gormrepo.NewPostRepository(db)
	likes := gormrepo.NewLikeRepository(db)
	c := cache.NewPostCountCache(testutil.NewTestRedis(t))
	svc := service.NewPostServiceWithCountCache(posts, users, gormrepo.NewCommentRepository(db), likes, c)
	author := model.User{Username: "public-reader", Status: model.UserStatusNormal}
	if err := users.CreateUser(ctx, &author); err != nil {
		t.Fatal(err)
	}
	post := model.Post{UserID: author.ID, Visible: model.VisiblePublic, Title: "visible", Content: "public body"}
	if err := posts.CreatePost(ctx, &post); err != nil {
		t.Fatal(err)
	}
	other := model.Post{UserID: author.ID, Visible: model.VisiblePublic, Title: "other post"}
	if err := posts.CreatePost(ctx, &other); err != nil {
		t.Fatal(err)
	}
	if err := likes.Create(ctx, &model.PostLike{PostID: post.ID, UserID: author.ID}); err != nil {
		t.Fatal(err)
	}
	queries := 0
	if err := db.Callback().Query().Before("gorm:query").Register("test:count_post_reads", func(tx *gorm.DB) {
		if !tx.DryRun {
			queries++
		}
	}); err != nil {
		t.Fatal(err)
	}
	readPage := func(q pagination.Query, size int) {
		t.Helper()
		page, err := svc.GetAllPosts(ctx, q)
		if err != nil || len(page.List) != size {
			t.Fatalf("page = %+v, %v, want %d items", page, err, size)
		}
	}
	readPage(pagination.Query{}, 2)
	queries = 0
	readPage(pagination.Query{PageNo: 1, PageSize: 10}, 2)
	if queries != 1 {
		t.Fatalf("warm page issued %d queries, want only the visibility check", queries)
	}
	liked, err := svc.GetPostByID(ctx, post.ID, author.ID)
	if err != nil || !liked.IsLiked {
		t.Fatalf("author detail = %+v, %v", liked, err)
	}
	queries = 0
	guest, err := svc.GetPostByID(ctx, post.ID, 0)
	if err != nil || guest.IsLiked || guest.Post.Content != post.Content || queries != 1 {
		t.Fatalf("warm guest detail = %+v, %v, queries = %d", guest, err, queries)
	}
	if _, err = svc.GetPostByID(ctx, other.ID, 0); err != nil {
		t.Fatal(err)
	}
	interactions := service.NewLikeServiceWithCountCache(likes, posts, users, c)
	if _, err = interactions.Unlike(ctx, post.ID, author.ID); err != nil {
		t.Fatal(err)
	}
	queries = 0
	if _, err = svc.GetPostByID(ctx, other.ID, 0); err != nil || queries != 1 {
		t.Fatalf("unrelated post cache after interaction: err = %v, queries = %d", err, queries)
	}
	if changed, err := svc.GetPostByID(ctx, post.ID, author.ID); err != nil || changed.LikeCount != 0 || changed.IsLiked {
		t.Fatalf("interaction was not applied to the cached post: %+v, %v", changed, err)
	}

	// Bypass service invalidation, as if the write committed while Redis was
	// unavailable to another instance. Cached public data must still disappear.
	if err := posts.UpdatePostVisible(ctx, post.ID, model.VisiblePrivate); err != nil {
		t.Fatal(err)
	}
	readPage(pagination.Query{}, 1)
	for _, viewer := range []uint{0, author.ID + 1} {
		if detail, err := svc.GetPostByID(ctx, post.ID, viewer); !errors.Is(err, bizerr.ErrPostNotFound) || detail != nil {
			t.Fatalf("viewer %d read private detail = %+v, %v", viewer, detail, err)
		}
	}
	if detail, err := svc.GetPostByID(ctx, post.ID, author.ID); err != nil || !detail.Post.IsPrivate() {
		t.Fatalf("owner's private detail = %+v, %v", detail, err)
	}
	if err := svc.SetPostVisible(ctx, post.ID, author.ID, model.VisiblePublic); err != nil {
		t.Fatal(err)
	}
	readPage(pagination.Query{}, 2)
	if err := svc.DeletePost(ctx, post.ID, author.ID); err != nil {
		t.Fatal(err)
	}
	readPage(pagination.Query{}, 1)
}

func TestPublicPageValidationAccountsForExpiredPinOnAnotherPage(t *testing.T) {
	ctx := context.Background()
	posts := gormrepo.NewPostRepository(testutil.NewTestDB(t))
	now := time.Now()
	unpinned := model.Post{UserID: 1, Visible: model.VisiblePublic}
	expired := now.Add(-time.Minute)
	other := model.Post{UserID: 1, Visible: model.VisiblePublic, PinnedUntil: &expired}
	for _, post := range []*model.Post{&unpinned, &other} {
		if err := posts.CreatePost(ctx, post); err != nil {
			t.Fatal(err)
		}
	}
	valid, err := posts.PublicPostsCurrent(ctx, []uint{unpinned.ID}, now.Add(-time.Hour))
	if err != nil || valid {
		t.Fatalf("page sorted before pin expiry: valid = %v, err = %v", valid, err)
	}
	valid, err = posts.PublicPostsCurrent(ctx, []uint{unpinned.ID}, now)
	if err != nil || !valid {
		t.Fatalf("page sorted after pin expiry: valid = %v, err = %v", valid, err)
	}
}
