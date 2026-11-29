package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 用户设置保存在 exe 同目录的 config.json，重启后保留。

type appSettings struct {
	Theme         string   `json:"theme"`
	UpdatedAt     int64    `json:"updated_at,omitempty"`
	ExtraAirports []string `json:"extra_airports,omitempty"`
	AirportOrder  []string `json:"airport_order,omitempty"`
}

const maxExtraAirports = 15

var settingsMu sync.Mutex

func settingsPath() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "config.json")
	}
	return "config.json"
}

func loadSettings() appSettings {
	s := appSettings{Theme: "dark"}
	if data, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	if s.Theme != "light" {
		s.Theme = "dark"
	}
	s.ExtraAirports = sanitizeAirports(s.ExtraAirports, maxExtraAirports)
	s.AirportOrder = sanitizeAirports(s.AirportOrder, 30)
	return s
}

func sanitizeAirports(codes []string, limit int) []string {
	out := make([]string, 0, len(codes))
	seen := map[string]bool{}
	for _, raw := range codes {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if len(code) != 4 || seen[code] {
			continue
		}
		ok := true
		for _, r := range code {
			if r < 'A' || r > 'Z' {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		seen[code] = true
		out = append(out, code)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func saveSettings(s appSettings) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(settingsPath(), data, 0o644)
}

func handleConfig(w http.ResponseWriter, r *http.Request) {
	allowCORS(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": loadSettings()})
	case http.MethodPost:
		var req struct {
			Theme         *string   `json:"theme"`
			ExtraAirports *[]string `json:"extra_airports"`
			AirportOrder  *[]string `json:"airport_order"`
			UpdatedAt     int64     `json:"updated_at"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid request"})
			return
		}
		cur := loadSettings()
		if req.Theme != nil {
			if *req.Theme != "light" && *req.Theme != "dark" {
				writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "invalid theme"})
				return
			}
			// 旧请求（时间戳更早）不覆盖更新的选择，避免网络延迟导致闪烁/回退
			if req.UpdatedAt > 0 && req.UpdatedAt < cur.UpdatedAt {
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stale": true, "data": cur})
				return
			}
			cur.Theme = *req.Theme
			if req.UpdatedAt > 0 {
				cur.UpdatedAt = req.UpdatedAt
			}
		}
		if req.ExtraAirports != nil {
			cur.ExtraAirports = sanitizeAirports(*req.ExtraAirports, maxExtraAirports)
		}
		if req.AirportOrder != nil {
			cur.AirportOrder = sanitizeAirports(*req.AirportOrder, 30)
		}
		if err := saveSettings(cur); err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "data": cur})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	}
}