package service_test

import (
	"context"
	"testing"
	"time"

	"my-bbs/internal/cache"
	"my-bbs/internal/model"
	"my-bbs/internal/repository/gormrepo"
	"my-bbs/internal/service"
	"my-bbs/tests/testutil"

	"gorm.io/gorm"
)

func TestHotPostCacheReusesRankUntilAuthorChangesOrDayRollsOver(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 2, 3, 23, 59, 59, 0, time.Local)
	db := testutil.NewTestDB(t)
	users := gormrepo.NewUserRepository(db)
	author := model.User{Username: "writer", Nickname: "before", Status: model.UserStatusNormal}
	if err := users.CreateUser(ctx, &author); err != nil {
		t.Fatal(err)
	}
	post := model.Post{BaseModel: model.BaseModel{CreateTime: now.AddDate(0, 0, -1)}, UserID: author.ID, Visible: model.VisiblePublic}
	if err := db.Create(&post).Error; err != nil {
		t.Fatal(err)
	}
	readCache := cache.NewPostCountCache(testutil.NewTestRedis(t))
	svc := service.NewHotPostServiceWithCache(gormrepo.NewHotPostReader(db), users, readCache, func() time.Time { return now })
	var queries int
	if err := db.Callback().Query().Before("gorm:query").Register("test:count_hot_queries", func(*gorm.DB) { queries++ }); err != nil {
		t.Fatal(err)
	}
	read := func() []service.HotPostSummary {
		t.Helper()
		rows, err := svc.GetTodayHotPosts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	assertNickname := func(want string) {
		t.Helper()
		rows := read()
		if len(rows) != 1 || rows[0].Post.User == nil || rows[0].Post.User.Nickname != want {
			t.Fatalf("expected one hot post with author %q, got %+v", want, rows)
		}
	}
	assertNickname("before")
	queries = 0
	assertNickname("before")
	if queries != 1 {
		t.Fatalf("warm hot list ran %d queries, want only the visibility check", queries)
	}
	profile := service.NewUserServiceWithPostCache(users, nil, nil, readCache)
	if err := profile.UpdateProfile(ctx, author.ID, "after", ""); err != nil {
		t.Fatal(err)
	}
	assertNickname("after")
	now = now.Add(time.Second)
	if rows := read(); len(rows) != 0 {
		t.Fatalf("previous day's window survived midnight: %+v", rows)
	}
}
