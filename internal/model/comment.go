package model

// Comment keeps the chronological feed and optionally references another comment.
type Comment struct {
	BaseModel
	PostID           uint              `gorm:"index;not null" json:"post_id"`
	UserID           uint              `gorm:"index;not null" json:"user_id"`
	Content          string            `gorm:"type:text;not null" json:"content"`
	ReplyToCommentID *uint             `gorm:"column:reply_to_comment_id;comment:回复目标评论ID" json:"reply_to_comment_id,omitempty"`
	ReplyTo          *CommentReference `gorm:"-" json:"-"`
	User             *User             `json:"user" gorm:"-"` // 非 ORM 关联，由 Service 手动填充
}

type CommentReference struct {
	ID      uint
	Deleted bool
	User    *User
	Excerpt string
}

func (Comment) TableComment() string {
	return "评论表"
}
