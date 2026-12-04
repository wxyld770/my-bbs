package service_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"my-bbs/internal/cache"
	"my-bbs/internal/model"
	"my-bbs/internal/repository/gormrepo"
	"my-bbs/internal/service"
	"my-bbs/pkg/pagination"
	"my-bbs/tests/testutil"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type browseQueryCounter struct {
	logger.Interface
	selects atomic.Int64
}

func (counter *browseQueryCounter) Trace(_ context.Context, _ time.Time, query func() (string, int64), _ error) {
	sql, _ := query()
	if strings.HasPrefix(sql, "SELECT ") {
		counter.selects.Add(1)
	}
}

func TestPublicBrowseCacheWarmReadsAndChanges(t *testing.T) {
	ctx := context.Background()
	counter := &browseQueryCounter{Interface: logger.Discard}
	db := testutil.NewTestDB(t).Session(&gorm.Session{Logger: counter})
	users := gormrepo.NewUserRepository(db)
	posts := gormrepo.NewPostRepository(db)
	likes := gormrepo.NewLikeRepository(db)
	comments := gormrepo.NewCommentRepository(db)
	readCache := cache.NewPostCountCache(testutil.NewTestRedis(t))
	search := service.NewSearchServiceWithCache(gormrepo.NewSearchReader(db), users, comments, likes, readCache, posts)
	authorPosts := service.NewPostServiceWithCountCache(posts, users, comments, likes, readCache)
	profiles := service.NewUserServiceWithPostCache(users, nil, nil, readCache)
	interactions := service.NewLikeServiceWithCountCache(likes, posts, users, readCache)

	author := model.User{Username: "browse-writer", Nickname: "before", Status: model.UserStatusNormal}
	reader := model.User{Username: "reader", Status: model.UserStatusNormal}
	for _, user := range []*model.User{&author, &reader} {
		if err := users.CreateUser(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	post := model.Post{UserID: author.ID, Visible: model.VisiblePublic, Title: "browse title", Content: "body under test"}
	if err := posts.CreatePost(ctx, &post); err != nil {
		t.Fatal(err)
	}
	query := service.SearchQuery{Keyword: "browse", Scope: service.SearchScopeAll, PageNo: 1, PageSize: 10}
	readSearch := func() service.SearchResult {
		t.Helper()
		result, err := search.Search(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	readAuthor := func() []service.PostSummary {
		t.Helper()
		page, err := authorPosts.GetPublicPostsByUser(ctx, author.ID, pagination.Query{PageNo: 1, PageSize: 10})
		if err != nil {
			t.Fatal(err)
		}
		return page.List
	}
	checkSearch := func(nickname string, count int64) {
		t.Helper()
		result := readSearch()
		if len(result.Users.List) != 1 || result.Users.List[0].ID != author.ID || result.Users.List[0].Nickname != nickname || len(result.Posts.List) != 1 {
			t.Fatalf("unexpected search result %+v", result)
		}
		row := result.Posts.List[0]
		if row.Post.ID != post.ID || row.Post.User == nil || row.Post.User.Nickname != nickname || row.LikeCount != count {
			t.Fatalf("unexpected search post %+v, want nickname %q, likes %d", row, nickname, count)
		}
	}
	checkAuthor := func(nickname string, count int64) {
		t.Helper()
		rows := readAuthor()
		if len(rows) != 1 || rows[0].Post.ID != post.ID || rows[0].Post.User == nil || rows[0].Post.User.Nickname != nickname || rows[0].LikeCount != count {
			t.Fatalf("author page %+v, want one post with nickname %q, likes %d", rows, nickname, count)
		}
	}
	checkProfile := func(nickname string) {
		t.Helper()
		profile, err := profiles.GetPublicProfile(ctx, author.ID)
		if err != nil || profile == nil || profile.Nickname != nickname {
			t.Fatalf("profile %+v, err %v, want nickname %q", profile, err, nickname)
		}
	}
	warmQueries := func(want int64, read func()) {
		t.Helper()
		counter.selects.Store(0)
		read()
		if got := counter.selects.Load(); got != want {
			t.Fatalf("warm read used %d SELECTs, want %d", got, want)
		}
	}

	checkSearch("before", 0)
	checkAuthor("before", 0)
	checkProfile("before")
	warmQueries(1, func() { checkSearch("before", 0) })
	warmQueries(1, func() { checkAuthor("before", 0) })
	warmQueries(0, func() { checkProfile("before") })

	if _, err := interactions.Like(ctx, post.ID, reader.ID); err != nil {
		t.Fatal(err)
	}
	// Search refreshes one count, then the author page reuses that count.
	warmQueries(2, func() { checkSearch("before", 1) })
	warmQueries(1, func() { checkAuthor("before", 1) })
	warmQueries(0, func() { checkProfile("before") })

	if err := profiles.UpdateProfile(ctx, author.ID, "after", "edited"); err != nil {
		t.Fatal(err)
	}
	checkSearch("after", 1)
	checkAuthor("after", 1)
	checkProfile("after")

	// Change the DB directly to simulate invalidation lost on another instance.
	if err := posts.UpdatePostVisible(ctx, post.ID, model.VisiblePrivate); err != nil {
		t.Fatal(err)
	}
	if result := readSearch(); len(result.Posts.List) != 0 || len(result.Users.List) != 1 {
		t.Fatalf("search after privacy change %+v", result)
	}
	if rows := readAuthor(); len(rows) != 0 {
		t.Fatalf("author page exposed private post %+v", rows)
	}
}
