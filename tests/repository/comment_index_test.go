package repository_test

import (
	"slices"
	"testing"

	"my-bbs/internal/database"
	"my-bbs/internal/model"
	"my-bbs/tests/testutil"
)

func TestMigrateCommentPositionIndex(t *testing.T) {
	db := testutil.NewTestDB(t)
	const name = "idx_comments_post_deleted_created"
	assertIndex := func() {
		t.Helper()
		var columns []string
		if err := db.Raw("SELECT name FROM pragma_index_info(?) ORDER BY seqno", name).Scan(&columns).Error; err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(columns, []string{"post_id", "deleted", "create_time", "id"}) {
			t.Fatalf("unexpected comment index columns: %v", columns)
		}
	}
	assertIndex()

	comment := model.Comment{PostID: 1, UserID: 2, Content: "existing comment"}
	if err := db.Create(&comment).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Migrator().DropIndex(&model.Comment{}, name); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := database.AutoMigrate(db); err != nil {
			t.Fatal(err)
		}
		assertIndex()
	}
	var stored model.Comment
	if err := db.First(&stored, comment.ID).Error; err != nil || stored.Content != comment.Content {
		t.Fatalf("existing comment after migration: %+v, %v", stored, err)
	}
}
