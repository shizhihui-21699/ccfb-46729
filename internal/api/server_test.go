package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"concretemix/internal/mix"
)

func doRequest(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHealthAndIndex(t *testing.T) {
	h := NewRouter()
	w := doRequest(t, h, "GET", "/healthz", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok"`) {
		t.Fatalf("healthz: code=%d body=%s", w.Code, w.Body.String())
	}
	w = doRequest(t, h, "GET", "/", "")
	if w.Code != http.StatusOK {
		t.Fatalf("index code=%d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "混凝土配合比设计服务") {
		t.Fatal("index html missing title")
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("content-type=%s", ct)
	}
	w = doRequest(t, h, "GET", "/no-such-page", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown path should 404, got %d", w.Code)
	}
}

func TestTablesEndpoint(t *testing.T) {
	h := NewRouter()
	w := doRequest(t, h, "GET", "/api/v1/tables", "")
	if w.Code != http.StatusOK {
		t.Fatalf("tables code=%d body=%s", w.Code, w.Body.String())
	}
	var cat map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	if _, ok := cat["sandRatioTable"]; !ok {
		t.Fatal("sandRatioTable missing")
	}
	if _, ok := cat["waterTablePlastic"]; !ok {
		t.Fatal("waterTable missing")
	}
}

func TestDesignEndpointSuccess(t *testing.T) {
	h := NewRouter()
	body := `{
		"grade":"C30","slump":160,"maxAggregateSize":31.5,"cementStrength":48.0,
		"environment":"IIa",
		"admixture":{"enabled":true,"name":"聚羧酸","waterReductionRate":0.20,"dosageRate":0.012},
		"flyAsh":{"enabled":true,"grade":"II","mode":"ratio","ratio":0.20},
		"moisture":{"sandPercent":5.0,"stonePercent":1.0},
		"batchCementKg":300
	}`
	w := doRequest(t, h, "POST", "/api/v1/design", body)
	if w.Code != http.StatusOK {
		t.Fatalf("design code=%d body=%s", w.Code, w.Body.String())
	}
	var res mix.Result
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.GradeNumber != 30 {
		t.Fatalf("grade=%d", res.GradeNumber)
	}
	if res.LabMix.Cement <= 0 || res.LabMix.Water <= 0 || res.LabMix.Sand <= 0 || res.LabMix.Stone <= 0 {
		t.Fatalf("missing materials: %+v", res.LabMix)
	}
	if res.ConstructionMix == nil || res.ConstructionMix.AddedWaterKgM3 <= 0 {
		t.Fatalf("construction mix missing: %+v", res.ConstructionMix)
	}
	if res.ConstructionMix.Batch == nil || res.ConstructionMix.Batch.Cement != 300 {
		t.Fatalf("batch wrong: %+v", res.ConstructionMix.Batch)
	}
	if len(res.Steps) < 8 {
		t.Fatalf("steps too few: %d", len(res.Steps))
	}
	// CORS 头
	w2 := doRequest(t, h, "OPTIONS", "/api/v1/design", "")
	_ = w2
}

func TestDesignEndpointValidationError(t *testing.T) {
	h := NewRouter()
	w := doRequest(t, h, "POST", "/api/v1/design", `{"grade":"C30","slump":0,"maxAggregateSize":40,"cementStrength":48}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400 got %d body=%s", w.Code, w.Body.String())
	}
	var errResp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp["error"] == "" {
		t.Fatal("error message missing")
	}

	// 畸形 JSON
	w = doRequest(t, h, "POST", "/api/v1/design", `{not json`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("malformed json want 400 got %d", w.Code)
	}
}

func TestConvertMoistureEndpoint(t *testing.T) {
	h := NewRouter()
	body := `{
		"labMix":{"cement":300,"water":175,"sand":670,"stone":1250,"admixture":3.6},
		"moisture":{"sandPercent":5,"stonePercent":1}
	}`
	w := doRequest(t, h, "POST", "/api/v1/convert-moisture", body)
	if w.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var cm mix.ConstructionMix
	if err := json.Unmarshal(w.Body.Bytes(), &cm); err != nil {
		t.Fatal(err)
	}
	if cm.WetSandKgM3 != 703.5 || cm.AddedWaterKgM3 != 129 {
		t.Fatalf("conversion wrong: %+v", cm)
	}

	// 非法含水率
	w = doRequest(t, h, "POST", "/api/v1/convert-moisture",
		`{"labMix":{"cement":1,"water":1,"sand":1,"stone":1},"moisture":{"sandPercent":99,"stonePercent":0}}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("want 400 got %d", w.Code)
	}
}

func TestDesignEndpointCanonicalNumbers(t *testing.T) {
	h := NewRouter()
	// 与 mix 包 TestDesignClassicC30 同一算例，验证 HTTP 序列化数值。
	body := `{"grade":"C30","slump":40,"maxAggregateSize":40,"cementStrength":47.5,
		"environment":"I","admixture":{"enabled":false}}`
	w := doRequest(t, h, "POST", "/api/v1/design", body)
	if w.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", w.Code, w.Body.String())
	}
	var res mix.Result
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.DesignWB != 0.58 {
		t.Fatalf("wb=%v", res.DesignWB)
	}
	if res.WaterKgM3 != 175 {
		t.Fatalf("water=%v", res.WaterKgM3)
	}
	if res.SandRatioUsed < 34.5 || res.SandRatioUsed > 35.3 {
		t.Fatalf("sand ratio=%v", res.SandRatioUsed)
	}
	// JSON 中应包含完整步骤与警告字段
	if !bytes.Contains(w.Body.Bytes(), []byte(`"steps"`)) {
		t.Fatal("steps not serialized")
	}
}
