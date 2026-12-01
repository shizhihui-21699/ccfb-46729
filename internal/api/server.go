// Package api 提供配合比设计服务的 HTTP 接口与内置技术员页面。
package api

import (
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"concretemix/internal/mix"
)

//go:embed index.html
var indexHTML []byte

// NewRouter 构建并返回 HTTP 路由。
func NewRouter() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", healthHandler)
	mux.HandleFunc("GET /api/v1/tables", tablesHandler)
	mux.HandleFunc("POST /api/v1/design", designHandler)
	mux.HandleFunc("POST /api/v1/convert-moisture", convertMoistureHandler)
	mux.HandleFunc("GET /", indexHandler)

	return cors(logging(mux))
}

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"service":  "concrete-mix-design",
		"standard": "JGJ 55-2011",
		"time":     time.Now().Format(time.RFC3339),
	})
}

func tablesHandler(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, mix.TableCatalog())
}

func designHandler(w http.ResponseWriter, r *http.Request) {
	var req mix.Request
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	res, err := mix.Design(req)
	if err != nil {
		// 参数校验/平衡失败均为客户端输入问题。
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// convertMoistureRequest 含水率换算请求：给定实验室配合比与含水率。
type convertMoistureRequest struct {
	LabMix        mix.MaterialMix  `json:"labMix"`
	Moisture      mix.MoistureSpec `json:"moisture"`
	BatchCementKg float64          `json:"batchCementKg"`
}

func convertMoistureHandler(w http.ResponseWriter, r *http.Request) {
	var req convertMoistureRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体解析失败: "+err.Error())
		return
	}
	if req.Moisture.SandPercent < 0 || req.Moisture.StonePercent < 0 ||
		req.Moisture.SandPercent > 30 || req.Moisture.StonePercent > 30 {
		writeError(w, http.StatusBadRequest, "含水率应在 0~30(%) 之间")
		return
	}
	if req.LabMix.Cement <= 0 || req.LabMix.Water <= 0 || req.LabMix.Sand <= 0 || req.LabMix.Stone <= 0 {
		writeError(w, http.StatusBadRequest, "labMix 必须包含正的 cement/water/sand/stone 用量")
		return
	}
	cm := mix.BuildConstruction(req.LabMix, &req.Moisture, req.BatchCementKg)
	writeJSON(w, http.StatusOK, cm)
}

func indexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(indexHTML)
}

// ---------------------------------------------------------------------------
// 辅助
// ---------------------------------------------------------------------------

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg, "status": status})
}

// logging 记录每个请求的方法、路径、状态与耗时。
func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rw, r)
		log.Printf("%s %s -> %d %s", r.Method, r.URL.Path, rw.status, time.Since(start).Round(time.Millisecond))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// cors 对 API 开放跨域（厂区内其他系统/页面集成用）；同源页面不受影响。
func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
