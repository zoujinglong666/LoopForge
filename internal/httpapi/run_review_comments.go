package httpapi

import (
	"net/http"
	"strings"

	"agentflow/internal/domain"

	"github.com/gin-gonic/gin"
)

func (h *runsHandlers) listReviewComments(c *gin.Context) {
	runID := c.Param("id")
	if _, ok := h.repo.Run(runID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
		return
	}
	comments := h.repo.ReviewComments(runID)
	if comments == nil {
		comments = []domain.ReviewComment{}
	}
	c.JSON(http.StatusOK, gin.H{"comments": comments})
}

func (h *runsHandlers) updateReviewCommentStatus(c *gin.Context) {
	runID := c.Param("id")
	if _, ok := h.repo.Run(runID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if !decode(c, &req) {
		return
	}
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "status is required"})
		return
	}
	actorID, actorName := browserAcceptanceActor(h, c)
	comment, err := h.repo.UpdateReviewCommentStatus(runID, c.Param("commentId"), status, actorID, actorName)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"comment": comment})
}
