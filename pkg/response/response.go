package response

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"my-bbs/pkg/bizerr"

	"github.com/gin-gonic/gin"
)

// CodeSuccess 成功业务码
const CodeSuccess = 0

const successMessage = "ok"

// Body 统一响应体
type Body struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// OK 成功响应（可带 data）
func OK(c *gin.Context, data any) {
	OKWithMessage(c, successMessage, data)
}

// OKMsg 成功响应（仅消息）
func OKMsg(c *gin.Context, message string) {
	OKWithMessage(c, message, nil)
}

// OKWithMessage 成功响应，可同时返回业务提示和数据。
func OKWithMessage(c *gin.Context, message string, data any) {
	c.JSON(http.StatusOK, Body{
		Code:    CodeSuccess,
		Message: message,
		Data:    data,
	})
}

// OKIfModified 用于已完成权限检查的 GET，校验值覆盖实际返回的完整 JSON。
func OKIfModified(c *gin.Context, data any) {
	body, err := json.Marshal(Body{Code: CodeSuccess, Message: successMessage, Data: data})
	if err != nil {
		ReportError(c, err)
		return
	}

	tag := fmt.Sprintf(`"%x"`, sha256.Sum256(body))
	c.Header("ETag", tag)
	if matchesETag(c.Request.Header.Values("If-None-Match"), tag) {
		c.Status(http.StatusNotModified)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

func matchesETag(values []string, tag string) bool {
	if len(values) == 1 && strings.TrimSpace(values[0]) == "*" {
		return true
	}
	for _, line := range values {
		for item := range strings.SplitSeq(line, ",") {
			if strings.TrimPrefix(strings.TrimSpace(item), "W/") == tag {
				return true
			}
		}
	}
	return false
}

// Fail 失败响应：自动识别 bizerr.Error，否则当作内部错误
func Fail(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if e, ok := bizerr.As(err); ok {
		c.JSON(e.HTTPStatus, Body{
			Code:    e.Code,
			Message: e.Message,
		})
		return
	}
	c.JSON(http.StatusInternalServerError, Body{
		Code:    bizerr.ErrInternal.Code,
		Message: bizerr.ErrInternal.Message,
	})
}

// ReportError reports an error to ErrorHandler and stops the remaining
// handlers. It deliberately does not write a response: the middleware owns
// error logging and conversion to the public response format.
func ReportError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	_ = c.Error(err)
	c.Abort()
}

// AbortFail 失败并中断后续处理（中间件用）
func AbortFail(c *gin.Context, err error) {
	Fail(c, err)
	c.Abort()
}
