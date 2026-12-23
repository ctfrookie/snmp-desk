package httpapi

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"snmpdesk/internal/jobs"
	"snmpdesk/internal/ping"
	"snmpdesk/internal/snmp"
	"snmpdesk/internal/store"
)

type Server struct {
	manager *jobs.Manager
	token   string
	static  fs.FS
	history *store.Store
}

func NewHandler(manager *jobs.Manager, token string, static fs.FS, history ...*store.Store) http.Handler {
	server := &Server{manager: manager, token: token, static: static}
	if len(history) > 0 {
		server.history = history[0]
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", server.health)
	mux.HandleFunc("POST /api/jobs", server.startJob)
	mux.HandleFunc("POST /api/ping", server.pingTargets)
	mux.HandleFunc("GET /api/jobs/{id}", server.getJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", server.cancelJob)
	mux.HandleFunc("GET /api/history", server.listHistory)
	mux.HandleFunc("GET /api/history/{id}/audit", server.getAudit)
	mux.HandleFunc("DELETE /api/history/{id}", server.deleteHistory)
	mux.HandleFunc("GET /api/traps", server.getTraps)
	mux.HandleFunc("POST /api/traps/start", server.startTraps)
	mux.HandleFunc("POST /api/traps/stop", server.stopTraps)
	mux.HandleFunc("DELETE /api/traps/events", server.clearTraps)
	mux.HandleFunc("/", server.serveUI)
	return server.securityHeaders(server.apiAuth(mux))
}

func (s *Server) getTraps(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": s.manager.Traps().Status(), "events": s.manager.Traps().Events(200)})
}

func (s *Server) startTraps(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request struct {
		Bind      string `json:"bind"`
		Community string `json:"community"`
	}
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式无效"})
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求中包含多余数据或格式错误"})
		return
	}
	if err := s.manager.Traps().Start(request.Bind, request.Community); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, s.manager.Traps().Status())
}

func (s *Server) stopTraps(w http.ResponseWriter, _ *http.Request) {
	s.manager.Traps().Stop()
	writeJSON(w, http.StatusOK, s.manager.Traps().Status())
}

func (s *Server) clearTraps(w http.ResponseWriter, _ *http.Request) {
	s.manager.Traps().Clear()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listHistory(w http.ResponseWriter, r *http.Request) {
	if s.history == nil {
		writeJSON(w, http.StatusOK, []store.JobRecord{})
		return
	}
	items, err := s.history.ListJobs(r.Context(), 100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取历史记录失败"})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) deleteHistory(w http.ResponseWriter, r *http.Request) {
	if err := s.manager.Delete(r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getAudit(w http.ResponseWriter, r *http.Request) {
	if s.history == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "历史记录存储未启用"})
		return
	}
	items, err := s.history.ListAudit(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取操作审计失败"})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "setAllowed": s.manager.SetAllowed()})
}

func (s *Server) startJob(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request snmp.Request
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式无效: " + err.Error()})
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求中包含多余数据或格式错误"})
		return
	}
	job, err := s.manager.Start(request)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}
func (s *Server) pingTargets(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request ping.Request
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式无效: " + err.Error()})
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求中包含多余数据或格式错误"})
		return
	}
	if request.TimeoutMs == 0 {
		request.TimeoutMs = int(ping.DefaultTimeout / time.Millisecond)
	}
	if request.TimeoutMs < int(ping.MinTimeout/time.Millisecond) || request.TimeoutMs > int(ping.MaxTimeout/time.Millisecond) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Ping 超时必须在 250 到 5000 毫秒之间"})
		return
	}
	hosts, err := ping.NormalizeHosts(request.Hosts)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	timeout := time.Duration(request.TimeoutMs) * time.Millisecond
	results := ping.Run(r.Context(), hosts, timeout)
	writeJSON(w, http.StatusOK, ping.BuildReport(results, timeout))
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.manager.Get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.URL.Query().Get("summary") == "1" {
		job.Results = nil
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	if !s.manager.Cancel(r.PathValue("id")) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "任务不存在或已经结束"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "cancellation requested"})
}

func (s *Server) serveUI(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "API endpoint not found"})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if s.static == nil {
		http.Error(w, "frontend assets are not built; run the frontend build first", http.StatusServiceUnavailable)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path != "" {
		if file, err := s.static.Open(path); err == nil {
			file.Close()
			http.FileServer(http.FS(s.static)).ServeHTTP(w, r)
			return
		}
	}
	index, err := s.static.Open("index.html")
	if err != nil {
		http.Error(w, "frontend index is unavailable", http.StatusServiceUnavailable)
		return
	}
	defer index.Close()
	info, err := index.Stat()
	if err != nil {
		http.Error(w, "frontend index is unavailable", http.StatusInternalServerError)
		return
	}
	content, err := io.ReadAll(index)
	if err != nil {
		http.Error(w, "frontend index is unavailable", http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, "index.html", info.ModTime(), bytes.NewReader(content))
}

func (s *Server) apiAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && s.token != "" {
			provided := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if len(provided) != len(s.token) || subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要有效的 Bearer token"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; object-src 'none'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
