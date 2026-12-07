package gormrepo

import (
	"context"

	"my-bbs/internal/model"
	"my-bbs/internal/repository"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ReplyNotificationRepository struct {
	db *gorm.DB
}

func NewReplyNotificationRepository(db *gorm.DB) *ReplyNotificationRepository {
	return &ReplyNotificationRepository{db: db}
}

// Only the reply being opened needs to survive. Deleting its parent leaves
// the reply accessible via the normal comment context endpoint.
func visibleReplies(db *gorm.DB, recipientID uint) *gorm.DB {
	return db.Table("reply_notifications AS n").
		Joins("JOIN posts AS p ON p.id = n.post_id AND p.visible = ? AND p.deleted IS NULL", model.VisiblePublic).
		Joins("JOIN comments AS c ON c.id = n.reply_comment_id AND c.post_id = p.id AND c.deleted IS NULL").
		Where("n.recipient_id = ?", recipientID)
}

func (r *ReplyNotificationRepository) ListReplies(ctx context.Context, recipientID, before uint, limit int) ([]repository.ReplyNotificationItem, error) {
	query := visibleReplies(r.db.WithContext(ctx), recipientID)
	if before != 0 {
		query = query.Where("n.id < ?", before)
	}
	var items []repository.ReplyNotificationItem
	err := query.Select("n.id, n.post_id, p.title AS post_title, n.reply_comment_id, c.reply_to_comment_id, c.user_id AS author_id, SUBSTR(c.content, 1, 80) AS excerpt, n.create_time, n.read_at").
		Order("n.id DESC").Limit(limit).Scan(&items).Error
	return items, translateError(err)
}

func (r *ReplyNotificationRepository) CountUnread(ctx context.Context, recipientID uint) (int64, error) {
	var count int64
	err := visibleReplies(r.db.WithContext(ctx), recipientID).Where("n.read_at IS NULL").Count(&count).Error
	return count, translateError(err)
}

func (r *ReplyNotificationRepository) MarkRead(ctx context.Context, recipientID, id uint) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var notification model.ReplyNotification
		err := visibleReplies(tx, recipientID).Select("n.id, n.read_at").Where("n.id = ?", id).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&notification).Error
		if err != nil || notification.ReadAt != nil {
			return err
		}
		return tx.Model(&model.ReplyNotification{}).Where("id = ? AND recipient_id = ? AND read_at IS NULL", id, recipientID).
			Update("read_at", tx.NowFunc()).Error
	})
	return translateError(err)
}
