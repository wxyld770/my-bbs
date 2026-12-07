package httpresponse

import (
	"time"

	"my-bbs/internal/service"
)

type ReplyNotificationResponse struct {
	ID             uint          `json:"id"`
	Kind           string        `json:"kind"`
	PostID         uint          `json:"post_id"`
	PostTitle      string        `json:"post_title"`
	ReplyCommentID uint          `json:"reply_comment_id"`
	ReplyAuthor    *UserResponse `json:"reply_author"`
	Excerpt        string        `json:"excerpt"`
	CreateTime     time.Time     `json:"create_time"`
	ReadAt         *time.Time    `json:"read_at"`
}

type ReplyNotificationPageResponse struct {
	List    []ReplyNotificationResponse `json:"list"`
	HasMore bool                        `json:"hasMore"`
}

func NewReplyNotificationPageResponse(page service.ReplyNotificationPage) ReplyNotificationPageResponse {
	list := make([]ReplyNotificationResponse, len(page.List))
	for i, n := range page.List {
		kind := "post_comment"
		if n.ReplyToCommentID != nil {
			kind = "comment_reply"
		}
		list[i] = ReplyNotificationResponse{
			ID: n.ID, Kind: kind, PostID: n.PostID, PostTitle: n.PostTitle, ReplyCommentID: n.ReplyCommentID,
			ReplyAuthor: newUserResponse(n.ReplyAuthor), Excerpt: n.Excerpt, CreateTime: n.CreateTime, ReadAt: n.ReadAt,
		}
	}
	return ReplyNotificationPageResponse{List: list, HasMore: page.HasMore}
}

type UnreadNotificationCountResponse struct {
	Count int64 `json:"count"`
}
