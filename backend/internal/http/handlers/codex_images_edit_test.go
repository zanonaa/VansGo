package handlers

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zanonaa/VansGo/backend/internal/database"
)

var editsPNGBytes = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d}

// editsUsageFixture cria as tabelas que finishUsage escreve; o fixture mínimo
// do codex não aplica database.Migrate, e sem elas os testes só geram logs
// "failed to persist".
func editsUsageFixture(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS usageHistory(id INTEGER PRIMARY KEY, timestamp TEXT,provider TEXT,model TEXT,connectionId TEXT,apiKey TEXT,endpoint TEXT,promptTokens INTEGER,completionTokens INTEGER,cost REAL,status TEXT,tokens TEXT,meta TEXT); CREATE TABLE IF NOT EXISTS usageDaily(dateKey TEXT PRIMARY KEY,data TEXT); CREATE TABLE IF NOT EXISTS _meta(key TEXT PRIMARY KEY,value TEXT); CREATE TABLE IF NOT EXISTS requestDetails(id TEXT PRIMARY KEY,timestamp TEXT,provider TEXT,model TEXT,connectionId TEXT,status TEXT,data TEXT,apiKey TEXT,apiKeyName TEXT);`); err != nil {
		t.Fatal(err)
	}
}

func editsMultipartRequest(t *testing.T, model, prompt string, images [][]byte, extra map[string]string) *http.Request {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	writer.WriteField("model", model)
	writer.WriteField("prompt", prompt)
	for field, value := range extra {
		writer.WriteField(field, value)
	}
	for index, image := range images {
		part, err := writer.CreateFormFile("image[]", "entrada-"+string(rune('a'+index))+".png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(image); err != nil {
			t.Fatal(err)
		}
	}
	writer.Close()
	request := httptest.NewRequest("POST", "/v1/images/edits", &buffer)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func editsUpstreamCapture(t *testing.T, db *sql.DB, capture *map[string]any, b64 string) *TranslatorSend {
	t.Helper()
	upstream := codexImagesUpstreamSSE(b64)
	return &TranslatorSend{Connections: database.Connections{DB: db}, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://chatgpt.com/backend-api/codex/responses" {
			t.Fatalf("url: %s", r.URL)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		*capture = body
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(upstream))}, nil
	})}}
}

func editsInputContent(t *testing.T, body map[string]any) []any {
	t.Helper()
	input, _ := body["input"].([]any)
	if len(input) != 1 {
		t.Fatalf("input: %#v", body["input"])
	}
	item, _ := input[0].(map[string]any)
	content, _ := item["content"].([]any)
	return content
}

func editsDecodeImages(t *testing.T, w *httptest.ResponseRecorder) []any {
	t.Helper()
	var images map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &images); err != nil {
		t.Fatalf("json: %v %s", err, w.Body.String())
	}
	data, _ := images["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("data: %s", w.Body.String())
	}
	return data
}

func TestImagesEditsMultipartCodex(t *testing.T) {
	db, key := codexTestConnection(t)
	var capture map[string]any
	editsUsageFixture(t, db)
	send := editsUpstreamCapture(t, db, &capture, "ZWRpdGVk")
	g := &Gateway{DB: db, Send: send}
	request := editsMultipartRequest(t, "cx/gpt-image-1.5", "pinte um chapéu na figura", [][]byte{editsPNGBytes}, map[string]string{"size": "1024x1024"})
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.ImagesEdits(w, request)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	content := editsInputContent(t, capture)
	if len(content) != 2 {
		t.Fatalf("content parts: %#v", content)
	}
	text, _ := content[0].(map[string]any)
	if ttsString(text["type"]) != "input_text" || ttsString(text["text"]) != "pinte um chapéu na figura" {
		t.Fatalf("text part: %#v", text)
	}
	image, _ := content[1].(map[string]any)
	expected := "data:image/png;base64," + base64.StdEncoding.EncodeToString(editsPNGBytes)
	if ttsString(image["type"]) != "input_image" || ttsString(image["image_url"]) != expected || ttsString(image["detail"]) != "auto" {
		t.Fatalf("image part: %#v", image)
	}
	tools, _ := capture["tools"].([]any)
	tool, _ := tools[0].(map[string]any)
	if ttsString(tool["size"]) != "1024x1024" {
		t.Fatalf("tool params: %#v", tool)
	}
	data := editsDecodeImages(t, w)
	if ttsString(data[0].(map[string]any)["b64_json"]) != "ZWRpdGVk" {
		t.Fatalf("data: %s", w.Body.String())
	}
}

func TestImagesEditsMultipartCombo(t *testing.T) {
	db, key := codexTestConnection(t)
	if _, err := db.Exec(`CREATE TABLE settings(id INTEGER PRIMARY KEY,data TEXT); INSERT INTO settings VALUES(1,'{"requireApiKey":false}'); CREATE TABLE combos(id TEXT PRIMARY KEY,name TEXT,kind TEXT,models TEXT,context_length REAL,createdAt TEXT,updatedAt TEXT); INSERT INTO combos VALUES('img','zn-img','image','["cx/gpt-image-1.5"]',NULL,'now','now');`); err != nil {
		t.Fatal(err)
	}
	var capture map[string]any
	editsUsageFixture(t, db)
	send := editsUpstreamCapture(t, db, &capture, "Y29tYm8=")
	g := &Gateway{DB: db, Send: send}
	request := editsMultipartRequest(t, "combo/zn-img", "junte as duas", [][]byte{editsPNGBytes, editsPNGBytes}, nil)
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.ImagesEdits(w, request)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	content := editsInputContent(t, capture)
	if len(content) != 3 {
		t.Fatalf("content parts: %#v", content)
	}
	data := editsDecodeImages(t, w)
	if ttsString(data[0].(map[string]any)["b64_json"]) != "Y29tYm8=" {
		t.Fatalf("data: %s", w.Body.String())
	}
}

func TestImagesEditsJSONDataURI(t *testing.T) {
	db, key := codexTestConnection(t)
	var capture map[string]any
	editsUsageFixture(t, db)
	send := editsUpstreamCapture(t, db, &capture, "anNvbg==")
	g := &Gateway{DB: db, Send: send}
	payload := `{"model":"cx/gpt-image-1.5","prompt":"edição","images":["data:image/png;base64,` + base64.StdEncoding.EncodeToString(editsPNGBytes) + `"]}`
	request := httptest.NewRequest("POST", "/v1/images/edits", strings.NewReader(payload))
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.ImagesEdits(w, request)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	content := editsInputContent(t, capture)
	if len(content) != 2 {
		t.Fatalf("content parts: %#v", content)
	}
	image, _ := content[1].(map[string]any)
	if ttsString(image["type"]) != "input_image" || !strings.HasPrefix(ttsString(image["image_url"]), "data:image/png;base64,") {
		t.Fatalf("image part: %#v", image)
	}
}

func TestImagesEditsJSONRawBase64(t *testing.T) {
	db, key := codexTestConnection(t)
	var capture map[string]any
	editsUsageFixture(t, db)
	send := editsUpstreamCapture(t, db, &capture, "cmF3")
	g := &Gateway{DB: db, Send: send}
	payload := `{"model":"cx/gpt-image-1.5","prompt":"edição","image":"` + base64.StdEncoding.EncodeToString(editsPNGBytes) + `"}`
	request := httptest.NewRequest("POST", "/v1/images/edits", strings.NewReader(payload))
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.ImagesEdits(w, request)
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	content := editsInputContent(t, capture)
	if len(content) != 2 {
		t.Fatalf("content parts: %#v", content)
	}
	image, _ := content[1].(map[string]any)
	if ttsString(image["type"]) != "input_image" || !strings.HasPrefix(ttsString(image["image_url"]), "data:image/png;base64,") {
		t.Fatalf("image part: %#v", image)
	}
}

func TestImagesEditsRejectsFileIDAndMissingFields(t *testing.T) {
	db, key := codexTestConnection(t)
	g := &Gateway{DB: db, Send: &TranslatorSend{Connections: database.Connections{DB: db}}}
	request := httptest.NewRequest("POST", "/v1/images/edits", strings.NewReader(`{"model":"cx/gpt-image-1.5","prompt":"oi","images":[{"file_id":"file-1"}]}`))
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.ImagesEdits(w, request)
	if w.Code != 400 {
		t.Fatalf("file_id: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "file_id") {
		t.Fatalf("message: %s", w.Body.String())
	}
	noPrompt := editsMultipartRequest(t, "cx/gpt-image-1.5", "", nil, nil)
	noPrompt.Header.Set("Authorization", "Bearer "+key)
	w = httptest.NewRecorder()
	g.ImagesEdits(w, noPrompt)
	if w.Code != 400 {
		t.Fatalf("no prompt: %d %s", w.Code, w.Body.String())
	}
	noModel := editsMultipartRequest(t, "", "oi", [][]byte{editsPNGBytes}, nil)
	noModel.Header.Set("Authorization", "Bearer "+key)
	w = httptest.NewRecorder()
	g.ImagesEdits(w, noModel)
	if w.Code != 400 {
		t.Fatalf("no model: %d %s", w.Code, w.Body.String())
	}
}

func TestImagesEditsRequiresAuth(t *testing.T) {
	db, key := codexTestConnection(t)
	// Igual ao fixture de TestImagesRequiresAuthAndValidBody: o mínimo do
	// codex não tem as colunas de ACL; recriamos settings/apiKeys completas.
	if _, err := db.Exec(`CREATE TABLE settings(id INTEGER PRIMARY KEY,data TEXT); INSERT INTO settings VALUES(1,'{"requireApiKey":true}'); DROP TABLE apiKeys; CREATE TABLE apiKeys(id TEXT,key TEXT,name TEXT,machineId TEXT,isActive INTEGER,createdAt TEXT,allowedProviders TEXT,allowedCombos TEXT,allowedKinds TEXT); INSERT INTO apiKeys VALUES('k','secret','test',NULL,1,'now',NULL,NULL,NULL)`); err != nil {
		t.Fatal(err)
	}
	g := &Gateway{DB: db, Send: &TranslatorSend{Connections: database.Connections{DB: db}}}
	w := httptest.NewRecorder()
	g.ImagesEdits(w, httptest.NewRequest("POST", "/v1/images/edits", nil))
	if w.Code != 401 {
		t.Fatalf("missing auth: %d %s", w.Code, w.Body.String())
	}
	// Chave válida sem corpo multipart: erro de parse, não 500.
	request := httptest.NewRequest("POST", "/v1/images/edits", nil)
	request.Header.Set("Authorization", "Bearer secret")
	w = httptest.NewRecorder()
	g.ImagesEdits(w, request)
	if w.Code != 400 {
		t.Fatalf("empty body: %d %s", w.Code, w.Body.String())
	}
	_ = key
}

func editsModerationSSE() string {
	return "event: response.created\n" +
		"data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_mod\",\"status\":\"in_progress\"}}\n\n" +
		"event: response.output_item.done\n" +
		"data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{\"id\":\"igc_1\",\"type\":\"image_generation_call\",\"status\":\"failed\",\"error\":{\"type\":\"image_generation_user_error\",\"code\":\"moderation_blocked\",\"message\":\"Your request was rejected by the safety system.\",\"moderation_details\":{\"categories\":[\"other\"],\"moderation_stage\":\"output\"}}}}\n\n" +
		"event: response.output_item.done\n" +
		"data: {\"type\":\"response.output_item.done\",\"output_index\":1,\"item\":{\"id\":\"msg_1\",\"type\":\"message\",\"status\":\"completed\"}}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_mod\",\"status\":\"completed\"}}\n\n" +
		"data: [DONE]\n\n"
}

func TestImagesEditsModerationBlockedFailsFast(t *testing.T) {
	db, key := codexTestConnection(t)
	upstream := editsModerationSSE()
	requests := 0
	send := &TranslatorSend{Connections: database.Connections{DB: db}, Client: &http.Client{Transport: kiroImportTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(upstream))}, nil
	})}}
	g := &Gateway{DB: db, Send: send}
	request := editsMultipartRequest(t, "cx/gpt-image-1.5", "edite", [][]byte{editsPNGBytes}, nil)
	request.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	g.ImagesEdits(w, request)
	if w.Code != 422 {
		t.Fatalf("status: %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "content-blocked") || !strings.Contains(w.Body.String(), "moderation_blocked") {
		t.Fatalf("message: %s", w.Body.String())
	}
	if requests != 1 {
		t.Fatalf("combo deve interromper na moderação; chamadas upstream: %d", requests)
	}
}
