package httprequest

import (
	"net/url"
	"strconv"

	"my-bbs/internal/repository"
	"my-bbs/internal/service"
	"my-bbs/pkg/bizerr"

	"github.com/gin-gonic/gin"
)

func BindCommentContext(c *gin.Context, postID uint) (repository.CommentWindowQuery, error) {
	var q repository.CommentWindowQuery
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(values) != 1 {
		return q, badRequest("请提供一个定位参数 commentId、before 或 after")
	}
	for key, args := range values {
		if len(args) != 1 || args[0] == "" {
			return q, badRequest("评论定位参数无效")
		}
		switch key {
		case "commentId":
			id, err := strconv.ParseUint(args[0], 10, strconv.IntSize)
			if err != nil || id == 0 {
				return q, bizerr.ErrInvalidCommentID
			}
			q.CommentID = uint(id)
		case "before":
			q.Before, err = service.ParseCommentCursor(postID, args[0])
		case "after":
			q.After, err = service.ParseCommentCursor(postID, args[0])
		default:
			return q, badRequest("评论定位参数无效")
		}
	}
	return q, err
}
