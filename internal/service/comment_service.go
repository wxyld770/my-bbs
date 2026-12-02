package service

import (
	"context"
	"errors"

	postcache "my-bbs/internal/cache"
	"my-bbs/internal/model"
	"my-bbs/internal/repository"
	"my-bbs/pkg/bizerr"
	"my-bbs/pkg/pagination"
	"my-bbs/pkg/set"
)

type CommentService struct {
	commentRepo repository.CommentRepository
	postRepo    repository.PostReader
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
	postRepo repository.PostReader,
	userRepo repository.UserReader,
	countCache *postcache.PostCountCache,
) *CommentService {
	return &CommentService{
		commentRepo: commentRepo,
		postRepo:    postRepo,
		userRepo:    userRepo,
		countCache:  countCache,
	}
}

// CreateComment 在公开帖下发表评论
func (s *CommentService) CreateComment(ctx context.Context, postID, userID uint, content string) (*model.Comment, error) {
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
	if err := s.requirePublicPost(ctx, postID); err != nil {
		return nil, err
	}
	comment := &model.Comment{
		PostID:  postID,
		UserID:  userID,
		Content: content,
		User:    actor,
	}
	if err := s.commentRepo.Create(ctx, comment); err != nil {
		return nil, err
	}
	if s.countCache != nil {
		s.countCache.DeleteCommentCounts(ctx, postID)
		s.countCache.InvalidateHotPosts(ctx)
	}
	return comment, nil
}

// ListComments 分页获取公开帖的评论
func (s *CommentService) ListComments(ctx context.Context, postID uint, q pagination.Query) (pagination.Result[model.Comment], error) {
	if err := s.requirePublicPost(ctx, postID); err != nil {
		return pagination.Result[model.Comment]{}, err
	}
	q.Normalize()
	comments, err := s.commentRepo.FindByPostID(ctx, postID, q.Offset(), q.PageSize)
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
		s.countCache.InvalidateHotPosts(ctx)
	}
	return nil
}

// requirePublicPost 校验帖子存在且公开
func (s *CommentService) requirePublicPost(ctx context.Context, postID uint) error {
	post, err := s.postRepo.FindPostByID(ctx, postID)
	if err != nil {
		return err
	}
	if post == nil || post.IsPrivate() {
		return bizerr.ErrPostNotFound
	}
	return nil
}

func (s *CommentService) fillUsers(ctx context.Context, comments []model.Comment) error {
	if len(comments) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(comments))
	for i := range comments {
		ids = append(ids, comments[i].UserID)
	}
	users, err := s.userRepo.FindUsersByIDs(ctx, set.FromSlice(ids).ToSlice())
	if err != nil {
		return err
	}
	userMap := make(map[uint]*model.User, len(users))
	for i := range users {
		userMap[users[i].ID] = &users[i]
	}
	for i := range comments {
		comments[i].User = userMap[comments[i].UserID]
	}
	return nil
}
