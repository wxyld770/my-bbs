package gormrepo

import (
	"context"
	"errors"

	"my-bbs/internal/model"
	"my-bbs/internal/repository"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CommentRepository struct {
	db *gorm.DB
}

func NewCommentRepository(db *gorm.DB) *CommentRepository {
	return &CommentRepository{db: db}
}

func (r *CommentRepository) Create(ctx context.Context, comment *model.Comment) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Shared locks allow simultaneous replies, while a delete or visibility
		// change must either complete before validation or wait for the insert.
		lock := clause.Locking{Strength: "SHARE"}
		var post model.Post
		err := tx.Clauses(lock).Select("id", "user_id").Where("id = ? AND visible = ?", comment.PostID, model.VisiblePublic).Take(&post).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return repository.ErrPublicPostNotFound
		}
		if err != nil {
			return err
		}
		recipientID := post.UserID
		if comment.ReplyToCommentID != nil {
			var parent model.Comment
			err := replyTargets(tx, comment.PostID).Clauses(lock).Where("id = ?", *comment.ReplyToCommentID).Take(&parent).Error
			if err != nil {
				return err
			}
			var author *model.User
			if comment.User != nil && parent.UserID == comment.User.ID {
				author = comment.User
			} else {
				author, err = NewUserRepository(tx).FindUserByID(ctx, parent.UserID)
				if err != nil {
					return err
				}
			}
			comment.ReplyTo = &model.CommentReference{ID: parent.ID, User: author, Excerpt: parent.Content}
			recipientID = parent.UserID
		}
		if err := tx.Create(comment).Error; err != nil {
			return err
		}
		if recipientID == 0 || recipientID == comment.UserID {
			return nil
		}
		return tx.Create(&model.ReplyNotification{
			RecipientID: recipientID, PostID: comment.PostID,
			ReplyCommentID: comment.ID, CreateTime: comment.CreateTime,
		}).Error
	})
	return translateError(err)
}

func replyTargets(db *gorm.DB, postID uint) *gorm.DB {
	return db.Model(&model.Comment{}).Where("post_id = ?", postID).
		Select("id, user_id, SUBSTR(content, 1, 80) AS content")
}

func (r *CommentRepository) FindReplyTargets(ctx context.Context, postID uint, ids []uint) ([]model.Comment, error) {
	var parents []model.Comment
	err := replyTargets(r.db.WithContext(ctx), postID).Where("id IN ?", ids).Find(&parents).Error
	return parents, translateError(err)
}

func (r *CommentRepository) FindByID(ctx context.Context, id uint) (*model.Comment, error) {
	var comment model.Comment
	result := r.db.WithContext(ctx).First(&comment, id)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, translateError(result.Error)
	}
	return &comment, nil
}

func (r *CommentRepository) FindByPostID(ctx context.Context, postID uint, offset, limit int) ([]model.Comment, error) {
	var comments []model.Comment
	err := r.db.WithContext(ctx).
		Where("post_id = ?", postID).
		Order("create_time ASC, id ASC").
		Offset(offset).
		Limit(limit).
		Find(&comments).Error
	return comments, translateError(err)
}

func (r *CommentRepository) SoftDelete(ctx context.Context, id uint) error {
	return translateDeleteResult(r.db.WithContext(ctx).Delete(&model.Comment{}, id))
}

func (r *CommentRepository) CountByPostID(ctx context.Context, postID uint) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.Comment{}).Where("post_id = ?", postID).Count(&count).Error
	return count, translateError(err)
}

func (r *CommentRepository) CountByPostIDs(ctx context.Context, postIDs []uint) (map[uint]int64, error) {
	counts := make(map[uint]int64, len(postIDs))
	if len(postIDs) == 0 {
		return counts, nil
	}

	var rows []struct {
		PostID uint  `gorm:"column:post_id"`
		Total  int64 `gorm:"column:total"`
	}
	err := r.db.WithContext(ctx).
		Model(&model.Comment{}).
		Select("post_id, COUNT(*) AS total").
		Where("post_id IN ?", postIDs).
		Group("post_id").
		Scan(&rows).Error
	if err != nil {
		return nil, translateError(err)
	}
	for _, row := range rows {
		counts[row.PostID] = row.Total
	}
	return counts, nil
}
