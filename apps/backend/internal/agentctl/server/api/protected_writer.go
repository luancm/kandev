package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/kandev/kandev/internal/agentctl/types"
)

func (m *ControlServer) handleWriter(c *gin.Context) {
	if !c.GetBool(controlAuthorizationConsumedContextKey) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	id, token := c.Param("id"), c.GetHeader(types.WriterAllocationHeader)
	inst, ok := m.instMgr.GetInstance(id)
	if !ok || token == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	var reply types.WriterStatus
	var err error
	switch c.Param("operation") {
	case "status":
		reply.Boundary, reply.Stopped, err = inst.WriterBoundary(token)
	case "stop":
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 15*time.Second)
		defer cancel()
		reply.Boundary, err = m.instMgr.StopWriter(ctx, id, token)
		reply.Stopped = err == nil
	case "release":
		var b types.WriterBoundary
		if c.ShouldBindJSON(&b) != nil || !b.Valid() {
			c.AbortWithStatus(http.StatusBadRequest)
			return
		}
		err = m.instMgr.ReleaseWriter(c.Request.Context(), id, token, b)
	default:
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if err != nil {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	if c.Param("operation") != "release" {
		reply.ExecutionID = id
		reply.AttemptID = inst.WriterAttempt()
		reply.AllocationToken = token
		reply.PlacementClosed, reply.StartsDrained, reply.Empty = reply.Stopped, reply.Stopped, reply.Stopped
	}
	c.JSON(http.StatusOK, reply)
}
