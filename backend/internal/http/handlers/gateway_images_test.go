package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zanonaa/VansGo/backend/internal/database"
)

func codexImagesUpstreamSSE(b64 string) string {
	return "event: response.created\n" +
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_img\",\"status\":\"in_progress\"}}\n\n" +
		"event: response.image_generation_call.completed\n" +
		"data: {\"type\":\"response.image_generation_call.completed\",\"item\":{\"id\":\"igc_1\",\"type\":\"image_generation_call\",\"status\":\"completed\"}}\n\n" +
		"event: response.output_item.done\n" +
		"data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"id\":\"igc_1\",\"type\":\"image_generation_call\",\"status\":\"completed\",\"result\":\"" + b64 + "\"}}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_img\",\"status\":\"completed\",\"usage\":{\"input_tokens\":12,\"output_tokens\":48}}}\n\n" +
		"data: [DONE]\n\n"
}

func TestImagesRequiresAuthAndValidBody(t *testing.T) {
	db, key := codexTestConnection(t)
	// ValidateApiKey lê name/machineId/createdAt/allowed*: o fixture mínimo
	// do codex não tem essas colunas; recriamos a tabela completa.
	if _, err := db.Exec(`CREATE TABLE settings(id INTEGER PRIMARY KEY,data TEXT); INSERT INTO settings VALUES(1,'{"requireApiKey":true}'); DROP TABLE apiKeys; CREATE TABLE apiKeys(id TEXT,key TEXT,name TEXT,machineId TEXT,isActive INTEGER,createdAt TEXT,allowedProviders TEXT,allowedCombos TEXT,allowedKinds TEXT); INSERT INTO apiKeys VALUES('k','secret','test',NULL,1,'now',NULL,NULL,NULL)`); err != nil {
		t.Fatal(err)
	}
	g := &Gateway{DB: db, Send: &TranslatorSend{Connections: database.Connections{DB: db}}}
	w := httptest.NewRecorder()
	g.Images(w, httptest.NewRequest("POST", "/v1/images/generations", nil))
	if w.Code != 401 {
		t.Fatalf("missing auth: %d %s", w.Code, w.Body.String())
	}
	request := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"cx/gpt-image-1.5"}`))
	request.Header.Set("Authorization", "Bearer "+key)
	w = httptest.NewRecorder()
	g.Images(w, request)
	if w.Code != 400 {
		t.Fatalf("missing prompt: %d %s", w.Code, w.Body.String())
	}
}

func TestImagesCodexGeneration(t *testing.T) {
	db, key := codexTestConnection(t)
	if _, err := db.Exec(`CREATE TABLE usageHistory(id INTEGER PRIMARY KEY, timestamp TEXT,provider TEXT,model TEXT,connectionId TEXT,apiKey TEXT,endpoint TEXT,promptTokens INTEGER,completionTokens INTEGER,cost REAL,status TEXT,tokens TEXT,meta TEXT); CREATE TABLE usageDaily(dateKey TEXT PRIMARY KEY,data TEXT); CREATE TABLE _meta(key TEXT PRIMARY KEY,value TEXT);`); err != nil {
		t.Fatal(err)
	}
	const b64 = "cGljYXNzby1ib2Etdmlldw=="
	upstream := codexImagesUpstreamSSE(b64)
	requests := 0
	send := &TranslatorSend{Connections: database.Connections{DB: db}, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.String() != "https://chatgpt.com/backend-api/codex/responses" {
			t.Fatalf("url: %s", r.URL)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Fatalf("auth: %q", got)
		}
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Fatalf("accept: %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body["model"] != "gpt-5.6-terra" {
			t.Fatalf("chat model: %#v", body["model"])
		}
		if body["stream"] != true || body["store"] != false {
			t.Fatalf("fixed fields: %#v", body)
		}
		tools, _ := body["tools"].([]any)
		if len(tools) != 1 {
			t.Fatalf("tools: %s", body)
		}
		tool, _ := tools[0].(map[string]any)
		if ttsString(tool["type"]) != "image_generation" || ttsString(tool["model"]) != "gpt-image-1.5" {
			t.Fatalf("tool: %#v", tool)
		}
		if ttsString(tool["size"]) != "1536x1024" || ttsString(tool["quality"]) != "high" {
			t.Fatalf("tool params: %#v", tool)
		}
		choice, _ := body["tool_choice"].(map[string]any)
		if ttsString(choice["type"]) != "image_generation" {
			t.Fatalf("tool_choice: %#v", choice)
		}
		input, _ := body["input"].([]any)
		if len(input) != 1 || input[0].(map[string]any)["role"] != "user" {
			t.Fatalf("input: %#v", input)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(upstream))}, nil
	})}}
	g := &Gateway{DB: db, Send: send}
	payload := `{"model":"cx/gpt-image-1.5","prompt":"um gato","size":"1536x1024","quality":"high","stream":true}`
	request := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(payload))
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.Images(w, request)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if requests != 1 {
		t.Fatalf("upstream calls: %d", requests)
	}
	var images map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &images); err != nil {
		t.Fatalf("json: %v %s", err, w.Body.String())
	}
	data, _ := images["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("data: %s", w.Body.String())
	}
	first, _ := data[0].(map[string]any)
	if ttsString(first["b64_json"]) != b64 {
		t.Fatalf("b64: %#v", first)
	}
	var usageCount, promptTokens, completionTokens int
	if err := db.QueryRow(`SELECT count(*),coalesce(sum(promptTokens),0),coalesce(sum(completionTokens),0) FROM usageHistory`).Scan(&usageCount, &promptTokens, &completionTokens); err != nil {
		t.Fatal(err)
	}
	if usageCount != 1 || promptTokens != 12 || completionTokens != 48 {
		t.Fatalf("usage: count=%d prompt=%d completion=%d", usageCount, promptTokens, completionTokens)
	}
}

func TestImagesCodexSuffixedImageModelMapping(t *testing.T) {
	db, key := codexTestConnection(t)
	upstream := codexImagesUpstreamSSE("c3VmZml4")
	send := &TranslatorSend{Connections: database.Connections{DB: db}, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["model"] != "gpt-5.6-luna" {
			t.Fatalf("chat model: %#v", body["model"])
		}
		tools, _ := body["tools"].([]any)
		tool, _ := tools[0].(map[string]any)
		if ttsString(tool["model"]) != "gpt-image-1.5" {
			t.Fatalf("tool model: %#v", tool)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(upstream))}, nil
	})}}
	g := &Gateway{DB: db, Send: send}
	request := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"cx/gpt-5.6-luna-image","prompt":"oi"}`))
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.Images(w, request)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestImagesCodexUpstreamErrorPassthrough(t *testing.T) {
	db, key := codexTestConnection(t)
	send := &TranslatorSend{Connections: database.Connections{DB: db}, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"rate limited"}}`))}, nil
	})}}
	g := &Gateway{DB: db, Send: send}
	request := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"cx/gpt-image-1.5","prompt":"oi"}`))
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.Images(w, request)
	if w.Code != 429 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "rate limited") {
		t.Fatalf("details lost: %s", w.Body.String())
	}
}

