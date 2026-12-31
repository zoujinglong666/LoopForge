package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// buildJobs lists the persisted detached build jobs of one run so the UI can
// show progress, queue state and failure classification across restarts.
func (h *runsHandlers) buildJobs(c *gin.Context) {
	id := c.Param("id")
	if !h.repo.RunExists(id) {
		c.JSON(http.StatusNotFound, map[string]string{"error": "run not found"})
		return
	}
	jobs := h.repo.BuildJobsForRun(id)
	c.JSON(http.StatusOK, gin.H{"runId": id, "jobs": jobs})
}
