package httprequest

import (
	"net/url"
	"strconv"

	"my-bbs/internal/service"
	"my-bbs/pkg/pagination"

	"github.com/gin-gonic/gin"
)

type ReplyNotificationQuery struct {
	Before   uint
	PageSize int
}

func BindReplyNotificationQuery(c *gin.Context) (ReplyNotificationQuery, error) {
	q := ReplyNotificationQuery{PageSize: service.DefaultReplyNotificationPageSize}
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		return q, badRequest("通知分页参数无效")
	}
	for key, args := range values {
		if len(args) != 1 {
			return q, badRequest("通知分页参数重复")
		}
		value, err := positiveNotificationNumber(args[0])
		if err != nil {
			return q, err
		}
		switch key {
		case "before":
			q.Before = value
		case "pageSize":
			if value > pagination.MaxPageSize {
				return q, badRequest("字段 pageSize 不能超过 " + strconv.Itoa(pagination.MaxPageSize))
			}
			q.PageSize = int(value)
		default:
			return q, badRequest("通知分页参数无效")
		}
	}
	return q, nil
}

func BindReplyNotificationID(c *gin.Context) (uint, error) {
	return positiveNotificationNumber(c.Param("id"))
}

func positiveNotificationNumber(raw string) (uint, error) {
	value, err := strconv.ParseUint(raw, 10, strconv.IntSize-1)
	if err != nil || value == 0 {
		return 0, badRequest("通知 ID 和分页参数必须是正整数")
	}
	return uint(value), nil
}
