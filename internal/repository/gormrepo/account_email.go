package gormrepo

import (
	"context"
	"errors"
	"time"

	"my-bbs/internal/emailverify"
	"my-bbs/internal/model"
	"my-bbs/internal/repository"
	"my-bbs/pkg/bizerr"

	"gorm.io/gorm"
)

type AccountEmailRepository struct {
	*emailverify.Service
	db *gorm.DB
}

func NewAccountEmailRepository(db *gorm.DB, verifier *emailverify.Service) *AccountEmailRepository {
	return &AccountEmailRepository{Service: verifier, db: db}
}

func (r *AccountEmailRepository) EmailAvailable(ctx context.Context, address string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Unscoped().Model(&model.User{}).Where("email = ?", address).Count(&count).Error
	return count == 0, err
}

func (r *AccountEmailRepository) BindVerified(ctx context.Context, flow emailverify.Flow, verificationID, code string, id uint, version uint64) error {
	return r.Consume(ctx, flow, verificationID, code, func(tx *gorm.DB) error {
		result := tx.Model(&model.User{}).
			Where("id = ? AND session_version = ? AND email IS NULL", id, version).
			Updates(map[string]any{"email": flow.Email, "email_verified_at": time.Now().UTC()})
		if err := translateError(result.Error); err != nil {
			if errors.Is(err, repository.ErrAlreadyExists) {
				return bizerr.ErrEmailUnavailable
			}
			return err
		}
		if result.RowsAffected == 0 {
			var user model.User
			err := tx.Select("id", "session_version").First(&user, id).Error
			if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && user.SessionVersion != version {
				return bizerr.ErrInvalidToken
			}
			if err != nil {
				return err
			}
			return bizerr.ErrEmailAlreadyBound
		}
		return nil
	})
}

func (r *AccountEmailRepository) RecoverPassword(ctx context.Context, flow emailverify.Flow, code string, id uint, version uint64, hashPassword func() (string, error)) error {
	var hash string
	return r.ConsumeRecovery(ctx, flow, code, func() error {
		var err error
		hash, err = hashPassword()
		return err
	}, func(tx *gorm.DB) error {
		result := tx.Model(&model.User{}).
			Where("id = ? AND session_version = ? AND email = ? AND email_verified_at IS NOT NULL", id, version, flow.Email).
			Updates(map[string]any{"password": hash, "session_version": gorm.Expr("session_version + 1")})
		if result.Error != nil {
			return translateError(result.Error)
		}
		if result.RowsAffected != 1 {
			return emailverify.ErrInvalidCode
		}
		return nil
	})
}
