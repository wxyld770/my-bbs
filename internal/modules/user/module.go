package user

import (
	"my-bbs/internal/authorization"
	"my-bbs/internal/cache"
	"my-bbs/internal/emailverify"
	"my-bbs/internal/handler"
	"my-bbs/internal/middleware"
	"my-bbs/internal/repository/gormrepo"
	"my-bbs/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// Module 用户模块
type Module struct {
	Handler  *handler.UserHandler
	userRepo middleware.UserLookup
	redis    redis.Cmdable
}

// Initialize 初始化用户模块
func Initialize(db *gorm.DB, redisClient redis.Cmdable, admins authorization.AdminChecker, postCaches ...*cache.PostCountCache) *Module {
	var postReads *cache.PostCountCache
	if len(postCaches) > 0 {
		postReads = postCaches[0]
	}
	return InitializeWithEmailVerification(db, redisClient, admins, nil, postReads)
}

func InitializeWithEmailVerification(db *gorm.DB, redisClient redis.Cmdable, admins authorization.AdminChecker, verifier *emailverify.Service, postReads *cache.PostCountCache) *Module {
	repo := gormrepo.NewUserRepository(db)
	invitationRepo := gormrepo.NewInvitationRepository(db)
	svc := service.NewUserServiceWithPostCache(repo, invitationRepo, redisClient, postReads, admins)
	if verifier != nil {
		svc.UseEmailVerification(gormrepo.NewAccountEmailRepository(db, verifier))
	}
	hdl := handler.NewUserHandler(svc)
	return &Module{Handler: hdl, userRepo: repo, redis: redisClient}
}

// Register 实现 router.RouteRegister 接口
func (m *Module) Register(r *gin.RouterGroup) {
	r.POST("/register", m.Handler.Register)
	r.POST("/login", m.Handler.Login)
	r.POST("/password-recovery/code", m.Handler.RequestRecovery)
	r.POST("/password-recovery/confirm", m.Handler.ConfirmRecovery)
	r.GET("/users/:id", m.Handler.GetPublicProfile)

	auth := r.Group("/")
	auth.Use(middleware.Auth(m.userRepo, m.redis))
	{
		auth.POST("/logout", m.Handler.Logout)
		auth.GET("/user/me", m.Handler.GetMe)
		auth.POST("/user/password", m.Handler.ChangePassword)
		auth.POST("/user/email/code", m.Handler.SendBindingCode)
		auth.POST("/user/email/bind", m.Handler.BindEmail)

		write := auth.Group("/")
		write.Use(middleware.RequireActiveUser())
		{
			write.POST("/invitations", m.Handler.GenerateInvitation)
			write.POST("/user/profile", m.Handler.UpdateProfile)
			write.POST("/user/avatar", m.Handler.UpdateAvatar)
			write.POST("/users/:id/mute", m.Handler.MuteUser)
			write.POST("/users/:id/unmute", m.Handler.UnmuteUser)
			write.POST("/users/:id/reset-password", m.Handler.ResetUserPassword)
		}
	}
}
