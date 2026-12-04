package httpresponse

import (
	"time"

	"my-bbs/internal/model"
	"my-bbs/internal/service"
	"my-bbs/pkg/pagination"
)

type CommentResponse struct {
	ID         uint                      `json:"id"`
	CreateTime time.Time                 `json:"create_time"`
	UpdateTime time.Time                 `json:"update_time"`
	PostID     uint                      `json:"post_id"`
	UserID     uint                      `json:"user_id"`
	Content    string                    `json:"content"`
	User       *UserResponse             `json:"user"`
	ReplyTo    *CommentReferenceResponse `json:"reply_to"`
}

type CommentReferenceResponse struct {
	ID      uint          `json:"id"`
	Deleted bool          `json:"deleted"`
	User    *UserResponse `json:"user"`
	Excerpt string        `json:"excerpt"`
}

type CommentContextResponse struct {
	List   []CommentResponse `json:"list"`
	Before *string           `json:"before"`
	After  *string           `json:"after"`
}

func NewCommentContextResponse(window service.CommentContext) CommentContextResponse {
	list := make([]CommentResponse, len(window.List))
	for i, comment := range window.List {
		list[i] = NewCommentResponse(comment)
	}
	return CommentContextResponse{List: list, Before: window.Before, After: window.After}
}

func NewCommentPageResponse(result pagination.Result[model.Comment]) PageResponse[CommentResponse] {
	return newPageResponse(result, NewCommentResponse)
}

func NewCommentResponse(comment model.Comment) CommentResponse {
	var replyTo *CommentReferenceResponse
	if ref := comment.ReplyTo; ref != nil {
		replyTo = &CommentReferenceResponse{ID: ref.ID, Deleted: ref.Deleted, User: newUserResponse(ref.User), Excerpt: ref.Excerpt}
	}
	return CommentResponse{
		ID:         comment.ID,
		CreateTime: comment.CreateTime,
		UpdateTime: comment.UpdateTime,
		PostID:     comment.PostID,
		UserID:     comment.UserID,
		Content:    comment.Content,
		User:       newUserResponse(comment.User),
		ReplyTo:    replyTo,
	}
}