func TestImagesComboFallback(t *testing.T) {
	db, key := codexTestConnection(t)
	if _, err := db.Exec(`CREATE TABLE settings(id INTEGER PRIMARY KEY,data TEXT); INSERT INTO settings VALUES(1,'{"requireApiKey":false}'); CREATE TABLE combos(id TEXT PRIMARY KEY,name TEXT,kind TEXT,models TEXT,context_length REAL,createdAt TEXT,updatedAt TEXT); INSERT INTO combos VALUES('img-combo','zn-img','image','["cx/gpt-image-1.5","cx/gpt-5.6-luna-image"]',NULL,'now','now');`); err != nil {
		t.Fatal(err)
	}
	requests := []string{}
	failFirst := true
	upstream := codexImagesUpstreamSSE("Y29tYm8=")
	send := &TranslatorSend{Connections: database.Connections{DB: db}, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		tools, _ := body["tools"].([]any)
		tool, _ := tools[0].(map[string]any)
		requests = append(requests, ttsString(tool["model"]))
		if ttsString(tool["model"]) == "gpt-image-1.5" && failFirst {
			failFirst = false
			return &http.Response{StatusCode: 429, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"rate limited"}}`))}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(upstream))}, nil
	})}}
	g := &Gateway{DB: db, Send: send}
	request := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"combo/zn-img","prompt":"oi"}`))
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.Images(w, request)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if len(requests) != 2 || requests[0] != "gpt-image-1.5" || requests[1] != "gpt-image-1.5" {
		t.Fatalf("fallback order: %#v", requests)
	}
	var images map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &images); err != nil {
		t.Fatalf("json: %v %s", err, w.Body.String())
	}
	data, _ := images["data"].([]any)
	if len(data) != 1 || ttsString(data[0].(map[string]any)["b64_json"]) != "Y29tYm8=" {
		t.Fatalf("data: %s", w.Body.String())
	}
}

func TestImagesComboNonImageRejected(t *testing.T) {
	db, _ := codexTestConnection(t)
	if _, err := db.Exec(`CREATE TABLE settings(id INTEGER PRIMARY KEY,data TEXT); INSERT INTO settings VALUES(1,'{"requireApiKey":false}'); CREATE TABLE combos(id TEXT PRIMARY KEY,name TEXT,kind TEXT,models TEXT,context_length REAL,createdAt TEXT,updatedAt TEXT); INSERT INTO combos VALUES('c','zn-chat','llm','["cx/gpt-5.6-terra"]',NULL,'now','now');`); err != nil {
		t.Fatal(err)
	}
	g := &Gateway{DB: db, Send: &TranslatorSend{Connections: database.Connections{DB: db}}}
	request := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"combo/zn-chat","prompt":"oi"}`))
	w := httptest.NewRecorder()
	g.Images(w, request)
	if w.Code != 400 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestImagesUnsupportedProvider(t *testing.T) {
	db, key := codexTestConnection(t)
	g := &Gateway{DB: db, Send: &TranslatorSend{Connections: database.Connections{DB: db}}}
	request := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"gemini/gemini-3-pro-image","prompt":"oi"}`))
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.Images(w, request)
	if w.Code != 501 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
