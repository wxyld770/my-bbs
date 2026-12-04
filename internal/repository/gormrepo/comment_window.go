package gormrepo

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"my-bbs/internal/model"
	"my-bbs/internal/repository"

	"gorm.io/gorm"
)

const commentWindowRadius = 10

// Confirm both the post and the cached rows in one database snapshot.
func (r *CommentRepository) PublicCommentsCurrent(ctx context.Context, postID uint, ids []uint) (bool, error) {
	query := r.db.WithContext(ctx).Model(&model.Post{}).Where("id = ? AND visible = ?", postID, model.VisiblePublic)
	if len(ids) != 0 {
		rows := r.db.Model(&model.Comment{}).Select("COUNT(*)").Where("post_id = ? AND id IN ?", postID, ids)
		query = query.Where("(?) = ?", rows, len(ids))
	}
	var total int64
	err := query.Count(&total).Error
	return total == 1, translateError(err)
}

// Read the parent, target and neighbours from the same database snapshot.
func (r *CommentRepository) FindCommentWindow(ctx context.Context, postID uint, q repository.CommentWindowQuery) (repository.CommentWindow, error) {
	var window repository.CommentWindow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var post model.Post
		err := tx.Select("id").Where("id = ? AND visible = ?", postID, model.VisiblePublic).Take(&post).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return repository.ErrPublicPostNotFound
		}
		if err != nil {
			return err
		}

		switch {
		case q.Before != nil:
			window.List, window.HasBefore, err = commentNeighbours(tx, postID, *q.Before, true, 2*commentWindowRadius)
		case q.After != nil:
			window.List, window.HasAfter, err = commentNeighbours(tx, postID, *q.After, false, 2*commentWindowRadius)
		default:
			var target model.Comment
			if err := tx.Where("post_id = ? AND id = ?", postID, q.CommentID).Take(&target).Error; err != nil {
				return err
			}
			pos := repository.CommentPosition{ID: target.ID, CreateTime: target.CreateTime}
			older, hasBefore, err := commentNeighbours(tx, postID, pos, true, commentWindowRadius)
			if err != nil {
				return err
			}
			newer, hasAfter, err := commentNeighbours(tx, postID, pos, false, commentWindowRadius)
			if err != nil {
				return err
			}
			window.List = append(append(older, target), newer...)
			window.HasBefore, window.HasAfter = hasBefore, hasAfter
		}
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return window, translateError(err)
}

func commentNeighbours(tx *gorm.DB, postID uint, pos repository.CommentPosition, before bool, limit int) ([]model.Comment, bool, error) {
	query := tx.Where("post_id = ?", postID)
	switch {
	case before && pos.CreateTime.IsZero():
		query = query.Where("create_time IS NULL AND id < ?", pos.ID)
	case pos.CreateTime.IsZero():
		query = query.Where("(create_time IS NULL AND id > ?) OR create_time IS NOT NULL", pos.ID)
	case before:
		query = query.Where("create_time IS NULL OR create_time < ? OR (create_time = ? AND id < ?)", pos.CreateTime, pos.CreateTime, pos.ID)
	default:
		query = query.Where("create_time > ? OR (create_time = ? AND id > ?)", pos.CreateTime, pos.CreateTime, pos.ID)
	}
	order := "create_time ASC, id ASC"
	if before {
		order = "create_time DESC, id DESC"
	}
	var rows []model.Comment
	if err := query.Order(order).Limit(limit + 1).Find(&rows).Error; err != nil {
		return nil, false, err
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	if before {
		slices.Reverse(rows)
	}
	return rows, hasMore, nil
}
