package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/signal-platform/backend/internal/domain"
)

func (s *Server) getLiveConfig(c *gin.Context) {
	cfg, err := s.store.GetLiveConfig(c.Request.Context())
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load live configuration: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}

func (s *Server) putLiveConfig(c *gin.Context) {
	var body domain.LiveConfig
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if err := body.Validate(); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := s.store.SaveLiveConfig(c.Request.Context(), body)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to save live configuration: "+err.Error())
		return
	}
	// Reload immediately so the next live cycle picks up the new settings.
	s.live.Reload()
	c.JSON(http.StatusOK, gin.H{"data": cfg})
}
