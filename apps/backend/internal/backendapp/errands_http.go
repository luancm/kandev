package backendapp

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/kandev/kandev/internal/auth/authn"
	"github.com/kandev/kandev/internal/authz"
	"github.com/kandev/kandev/internal/common/logger"
	"github.com/kandev/kandev/internal/errands"
	"github.com/kandev/kandev/internal/events"
	"github.com/kandev/kandev/internal/task/models"
	taskservice "github.com/kandev/kandev/internal/task/service"
	"go.uber.org/zap"
)

const errandUnavailable = "errand unavailable"

type errandHTTP struct {
	task  *taskservice.Service
	store *errands.Store
}

func registerErrandRoutes(router *gin.Engine, task *taskservice.Service, store *errands.Store) {
	h := errandHTTP{task, store}
	routes := router.Group("/api/v1/tasks/:id/errands")
	routes.GET("", h.summaries)
	routes.GET("/:errandId", h.detail)
	routes.GET("/:errandId/output", h.output)
	routes.POST("/:errandId/cancel", h.cancel)
}

func (h errandHTTP) scope(c *gin.Context, permission authz.Scope) (errands.TaskScope, bool) {
	ctx := c.Request.Context()
	taskID := c.Param("id")
	if _, ok := authn.IdentityFromContext(ctx); !ok {
		writeErrandResponse(c, nil, errands.ErrUnavailable)
		return errands.TaskScope{}, false
	}
	ws, err := h.task.AuthorizeTaskWorkspace(ctx, taskID, permission)
	if err != nil || ws == "" {
		writeErrandResponse(c, nil, errands.ErrUnavailable)
		return errands.TaskScope{}, false
	}
	return errands.TaskScope{WorkspaceID: ws, TaskID: taskID}, true
}

func (h errandHTTP) summaries(c *gin.Context) {
	scope, ok := h.scope(c, authz.ScopeWorkspaceRead)
	if !ok {
		return
	}
	items, err := h.store.ReadTaskSummaries(c.Request.Context(), scope, c.QueryArray("id"))
	writeErrandResponse(c, items, err)
}

func (h errandHTTP) detail(c *gin.Context) {
	scope, ok := h.scope(c, authz.ScopeWorkspaceRead)
	if !ok {
		return
	}
	detail, err := h.store.ReadTask(c.Request.Context(), scope, c.Param("errandId"))
	writeErrandResponse(c, detail, err)
}

func (h errandHTTP) output(c *gin.Context) {
	scope, ok := h.scope(c, authz.ScopeWorkspaceRead)
	if !ok {
		return
	}
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			writeErrandResponse(c, nil, errands.ErrConflict)
			return
		}
		limit = parsed
	}
	page, err := h.store.ReadTaskOutput(c.Request.Context(), scope, c.Param("errandId"), c.Query("after"), limit)
	writeErrandResponse(c, page, err)
}

func (h errandHTTP) cancel(c *gin.Context) {
	scope, ok := h.scope(c, authz.ScopeTaskWrite)
	if !ok {
		return
	}
	detail, err := h.store.CancelTask(c.Request.Context(), scope, c.Param("errandId"))
	writeErrandResponse(c, detail, err)
}

func writeErrandResponse(c *gin.Context, value any, err error) {
	c.Header("Cache-Control", "no-store")
	switch {
	case err == nil:
		c.JSON(http.StatusOK, value)
	case errors.Is(err, errands.ErrUnavailable):
		c.JSON(http.StatusNotFound, gin.H{"error": errandUnavailable})
	case errors.Is(err, errands.ErrConflict):
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid errand request"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": errandUnavailable})
	}
}

func wireErrandMessagePublisher(store *errands.Store, taskSvc *taskservice.Service, log *logger.Logger) {
	store.SetMessagePublisher(func(ctx context.Context, receipt *models.ConversationMutationReceipt) {
		message := receipt.Operations[0].Message
		if err := taskSvc.PublishMessageEvent(ctx, events.MessageAdded, message, receipt); err != nil {
			log.Warn("publish committed errand entry", zap.Error(err))
		}
		if message.Type == models.MessageTypeErrandRef {
			taskSvc.PublishTaskUpdatedByID(ctx, message.TaskID)
		}
	})
}
