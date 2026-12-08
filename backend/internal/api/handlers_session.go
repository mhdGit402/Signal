package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// liveSession reports the forward-only startup state of the engine: the
// application session id, when it initialized, from when signals may be
// generated, and per-stream readiness with the first eligible candle.
func (s *Server) liveSession(c *gin.Context) {
	session := s.live.EngineSession()
	c.JSON(http.StatusOK, gin.H{"data": session})
}

// signalHistoryInfo describes the composition of stored signal history so the
// UI can explain what it is showing without loading rows.
func (s *Server) signalHistoryInfo(c *gin.Context) {
	ctx := c.Request.Context()
	session := s.live.EngineSession()
	counts, err := s.store.CountSignalsByMode(ctx)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to count signal history: "+err.Error())
		return
	}
	sessions, err := s.store.ListEngineSessions(ctx, 10)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load engine sessions: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"scope":          "forward",
		"defaultScope":   "forward",
		"generationMode": "forward",
		"forwardSignals": counts["forward"],
		"legacySignals":  counts["legacy"],
		"totalSignals":   counts["forward"] + counts["legacy"],
		"session":        session,
		"recentSessions": sessions,
		"serverTime":     time.Now().UTC(),
	}})
}
