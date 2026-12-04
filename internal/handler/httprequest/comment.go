package httprequest

type CreateCommentRequest struct {
	Content          string `json:"content" binding:"required"`
	ReplyToCommentID *uint  `json:"reply_to_comment_id" binding:"omitempty,gt=0"`
}
