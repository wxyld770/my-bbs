package notification

import (
	"my-bbs/internal/handler"
	"my-bbs/internal/middleware"
	"my-bbs/internal/repository/gormrepo"
	"my-bbs/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type Module struct {
	handler  *handler.ReplyNotificationHandler
	userRepo middleware.UserLookup
	redis    redis.Cmdable
}

func Initialize(db *gorm.DB, redisClient redis.Cmdable) *Module {
	users := gormrepo.NewUserRepository(db)
	svc := service.NewReplyNotificationService(gormrepo.NewReplyNotificationRepository(db), users)
	return &Module{handler: handler.NewReplyNotificationHandler(svc), userRepo: users, redis: redisClient}
}

func (m *Module) Register(r *gin.RouterGroup) {
	inbox := r.Group("/notifications", middleware.Auth(m.userRepo, m.redis))
	inbox.GET("/replies", m.handler.ListReplies)
	inbox.GET("/unread-count", m.handler.CountUnread)
	inbox.PUT("/:id/read", m.handler.MarkRead)
}
