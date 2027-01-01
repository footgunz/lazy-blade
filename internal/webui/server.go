package webui

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/footgunz/lazy-blade/internal/config"
	"github.com/footgunz/lazy-blade/internal/fanctrl"
	"github.com/footgunz/lazy-blade/internal/hid"
	"github.com/footgunz/lazy-blade/internal/keymap"
	"github.com/footgunz/lazy-blade/internal/watcher"
)

//go:embed index.html
var indexHTML []byte

type Server struct {
	mu      sync.Mutex
	ctrl    *hid.Controller
	store   *config.Store
	watcher *watcher.Watcher
	fanMgr  *fanctrl.Manager

	srv  *http.Server
	addr string
}

func New(ctrl *hid.Controller, store *config.Store, w *watcher.Watcher, f *fanctrl.Manager) *Server {
	return &Server{
		ctrl:    ctrl,
		store:   store,
		watcher: w,
		fanMgr:  f,
	}
}

// EnsureStarted starts the 127.0.0.1 HTTP server if not already running and returns its URL.
func (s *Server) EnsureStarted(port int) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.srv != nil && s.addr != "" {
		return "http://" + s.addr + "/", nil
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return "", err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/profile", s.handleProfileUpdate)
	mux.HandleFunc("/api/profile/select", s.handleProfileSelect)
	mux.HandleFunc("/api/profile/create", s.handleProfileCreate)
	mux.HandleFunc("/api/profile/delete", s.handleProfileDelete)
	mux.HandleFunc("/api/settings", s.handleSettings)
	mux.HandleFunc("/api/apply", s.handleApply)
	mux.HandleFunc("/api/perf", s.handlePerf)

	s.addr = ln.Addr().String()
	s.srv = &http.Server{
		Handler:           localOnlyMiddleware(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		_ = s.srv.Serve(ln)
	}()

	return "http://" + s.addr + "/", nil
}

func (s *Server) Stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv = nil
	s.addr = ""
	s.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}

func localOnlyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err == nil && host != "127.0.0.1" && host != "::1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// Basic CSRF guard for mutating API requests: reject foreign Origins.
		if origin := r.Header.Get("Origin"); origin != "" {
			if !strings.HasPrefix(origin, "http://127.0.0.1:") && !strings.HasPrefix(origin, "http://localhost:") {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	st, hwErr := s.ctrl.QueryStatus()
	errMsg := ""
	if hwErr != nil {
		errMsg = hwErr.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"layout":    keymap.Default(),
		"config":    s.store.Get(),
		"autostart": config.IsAutostartEnabled(),
		"hardware":  st,
		"hwError":   errMsg,
	})
}

func (s *Server) handleProfileUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var p config.Profile
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cfg, err := s.store.Update(func(c *config.Config) error {
		if p.ID == "" {
			p.ID = c.ActiveProfileID
		}
		for i := range c.Profiles {
			if c.Profiles[i].ID == p.ID {
				if strings.TrimSpace(p.Name) == "" {
					p.Name = c.Profiles[i].Name
				}
				c.Profiles[i] = p
				return nil
			}
		}
		return fmt.Errorf("profile %q not found", p.ID)
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	res, applyErr := s.watcher.ApplyActive()
	errMsg := ""
	if applyErr != nil {
		errMsg = applyErr.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":         cfg,
		"backlightAwake": res.BacklightAwake,
		"hwError":        errMsg,
	})
}

func (s *Server) handleProfileSelect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cfg, err := s.store.Update(func(c *config.Config) error {
		for _, p := range c.Profiles {
			if p.ID == req.ID {
				c.ActiveProfileID = req.ID
				return nil
			}
		}
		return fmt.Errorf("profile %q not found", req.ID)
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	res, applyErr := s.watcher.ApplyActive()
	errMsg := ""
	if applyErr != nil {
		errMsg = applyErr.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":         cfg,
		"backlightAwake": res.BacklightAwake,
		"hwError":        errMsg,
	})
}

func (s *Server) handleProfileCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Name        string `json:"name"`
		DuplicateID string `json:"duplicateId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Custom Profile"
	}
	newID := fmt.Sprintf("p-%d", time.Now().UnixMilli())
	cfg, err := s.store.Update(func(c *config.Config) error {
		prof := config.Profile{
			ID:         newID,
			Name:       name,
			BaseColor:  "#000044",
			Keys:       map[string]string{},
			Brightness: 60,
			LogoOn:     false,
		}
		if req.DuplicateID != "" {
			for _, existing := range c.Profiles {
				if existing.ID == req.DuplicateID {
					prof.BaseColor = existing.BaseColor
					prof.Brightness = existing.Brightness
					prof.LogoOn = existing.LogoOn
					for k, v := range existing.Keys {
						prof.Keys[k] = v
					}
					break
				}
			}
		}
		c.Profiles = append(c.Profiles, prof)
		c.ActiveProfileID = newID
		return nil
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_, _ = s.watcher.ApplyActive()
	writeJSON(w, http.StatusOK, map[string]any{"config": cfg, "createdId": newID})
}

func (s *Server) handleProfileDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cfg, err := s.store.Update(func(c *config.Config) error {
		if len(c.Profiles) <= 1 {
			return fmt.Errorf("cannot delete the last remaining profile")
		}
		out := make([]config.Profile, 0, len(c.Profiles)-1)
		for _, p := range c.Profiles {
			if p.ID != req.ID {
				out = append(out, p)
			}
		}
		if len(out) == len(c.Profiles) {
			return fmt.Errorf("profile %q not found", req.ID)
		}
		c.Profiles = out
		if c.ActiveProfileID == req.ID {
			c.ActiveProfileID = out[0].ID
		}
		return nil
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_, _ = s.watcher.ApplyActive()
	writeJSON(w, http.StatusOK, map[string]any{"config": cfg})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		RefreshMode *string `json:"refreshMode"`
		Autostart   *bool   `json:"autostart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.Autostart != nil {
		if err := config.SetAutostart(*req.Autostart); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}
	cfg := s.store.Get()
	if req.RefreshMode != nil {
		var err error
		cfg, err = s.store.Update(func(c *config.Config) error {
			c.RefreshMode = *req.RefreshMode
			return nil
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"config":    cfg,
		"autostart": config.IsAutostartEnabled(),
	})
}

func (s *Server) handleApply(w http.ResponseWriter, r *http.Request) {
	res, err := s.watcher.ApplyActive()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"backlightAwake": res.BacklightAwake,
	})
}

func (s *Server) handlePerf(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		var live fanctrl.Status
		if s.fanMgr != nil {
			live = s.fanMgr.Snapshot()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"perf": s.store.Get().Perf,
			"live": live,
		})

	case http.MethodPut, http.MethodPost:
		var nextPerf config.PerfConfig
		if err := json.NewDecoder(r.Body).Decode(&nextPerf); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		cfg, err := s.store.Update(func(c *config.Config) error {
			c.Perf = nextPerf
			return nil
		})
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if s.fanMgr != nil {
			s.fanMgr.TriggerApply()
			// Give control loop a brief moment to apply immediately for crisp UI feedback
			time.Sleep(80 * time.Millisecond)
		}
		var live fanctrl.Status
		if s.fanMgr != nil {
			live = s.fanMgr.Snapshot()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"perf": cfg.Perf,
			"live": live,
		})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
