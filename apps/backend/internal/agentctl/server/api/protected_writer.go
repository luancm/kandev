package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/kandev/kandev/internal/agentctl/server/workerdomain"
	"github.com/kandev/kandev/internal/agentctl/types"
)

const writerRelease = "release"

func (m *ControlServer) handleWriter(c *gin.Context) {
	if !c.GetBool(controlAuthorizationConsumedContextKey) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	id, token := c.Param("id"), c.GetHeader(types.WriterAllocationHeader)
	inst, ok := m.instMgr.GetInstance(id)
	// Release follows a durable positive stop. A lost release reply may be
	// retried after inventory has already forgotten this exact instance.
	if !ok && token != "" && c.Param("operation") == writerRelease {
		c.JSON(http.StatusOK, types.WriterStatus{})
		return
	}
	if !ok || token == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	var reply types.WriterStatus
	var err error
	switch c.Param("operation") {
	case types.WriterJournalReplay:
		m.readStoppedWriterJournal(c, id, token)
		return
	case "status":
		reply.Boundary, reply.Stopped, err = inst.WriterBoundary(token)
	case types.WriterBoundaryStop:
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 15*time.Second)
		defer cancel()
		expected, ok := readWriterBoundary(c)
		if !ok {
			return
		}
		reply.Boundary, err = m.instMgr.StopWriter(ctx, id, token, expected)
		reply.Stopped = err == nil
	case writerRelease:
		m.releaseStoppedWriter(c, id, token)
		return
	default:
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if err != nil {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	reply.ExecutionID = id
	reply.AttemptID = inst.WriterAttempt()
	reply.AllocationToken = token
	reply.PlacementClosed, reply.StartsDrained, reply.Empty = reply.Stopped, reply.Stopped, reply.Stopped
	c.JSON(http.StatusOK, reply)
}

func (m *ControlServer) releaseStoppedWriter(c *gin.Context, id, token string) {
	b, ok := readWriterBoundary(c)
	if !ok {
		return
	}
	if err := m.instMgr.ReleaseWriter(c.Request.Context(), id, token, b); err != nil {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	c.JSON(http.StatusOK, types.WriterStatus{})
}

func readWriterBoundary(c *gin.Context) (types.WriterBoundary, bool) {
	var b types.WriterBoundary
	if c.ShouldBindJSON(&b) != nil || !b.Valid() {
		c.AbortWithStatus(http.StatusBadRequest)
		return types.WriterBoundary{}, false
	}
	return b, true
}

func (m *ControlServer) qualifyWriter(c *gin.Context) {
	if !c.GetBool(controlAuthorizationConsumedContextKey) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	cmd, err := workerdomain.QualifyHost(ctx)
	if err != nil {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	c.JSON(http.StatusOK, gin.H{"command": cmd, "qualified": true, "stop_operation": types.WriterBoundaryStop, "journal_operation": types.WriterJournalReplay})
}

func (m *ControlServer) readStoppedWriterJournal(c *gin.Context, id, token string) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var req types.WriterJournalRequest
	if c.ShouldBindJSON(&req) != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	page, err := m.instMgr.ReadStoppedJournal(c.Request.Context(), id, token, req)
	if err != nil {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	c.JSON(http.StatusOK, page)
}
