package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"my-bbs/internal/cache"
	"my-bbs/internal/model"
	"my-bbs/internal/repository"
	"my-bbs/pkg/bizerr"
)

type CommentContext struct {
	List   []model.Comment
	Before *string
	After  *string
}

type commentCursorData struct {
	PostID    uint   `json:"p"`
	CommentID uint   `json:"c"`
	Created   string `json:"t"`
}

// The token carries its own boundary, including when that comment is later deleted.
func commentCursor(postID uint, comment model.Comment) *string {
	data, _ := json.Marshal(commentCursorData{postID, comment.ID, comment.CreateTime.Format(time.RFC3339Nano)})
	token := base64.RawURLEncoding.EncodeToString(data)
	return &token
}

func ParseCommentCursor(postID uint, token string) (*repository.CommentPosition, error) {
	invalid := bizerr.ErrBadRequest.WithMessage("评论游标无效")
	if len(token) == 0 || len(token) > 192 {
		return nil, invalid
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return nil, invalid
	}
	var cursor commentCursorData
	if err := json.Unmarshal(data, &cursor); err != nil || cursor.PostID != postID || cursor.CommentID == 0 {
		return nil, invalid
	}
	created, err := time.Parse(time.RFC3339Nano, cursor.Created)
	if err != nil {
		return nil, invalid
	}
	return &repository.CommentPosition{ID: cursor.CommentID, CreateTime: created}, nil
}

func (s *CommentService) GetCommentContext(ctx context.Context, postID uint, q repository.CommentWindowQuery) (CommentContext, error) {
	window, err := cache.ReadComments(ctx, s.countCache, postID, commentWindowKey(q), func(ctx context.Context) (repository.CommentWindow, error) {
		return s.commentRepo.FindCommentWindow(ctx, postID, q)
	}, func(ctx context.Context, window repository.CommentWindow) (bool, error) {
		return s.commentsCurrent(ctx, postID, window.List)
	})
	switch {
	case errors.Is(err, repository.ErrPublicPostNotFound):
		return CommentContext{}, bizerr.ErrPostNotFound
	case errors.Is(err, repository.ErrNotFound):
		return CommentContext{}, bizerr.ErrCommentNotFound
	case err != nil:
		return CommentContext{}, err
	}
	if err := s.fillUsers(ctx, window.List); err != nil {
		return CommentContext{}, err
	}
	result := CommentContext{List: window.List}
	if window.HasBefore {
		result.Before = commentCursor(postID, window.List[0])
	}
	if window.HasAfter {
		result.After = commentCursor(postID, window.List[len(window.List)-1])
	}
	return result, nil
}

func commentWindowKey(q repository.CommentWindowQuery) string {
	if q.Before != nil {
		return fmt.Sprintf("before:%d:%s", q.Before.ID, q.Before.CreateTime.UTC().Format(time.RFC3339Nano))
	}
	if q.After != nil {
		return fmt.Sprintf("after:%d:%s", q.After.ID, q.After.CreateTime.UTC().Format(time.RFC3339Nano))
	}
	return fmt.Sprintf("at:%d", q.CommentID)
}

func (s *CommentService) commentsCurrent(ctx context.Context, postID uint, comments []model.Comment) (bool, error) {
	ids := make([]uint, len(comments))
	for i := range comments {
		ids[i] = comments[i].ID
	}
	return s.commentRepo.PublicCommentsCurrent(ctx, postID, ids)
}
