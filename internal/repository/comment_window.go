package repository

import (
	"context"
	"errors"
	"time"

	"my-bbs/internal/model"
)

var ErrPublicPostNotFound = errors.New("public post not found")

// A zero CreateTime represents a legacy SQL NULL, which sorts first.
type CommentPosition struct {
	ID         uint
	CreateTime time.Time
}

type CommentWindowQuery struct {
	CommentID uint
	Before    *CommentPosition
	After     *CommentPosition
}

type CommentWindow struct {
	List      []model.Comment
	HasBefore bool
	HasAfter  bool
}

type CommentWindowReader interface {
	PublicCommentsCurrent(ctx context.Context, postID uint, ids []uint) (bool, error)
	FindCommentWindow(ctx context.Context, postID uint, q CommentWindowQuery) (CommentWindow, error)
}
