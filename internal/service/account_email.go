package service

import (
	"context"
	"fmt"
	"net/mail"
	"strings"

	"my-bbs/internal/emailverify"
	"my-bbs/internal/model"
	"my-bbs/pkg/bcrypt"
	"my-bbs/pkg/bizerr"
)

// AccountEmailVerification commits proof consumption together with the account change.
type AccountEmailVerification interface {
	EmailAvailable(context.Context, string) (bool, error)
	Send(context.Context, emailverify.Flow, string, string) (emailverify.Receipt, error)
	BindVerified(context.Context, emailverify.Flow, string, string, uint, uint64) error
	RecoverPassword(context.Context, emailverify.Flow, string, uint, uint64, func() (string, error)) error
}

func (s *UserService) UseEmailVerification(email AccountEmailVerification) {
	s.email = email
}

type EmailProof struct {
	Email, VerificationID, Code string
}

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	invalid := bizerr.ErrBadRequest.WithMessage("请输入有效的邮箱地址")
	if len(email) > 254 || strings.ContainsAny(email, "\r\n") {
		return "", invalid
	}
	address, err := mail.ParseAddress(email)
	local, domain, found := strings.Cut(email, "@")
	if err != nil || address.Address != email || address.Name != "" || !found ||
		len(local) > 64 || !strings.Contains(domain, ".") || strings.HasPrefix(domain, "[") {
		return "", invalid
	}
	for i := range len(email) {
		if email[i] <= ' ' || email[i] >= 127 {
			return "", invalid
		}
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", invalid
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
				return "", invalid
			}
		}
	}
	return email, nil
}

func bindingFlow(id uint, version uint64, rawEmail string) (emailverify.Flow, error) {
	email, err := normalizeEmail(rawEmail)
	if err != nil {
		return emailverify.Flow{}, err
	}
	return accountEmailFlow("bind", id, version, email), nil
}

func accountEmailFlow(purpose string, id uint, version uint64, email string) emailverify.Flow {
	return emailverify.Flow{Purpose: purpose, Subject: fmt.Sprintf("%d:%d", id, version), Email: email}
}

var errMailUnavailable = bizerr.ErrServiceUnavailable.WithMessage("邮箱验证服务暂不可用，请稍后再试")

func (s *UserService) SendBindingCode(ctx context.Context, id uint, version uint64, password, rawEmail, requestID, ip string) (emailverify.Receipt, error) {
	flow, err := bindingFlow(id, version, rawEmail)
	if err != nil {
		return emailverify.Receipt{}, err
	}
	if s.email == nil {
		return emailverify.Receipt{}, errMailUnavailable
	}
	user, err := s.getUserOrNotFound(ctx, id)
	if err != nil {
		return emailverify.Receipt{}, err
	}
	if user.SessionVersion != version {
		return emailverify.Receipt{}, bizerr.ErrInvalidToken
	}
	if !bcrypt.CheckPassword(password, user.Password) {
		return emailverify.Receipt{}, bizerr.ErrCurrentPasswordIncorrect
	}
	if user.Email != nil {
		return emailverify.Receipt{}, bizerr.ErrEmailAlreadyBound
	}
	available, err := s.email.EmailAvailable(ctx, flow.Email)
	if err != nil {
		return emailverify.Receipt{}, err
	}
	if !available {
		return emailverify.Receipt{}, bizerr.ErrEmailUnavailable
	}
	return s.email.Send(ctx, flow, requestID, ip)
}

func (s *UserService) BindEmail(ctx context.Context, id uint, version uint64, proof EmailProof) error {
	flow, err := bindingFlow(id, version, proof.Email)
	if err != nil {
		return err
	}
	if s.email == nil {
		return errMailUnavailable
	}
	return s.email.BindVerified(ctx, flow, proof.VerificationID, proof.Code, id, version)
}

func NormalizeRecoveryIdentity(username, email string) (string, string, error) {
	username = strings.TrimSpace(username)
	if err := validateRuneLength(username, "用户名", 3, 64); err != nil {
		return "", "", err
	}
	address, err := normalizeEmail(email)
	return username, address, err
}

func (s *UserService) recoveryAccount(ctx context.Context, username, email string) (*model.User, error) {
	username, address, err := NormalizeRecoveryIdentity(username, email)
	if err != nil {
		return nil, err
	}
	user, err := s.userRepo.FindUserByUsername(ctx, username)
	if err != nil || user == nil {
		return nil, err
	}
	if user.Email == nil || user.EmailVerifiedAt == nil || *user.Email != address {
		return nil, nil
	}
	return user, nil
}

// SendRecoveryCode runs after admission of the anonymous request. Only a verified
// address loaded from the account can become a recipient.
func (s *UserService) SendRecoveryCode(ctx context.Context, username, email, requestID, ip string) error {
	user, err := s.recoveryAccount(ctx, username, email)
	if err != nil || user == nil {
		return err
	}
	return s.sendRecovery(ctx, user, requestID, ip)
}

func (s *UserService) sendRecovery(ctx context.Context, user *model.User, requestID, ip string) error {
	if user.Email == nil || user.EmailVerifiedAt == nil {
		return nil
	}
	if s.email == nil {
		return errMailUnavailable
	}
	flow := accountEmailFlow("recover", user.ID, user.SessionVersion, *user.Email)
	_, err := s.email.Send(ctx, flow, requestID, ip)
	return err
}

func (s *UserService) ConfirmRecovery(ctx context.Context, username, email, code, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	if s.email == nil {
		return errMailUnavailable
	}
	user, err := s.recoveryAccount(ctx, username, email)
	if err != nil {
		return err
	}
	if user == nil {
		return emailverify.ErrInvalidCode
	}
	flow := accountEmailFlow("recover", user.ID, user.SessionVersion, *user.Email)
	return s.email.RecoverPassword(ctx, flow, code, user.ID, user.SessionVersion, func() (string, error) {
		if bcrypt.CheckPassword(newPassword, user.Password) {
			return "", bizerr.ErrNewPasswordSameAsCurrent
		}
		return bcrypt.HashPassword(newPassword)
	})
}
