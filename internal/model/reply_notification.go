package model

import "time"

// ReplyNotification stores delivery and read state. The inbox reads the current
// post, reply and author so it follows content edits and visibility changes.
type ReplyNotification struct {
	ID             uint       `gorm:"primaryKey;autoIncrement;index:idx_reply_notifications_recipient_id,priority:2"`
	RecipientID    uint       `gorm:"not null;index:idx_reply_notifications_recipient_id,priority:1;index:idx_reply_notifications_unread,priority:1"`
	PostID         uint       `gorm:"not null"`
	ReplyCommentID uint       `gorm:"not null;uniqueIndex:uk_reply_notifications_comment"`
	CreateTime     time.Time  `gorm:"column:create_time;not null;autoCreateTime"`
	ReadAt         *time.Time `gorm:"index:idx_reply_notifications_unread,priority:2"`
}
