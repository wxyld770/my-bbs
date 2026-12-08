package handler

import (
	"context"
	"net/http"
	"sync"
	"time"

	"my-bbs/internal/emailverify"
	httpreq "my-bbs/internal/handler/httprequest"
	"my-bbs/internal/logger"
	"my-bbs/internal/middleware"
	"my-bbs/internal/service"
	"my-bbs/pkg/bizerr"
	"my-bbs/pkg/response"

	"github.com/gin-gonic/gin"
)

const (
	recoveryQueueSize = 32
	recoveryWorkers   = 2
	recoveryTimeout   = 30 * time.Second
)

type recoveryJob struct {
	username, email, requestID, ip, traceID string
	deadline                                time.Time
}

// Admission is independent of account lookup and the mail provider. Only
// validated fields are copied into the queue; request bodies are not retained.
type recoveryDispatcher struct {
	mu      sync.Mutex
	started bool
	ctx     context.Context
	cancel  context.CancelFunc
	workers sync.WaitGroup
	jobs    chan recoveryJob
	send    func(context.Context, string, string, string, string) error
}

func newRecoveryDispatcher(send func(context.Context, string, string, string, string) error) *recoveryDispatcher {
	ctx, cancel := context.WithCancel(context.Background())
	return &recoveryDispatcher{ctx: ctx, cancel: cancel, jobs: make(chan recoveryJob, recoveryQueueSize), send: send}
}

func (d *recoveryDispatcher) enqueue(job recoveryJob) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx.Err() != nil {
		return false
	}
	if !d.started {
		for range recoveryWorkers {
			d.workers.Go(d.run)
		}
		d.started = true
	}
	job.deadline = time.Now().Add(recoveryTimeout)
	select {
	case d.jobs <- job:
		return true
	default:
		return false
	}
}

func (d *recoveryDispatcher) run() {
	for {
		select {
		case <-d.ctx.Done():
			return
		case job := <-d.jobs:
			if d.ctx.Err() != nil {
				return
			}
			d.process(job)
		}
	}
}

func (d *recoveryDispatcher) process(job recoveryJob) {
	// Gin recovery only covers HTTP goroutines. Keep worker failures isolated
	// without logging mail addresses or content from a provider's panic/error.
	defer func() {
		if recover() != nil {
			logger.Error("password recovery worker panic | request_id=%s", job.traceID)
		}
	}()
	ctx, cancel := context.WithDeadline(d.ctx, job.deadline)
	defer cancel()
	err := ctx.Err()
	if err == nil {
		err = d.send(ctx, job.username, job.email, job.requestID, job.ip)
	}
	if err != nil {
		code := bizerr.ErrInternal.Code
		if business, ok := bizerr.As(err); ok {
			code = business.Code
		}
		logger.Warn("password recovery delivery incomplete | request_id=%s | code=%d", job.traceID, code)
	}
}

// CloseRecovery stops admission and waits for active work before DB/Redis close.
func (h *UserHandler) CloseRecovery() {
	d := h.recovery
	d.mu.Lock()
	d.cancel()
	d.mu.Unlock()
	d.workers.Wait()
}

func writeRecoveryAccepted(c *gin.Context) {
	c.JSON(http.StatusAccepted, response.Body{Code: response.CodeSuccess, Message: "如果信息匹配，验证码将发送到已绑定邮箱"})
}

func (h *UserHandler) RequestRecovery(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req httpreq.RecoveryCodeRequest
	if err := httpreq.BindJSON(c, &req); err != nil {
		response.ReportError(c, err)
		return
	}
	username, email, err := service.NormalizeRecoveryIdentity(req.Username, req.Email)
	if err != nil {
		response.ReportError(c, err)
		return
	}
	if !emailverify.ValidRequestID(req.RequestID) {
		response.ReportError(c, bizerr.ErrBadRequest.WithMessage("发信请求编号无效"))
		return
	}
	if !h.recovery.enqueue(recoveryJob{username: username, email: email, requestID: req.RequestID, ip: c.ClientIP(), traceID: middleware.GetRequestID(c)}) {
		response.ReportError(c, bizerr.ErrServiceUnavailable)
		return
	}
	writeRecoveryAccepted(c)
}

func (h *UserHandler) ConfirmRecovery(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req httpreq.ConfirmRecoveryRequest
	if err := httpreq.BindJSON(c, &req); err != nil {
		response.ReportError(c, err)
		return
	}
	if err := h.userService.ConfirmRecovery(c.Request.Context(), req.Username, req.Email, req.EmailCode, req.NewPassword); err != nil {
		response.ReportError(c, err)
		return
	}
	response.OKMsg(c, "密码修改成功，请重新登录")
}
