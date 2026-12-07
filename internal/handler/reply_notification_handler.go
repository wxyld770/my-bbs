package handler

import (
	"my-bbs/internal/handler/httprequest"
	"my-bbs/internal/handler/httpresponse"
	"my-bbs/internal/middleware"
	"my-bbs/internal/service"
	"my-bbs/pkg/response"

	"github.com/gin-gonic/gin"
)

type ReplyNotificationHandler struct {
	service *service.ReplyNotificationService
}

func NewReplyNotificationHandler(s *service.ReplyNotificationService) *ReplyNotificationHandler {
	return &ReplyNotificationHandler{service: s}
}

func (h *ReplyNotificationHandler) ListReplies(c *gin.Context) {
	q, err := httprequest.BindReplyNotificationQuery(c)
	if err != nil {
		response.ReportError(c, err)
		return
	}
	userID, _ := middleware.GetUserID(c)
	page, err := h.service.ListReplies(c.Request.Context(), userID, q.Before, q.PageSize)
	if err != nil {
		response.ReportError(c, err)
		return
	}
	response.OK(c, httpresponse.NewReplyNotificationPageResponse(page))
}

func (h *ReplyNotificationHandler) CountUnread(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	count, err := h.service.CountUnread(c.Request.Context(), userID)
	if err != nil {
		response.ReportError(c, err)
		return
	}
	response.OK(c, httpresponse.UnreadNotificationCountResponse{Count: count})
}

func (h *ReplyNotificationHandler) MarkRead(c *gin.Context) {
	id, err := httprequest.BindReplyNotificationID(c)
	if err != nil {
		response.ReportError(c, err)
		return
	}
	userID, _ := middleware.GetUserID(c)
	if err := h.service.MarkRead(c.Request.Context(), userID, id); err != nil {
		response.ReportError(c, err)
		return
	}
	response.OK(c, nil)
}
