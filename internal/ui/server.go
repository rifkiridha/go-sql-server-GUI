package ui

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"go-sql-server-gui/internal/config"
	dbpkg "go-sql-server-gui/internal/db"
	runtimepkg "go-sql-server-gui/internal/runtime"
)

//go:embed assets/*
var embeddedAssets embed.FS

type server struct {
	assets  fs.FS
	cfg     *config.AppConfig
	manager *runtimepkg.ConnectionManager
	mu      sync.Mutex
}

type appState struct {
	ActiveProfile string                     `json:"active_profile"`
	Profiles      []config.ConnectionProfile `json:"profiles"`
	Connected     map[string]bool            `json:"connected"`
}

type importEnvRequest struct {
	Path string `json:"path"`
}

type activeProfileRequest struct {
	Name string `json:"name"`
}

type saveProfileRequest struct {
	PreviousName string                   `json:"previous_name"`
	Profile      config.ConnectionProfile `json:"profile"`
}

type deleteProfileRequest struct {
	Name string `json:"name"`
}

type connectionRequest struct {
	Name           string `json:"name"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

type explorerResponse struct {
	State    appState       `json:"state"`
	Explorer dbpkg.Explorer `json:"explorer"`
}

type queryRequest struct {
	Name           string     `json:"name"`
	SQL            string     `json:"sql"`
	Mode           dbpkg.Mode `json:"mode"`
	TimeoutSeconds int        `json:"timeout_seconds"`
}

type queryResponse struct {
	State  appState              `json:"state"`
	Result dbpkg.ExecutionResult `json:"result"`
}

type errorResponse struct {
	Error string `json:"error"`
}

func Run() error {
	cfg, err := config.LoadAppConfig()
	if err != nil {
		return err
	}

	assetFS, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		return fmt.Errorf("load embedded assets: %w", err)
	}

	srv := &server{
		assets:  assetFS,
		cfg:     cfg,
		manager: runtimepkg.NewConnectionManager(),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", srv.handleIndex)
	mux.Handle("/assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(assetFS))))
	mux.HandleFunc("/api/state", srv.handleState)
	mux.HandleFunc("/api/active-profile", srv.handleActiveProfile)
	mux.HandleFunc("/api/profiles/import-env", srv.handleImportEnv)
	mux.HandleFunc("/api/profiles/save", srv.handleSaveProfile)
	mux.HandleFunc("/api/profiles/delete", srv.handleDeleteProfile)
	mux.HandleFunc("/api/connections/connect", srv.handleConnect)
	mux.HandleFunc("/api/connections/disconnect", srv.handleDisconnect)
	mux.HandleFunc("/api/explorer", srv.handleExplorer)
	mux.HandleFunc("/api/query", srv.handleQuery)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()
	defer srv.manager.CloseAll()

	url := "http://" + listener.Addr().String()
	log.Printf("go-sql-server-gui available at %s", url)
	openBrowser(url)

	httpServer := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	return httpServer.Serve(listener)
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	data, err := fs.ReadFile(s.assets, "index.html")
	if err != nil {
		http.Error(w, "index.html not found", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *server) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}
	writeJSON(w, http.StatusOK, s.stateSnapshot())
}

func (s *server) handleActiveProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}

	var req activeProfileRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(req.Name) != "" {
		if _, ok := s.cfg.FindProfile(req.Name); !ok {
			writeError(w, http.StatusNotFound, fmt.Errorf("profile %q not found", req.Name))
			return
		}
		s.cfg.ActiveProfile = req.Name
	} else {
		s.cfg.ActiveProfile = ""
	}

	if err := config.SaveAppConfig(*s.cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}

	writeJSON(w, http.StatusOK, s.stateSnapshotLocked())
}

func (s *server) handleImportEnv(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}

	var req importEnvRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	profile, err := config.ProfileFromEnv(req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	writeJSON(w, http.StatusOK, profile)
}

func (s *server) handleSaveProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}

	var req saveProfileRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	if strings.TrimSpace(req.Profile.Name) == "" {
		req.Profile.Name = config.DefaultProfileName(req.Profile)
	}
	if err := req.Profile.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.mu.Lock()
	if req.PreviousName != "" && !strings.EqualFold(req.PreviousName, req.Profile.Name) {
		s.cfg.DeleteProfile(req.PreviousName)
		s.manager.Disconnect(req.PreviousName)
	}
	s.cfg.UpsertProfile(req.Profile)
	s.cfg.ActiveProfile = req.Profile.Name
	if err := config.SaveAppConfig(*s.cfg); err != nil {
		s.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	state := s.stateSnapshotLocked()
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, state)
}

func (s *server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}

	var req deleteProfileRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	target := strings.TrimSpace(req.Name)
	if target == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("profile name is required"))
		return
	}

	s.mu.Lock()
	if !s.cfg.DeleteProfile(target) {
		s.mu.Unlock()
		writeError(w, http.StatusNotFound, fmt.Errorf("profile %q not found", target))
		return
	}
	if err := config.SaveAppConfig(*s.cfg); err != nil {
		s.mu.Unlock()
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	state := s.stateSnapshotLocked()
	s.mu.Unlock()

	s.manager.Disconnect(target)
	writeJSON(w, http.StatusOK, state)
}

func (s *server) handleConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}

	var req connectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	profile, err := s.profileByName(req.Name)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeoutFromSeconds(req.TimeoutSeconds))
	defer cancel()

	handle, err := s.manager.Connect(ctx, profile)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	explorer, err := dbpkg.LoadExplorer(ctx, handle, profile.Database)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	_ = s.setActiveProfile(profile.Name)
	writeJSON(w, http.StatusOK, explorerResponse{
		State:    s.stateSnapshot(),
		Explorer: explorer,
	})
}

func (s *server) handleDisconnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}

	var req connectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	s.manager.Disconnect(strings.TrimSpace(req.Name))
	writeJSON(w, http.StatusOK, s.stateSnapshot())
}

func (s *server) handleExplorer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, http.MethodGet)
		return
	}

	name := strings.TrimSpace(r.URL.Query().Get("name"))
	profile, err := s.profileByName(name)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}

	timeout := timeoutFromSeconds(parseQueryInt(r, "timeout_seconds"))
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	handle, err := s.manager.Connect(ctx, profile)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	explorer, err := dbpkg.LoadExplorer(ctx, handle, profile.Database)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	_ = s.setActiveProfile(profile.Name)
	writeJSON(w, http.StatusOK, explorerResponse{
		State:    s.stateSnapshot(),
		Explorer: explorer,
	})
}

func (s *server) handleQuery(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, http.MethodPost)
		return
	}

	var req queryRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	profile, err := s.profileByName(req.Name)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeoutFromSeconds(req.TimeoutSeconds))
	defer cancel()

	handle, err := s.manager.Connect(ctx, profile)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	result, err := dbpkg.Run(ctx, handle, req.SQL, req.Mode)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	_ = s.setActiveProfile(profile.Name)
	writeJSON(w, http.StatusOK, queryResponse{
		State:  s.stateSnapshot(),
		Result: result,
	})
}

func (s *server) profileByName(name string) (config.ConnectionProfile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	profile, ok := s.cfg.FindProfile(strings.TrimSpace(name))
	if !ok {
		return config.ConnectionProfile{}, fmt.Errorf("profile %q not found", name)
	}
	return profile, nil
}

func (s *server) setActiveProfile(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if name != "" {
		if _, ok := s.cfg.FindProfile(name); !ok {
			return fmt.Errorf("profile %q not found", name)
		}
	}
	s.cfg.ActiveProfile = name
	return config.SaveAppConfig(*s.cfg)
}

func (s *server) stateSnapshot() appState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateSnapshotLocked()
}

func (s *server) stateSnapshotLocked() appState {
	profiles := make([]config.ConnectionProfile, len(s.cfg.Profiles))
	copy(profiles, s.cfg.Profiles)

	connected := make(map[string]bool, len(profiles))
	for _, profile := range profiles {
		connected[profile.Name] = s.manager.IsConnected(profile.Name)
	}

	return appState{
		ActiveProfile: s.cfg.ActiveProfile,
		Profiles:      profiles,
		Connected:     connected,
	}
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, errorResponse{Error: err.Error()})
}

func writeMethodNotAllowed(w http.ResponseWriter, method string) {
	w.Header().Set("Allow", method)
	writeError(w, http.StatusMethodNotAllowed, fmt.Errorf("method not allowed"))
}

func timeoutFromSeconds(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = 30
	}
	return time.Duration(seconds) * time.Second
}

func parseQueryInt(r *http.Request, key string) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return 0
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0
	}
	return value
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
