package repository

import (
	"context"
	"time"

	"my-bbs/internal/model"
)

type ReplyNotificationItem struct {
	ID               uint
	PostID           uint
	PostTitle        string
	ReplyCommentID   uint
	ReplyToCommentID *uint
	AuthorID         uint
	Excerpt          string
	CreateTime       time.Time
	ReadAt           *time.Time
	ReplyAuthor      *model.User `gorm:"-"`
}

type ReplyNotificationRepository interface {
	ListReplies(ctx context.Context, recipientID, before uint, limit int) ([]ReplyNotificationItem, error)
	CountUnread(ctx context.Context, recipientID uint) (int64, error)
	MarkRead(ctx context.Context, recipientID, id uint) error
}
