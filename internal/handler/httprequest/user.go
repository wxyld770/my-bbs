package httprequest

type RegisterRequest struct {
	Username   string `json:"username" binding:"required,min=3,max=64"`
	Password   string `json:"password" binding:"required,min=6,max=64"`
	Nickname   string `json:"nickname" binding:"max=64"`
	InviteCode string `json:"invite_code" binding:"required"`
}

type EmailProof struct {
	Email          string `json:"email" binding:"required,max=254"`
	VerificationID string `json:"verification_id" binding:"required,max=64"`
	EmailCode      string `json:"email_code" binding:"required,len=6,numeric"`
}

type BindEmailCodeRequest struct {
	CurrentPassword string `json:"current_password" binding:"required,max=72"`
	Email           string `json:"email" binding:"required,max=254"`
	RequestID       string `json:"request_id" binding:"required,min=16,max=64"`
}

type RecoveryCodeRequest struct {
	Username  string `json:"username" binding:"required,max=64"`
	Email     string `json:"email" binding:"required,max=254"`
	RequestID string `json:"request_id" binding:"required,min=16,max=64"`
}

type ConfirmRecoveryRequest struct {
	Username    string `json:"username" binding:"required,max=64"`
	Email       string `json:"email" binding:"required,max=254"`
	EmailCode   string `json:"email_code" binding:"required,len=6,numeric"`
	NewPassword string `json:"new_password" binding:"required,min=6,max=64"`
}

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=6,max=64"`
}

type UpdateProfileRequest struct {
	Nickname     string `json:"nickname" binding:"max=64"`
	Introduction string `json:"introduction" binding:"max=1024"`
}

type UpdateAvatarRequest struct {
	AvatarURL *string `json:"avatar_url" binding:"required,max=2048"`
}
