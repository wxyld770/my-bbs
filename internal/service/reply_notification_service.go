package service

import (
	"context"
	"errors"

	"my-bbs/internal/model"
	"my-bbs/internal/repository"
	"my-bbs/pkg/bizerr"
	"my-bbs/pkg/pagination"
	"my-bbs/pkg/set"
)

const DefaultReplyNotificationPageSize = 20

type ReplyNotificationPage struct {
	List    []repository.ReplyNotificationItem
	HasMore bool
}

type ReplyNotificationService struct {
	notifications repository.ReplyNotificationRepository
	users         repository.UserReader
}

func NewReplyNotificationService(notifications repository.ReplyNotificationRepository, users repository.UserReader) *ReplyNotificationService {
	return &ReplyNotificationService{notifications: notifications, users: users}
}

func (s *ReplyNotificationService) ListReplies(ctx context.Context, recipientID, before uint, pageSize int) (ReplyNotificationPage, error) {
	var page ReplyNotificationPage
	if recipientID == 0 {
		return page, bizerr.ErrUnauthorized
	}
	if pageSize < 1 || pageSize > pagination.MaxPageSize {
		return page, bizerr.ErrBadRequest.WithMessage("通知分页大小无效")
	}
	items, err := s.notifications.ListReplies(ctx, recipientID, before, pageSize+1)
	if err != nil {
		return page, err
	}
	page.HasMore = len(items) > pageSize
	if page.HasMore {
		items = items[:pageSize]
	}
	ids := make([]uint, len(items))
	for i := range items {
		ids[i] = items[i].AuthorID
	}
	authors, err := s.users.FindUsersByIDs(ctx, set.FromSlice(ids).ToSlice())
	if err != nil {
		return ReplyNotificationPage{}, err
	}
	byID := make(map[uint]*model.User, len(authors))
	for i := range authors {
		byID[authors[i].ID] = &authors[i]
	}
	for i := range items {
		items[i].ReplyAuthor = byID[items[i].AuthorID]
	}
	page.List = items
	return page, nil
}

func (s *ReplyNotificationService) CountUnread(ctx context.Context, recipientID uint) (int64, error) {
	if recipientID == 0 {
		return 0, bizerr.ErrUnauthorized
	}
	return s.notifications.CountUnread(ctx, recipientID)
}

func (s *ReplyNotificationService) MarkRead(ctx context.Context, recipientID, id uint) error {
	if recipientID == 0 {
		return bizerr.ErrUnauthorized
	}
	err := s.notifications.MarkRead(ctx, recipientID, id)
	if errors.Is(err, repository.ErrNotFound) {
		return bizerr.ErrNotFound
	}
	return err
}
