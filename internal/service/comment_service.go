package service

import (
	"context"
	"errors"
	"fmt"
	"slices"

	postcache "my-bbs/internal/cache"
	"my-bbs/internal/model"
	"my-bbs/internal/repository"
	"my-bbs/pkg/bizerr"
	"my-bbs/pkg/pagination"
	"my-bbs/pkg/set"
)

type CommentService struct {
	commentRepo repository.CommentRepository
	userRepo    repository.UserReader
	countCache  *postcache.PostCountCache
}

func NewCommentService(
	commentRepo repository.CommentRepository,
	postRepo repository.PostReader,
	userRepo repository.UserReader,
) *CommentService {
	return NewCommentServiceWithCountCache(commentRepo, postRepo, userRepo, nil)
}

func NewCommentServiceWithCountCache(
	commentRepo repository.CommentRepository,
	_ repository.PostReader,
	userRepo repository.UserReader,
	countCache *postcache.PostCountCache,
) *CommentService {
	return &CommentService{
		commentRepo: commentRepo,
		userRepo:    userRepo,
		countCache:  countCache,
	}
}

// CreateComment 在公开帖下发表评论
func (s *CommentService) CreateComment(ctx context.Context, postID, userID uint, content string) (*model.Comment, error) {
	return s.CreateCommentWithReply(ctx, postID, userID, content, nil)
}

func (s *CommentService) CreateCommentWithReply(ctx context.Context, postID, userID uint, content string, replyTo *uint) (*model.Comment, error) {
	var err error
	content, err = requiredTrimmed(content, "评论内容不能为空")
	if err != nil {
		return nil, err
	}
	if err := validateByteLength(content, "评论内容", maxTextFieldBytes); err != nil {
		return nil, err
	}
	actor, err := requireActiveActor(ctx, s.userRepo, userID)
	if err != nil {
		return nil, err
	}
	comment := &model.Comment{
		PostID:           postID,
		UserID:           userID,
		Content:          content,
		User:             actor,
		ReplyToCommentID: replyTo,
	}
	if err := s.commentRepo.Create(ctx, comment); err != nil {
		if errors.Is(err, repository.ErrPublicPostNotFound) {
			return nil, bizerr.ErrPostNotFound
		}
		if errors.Is(err, repository.ErrNotFound) {
			return nil, bizerr.ErrCommentNotFound
		}
		return nil, err
	}
	if s.countCache != nil {
		s.countCache.DeleteCommentCounts(ctx, postID)
		s.countCache.InvalidateHotPosts(ctx)
		s.countCache.InvalidateComments(ctx, postID)
	}
	return comment, nil
}

// ListComments 分页获取公开帖的评论
func (s *CommentService) ListComments(ctx context.Context, postID uint, q pagination.Query) (pagination.Result[model.Comment], error) {
	q.Normalize()
	comments, err := postcache.ReadComments(ctx, s.countCache, postID, fmt.Sprintf("page:%d:%d", q.PageNo, q.PageSize), func(ctx context.Context) ([]model.Comment, error) {
		visible, err := s.commentRepo.PublicCommentsCurrent(ctx, postID, nil)
		if err != nil {
			return nil, err
		}
		if !visible {
			return nil, bizerr.ErrPostNotFound
		}
		return s.commentRepo.FindByPostID(ctx, postID, q.Offset(), q.PageSize)
	}, func(ctx context.Context, comments []model.Comment) (bool, error) {
		return s.commentsCurrent(ctx, postID, comments)
	})
	if err != nil {
		return pagination.Result[model.Comment]{}, err
	}
	if err := s.fillUsers(ctx, comments); err != nil {
		return pagination.Result[model.Comment]{}, err
	}
	return pagination.NewResult(comments, q), nil
}

// DeleteComment 删除评论（仅评论作者）
func (s *CommentService) DeleteComment(ctx context.Context, commentID, userID uint) error {
	if _, err := requireActiveActor(ctx, s.userRepo, userID); err != nil {
		return err
	}
	comment, err := s.commentRepo.FindByID(ctx, commentID)
	if err != nil {
		return err
	}
	if comment == nil {
		return bizerr.ErrCommentNotFound
	}
	if comment.UserID != userID {
		return bizerr.ErrCommentNoPermission
	}
	if err := s.commentRepo.SoftDelete(ctx, commentID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return bizerr.ErrCommentNotFound
		}
		return err
	}
	if s.countCache != nil {
		s.countCache.DeleteCommentCounts(ctx, comment.PostID)
		s.countCache.InvalidateComments(ctx, comment.PostID)
		s.countCache.InvalidateHotPosts(ctx)
	}
	return nil
}

func (s *CommentService) fillUsers(ctx context.Context, comments []model.Comment) error {
	if len(comments) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(comments))
	var targetIDs []uint
	for i := range comments {
		ids = append(ids, comments[i].UserID)
		if id := comments[i].ReplyToCommentID; id != nil {
			targetIDs = append(targetIDs, *id)
		}
	}
	targets := make(map[uint]model.Comment)
	if len(targetIDs) > 0 {
		rows, err := s.commentRepo.FindReplyTargets(ctx, comments[0].PostID, set.FromSlice(targetIDs).ToSlice())
		if err != nil {
			return err
		}
		for _, target := range rows {
			ids = append(ids, target.UserID)
			targets[target.ID] = target
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	users, err := postcache.ReadAuthors(ctx, s.countCache, fmt.Sprintf("comment-authors:%v", ids), func(ctx context.Context) ([]model.User, error) {
		return s.userRepo.FindUsersByIDs(ctx, ids)
	})
	if err != nil {
		return err
	}
	userMap := make(map[uint]*model.User, len(users))
	for i := range users {
		userMap[users[i].ID] = &users[i]
	}
	for i := range comments {
		comments[i].User = userMap[comments[i].UserID]
		if id := comments[i].ReplyToCommentID; id != nil {
			target, ok := targets[*id]
			comments[i].ReplyTo = &model.CommentReference{ID: *id, Deleted: !ok, User: userMap[target.UserID], Excerpt: target.Content}
		}
	}
	return nil
}
