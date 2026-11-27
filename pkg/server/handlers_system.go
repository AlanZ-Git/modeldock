package server

import (
	"fmt"
	"io"
	"llamactl/pkg/instance"
	"llamactl/pkg/manager"
	"net/http"
)

// SetShutdown must be called before serving. The callback only notifies the
// executable's existing graceful-exit path; it never kills arbitrary processes.
func (h *Handler) SetShutdown(stop func()) { h.shutdown = stop }
func (h *Handler) ManagerSystem() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a := h.authMiddleware
		if a == nil || (sessionFromRequest(r, a.sessions) == nil && !a.isValidManagementKey(a.extractAPIKey(r))) {
			writeError(w, 401, "authentication_required", "management authentication required")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == "GET" {
			var gpu any
			if m, ok := h.InstanceManager.(interface{ GPUSelection() manager.GPUSelection }); ok {
				gpu = m.GPUSelection()
			}
			writeJSON(w, 200, map[string]any{"gpu_selection": gpu, "shutdown_available": h.shutdown != nil, "configuration_changes": "edit selected software config; exit normally then relaunch; deletion PIN reloads on each DELETE"})
			return
		}
		b, e := io.ReadAll(io.LimitReader(r.Body, 1025))
		var req struct {
			Confirm bool `json:"confirm"`
		}
		if e != nil || len(b) > 1024 || instance.StrictJSON(b, &req) != nil || !req.Confirm || r.URL.RawQuery != "" {
			writeError(w, 422, "invalid_config", "confirm=true required")
			return
		}
		if h.shutdown == nil {
			writeError(w, 503, "shutdown_unavailable", "launcher shutdown unavailable")
			return
		}
		writeJSON(w, 202, map[string]any{"state": "manager_shutdown_requested"})
		h.shutdown()
	}
}

// VersionHandler godoc
// @Summary Get llamactl version
// @Description Returns the version of the llamactl command
// @Tags System
// @Security ApiKeyAuth
// @Produces text/plain
// @Success 200 {string} string "Version information"
// @Failure 500 {string} string "Internal Server Error"
// @Router /api/v1/version [get]
func (h *Handler) VersionHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		versionInfo := fmt.Sprintf("Version: %s\nCommit: %s\nBuild Time: %s\n", h.cfg.Version, h.cfg.CommitHash, h.cfg.BuildTime)
		writeText(w, http.StatusOK, versionInfo)
	}
}

// ConfigHandler godoc
// @Summary Get server configuration
// @Description Returns the current server configuration (sanitized)
// @Tags System
// @Security ApiKeyAuth
// @Produces application/json
// @Success 200 {object} config.AppConfig "Sanitized configuration"
// @Failure 500 {string} string "Internal Server Error"
// @Router /api/v1/config [get]
func (h *Handler) ConfigHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sanitizedConfig, err := h.cfg.SanitizedCopy()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "sanitized_copy_error", "Failed to get sanitized config")
			return
		}
		writeJSON(w, http.StatusOK, sanitizedConfig)
	}
}
