package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/zanonaa/VansGo/backend/internal/database"
	"github.com/zanonaa/VansGo/backend/internal/providers"
)

// Images é a frente OpenAI-compatible de /v1/images/generations: mesmo ACL
// do chat (modelAuth, allowedKinds "image", providerAllowed) e roteamento por
// provider/model. Combo "combo/<nome>" (kind=image) cai no imagesCombo com
// fallback/round-robin; provider codex usa o executor Responses com a tool
// image_generation forçada; provider openai (apikey) mantém o proxy legado.
func (g *Gateway) Images(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	key, ok := g.modelAuth(w, r)
	if !ok {
		return
	}
	if !gatewayPermission(key, "allowedKinds", "image") {
		g.webError(w, 403, "Image requests are not allowed for this API key")
		return
	}
	if g.Send == nil {
		g.NotPorted(w, r)
		return
	}
	body, err := poolInput(r)
	if err != nil {
		nodeReply(w, 400, map[string]any{"error": "Invalid JSON body"})
		return
	}
	g.imagesDispatch(w, r, key, body)
}

// ImagesEdits é a frente de /v1/images/edits (edição/combinação de imagens de
// entrada). Aceita multipart/form-data — o formato que o cliente opencode
// (protocolo openai-images) usa, com partes image[]/image e mask — e JSON
// com "image"/"images". O body é normalizado e cai no mesmo dispatch do
// generations (combo, ACL e providers).
func (g *Gateway) ImagesEdits(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	key, ok := g.modelAuth(w, r)
	if !ok {
		return
	}
	if !gatewayPermission(key, "allowedKinds", "image") {
		g.webError(w, 403, "Image requests are not allowed for this API key")
		return
	}
	if g.Send == nil {
		g.NotPorted(w, r)
		return
	}
	body, err := imagesEditsBody(r)
	if err != nil {
		nodeReply(w, 400, map[string]any{"error": err.Error()})
		return
	}
	g.imagesDispatch(w, r, key, body)
}

// imagesDispatch é o roteamento comum de generations/edits: prefixo combo,
// ACL de provider e switch por provider. Preserva o requestDetails do chat.
func (g *Gateway) imagesDispatch(w http.ResponseWriter, r *http.Request, key map[string]any, body map[string]any) {
	// Paridade com o chat: "combo/<nome>" é prefixo só de listagem.
	if model := ttsString(body["model"]); strings.HasPrefix(model, "combo/") {
		body["model"] = strings.TrimPrefix(model, "combo/")
	}
	if !strings.Contains(ttsString(body["model"]), "/") {
		if g.imagesCombo(w, r, key, body) {
			return
		}
	}
	modelID := ttsString(body["model"])
	provider, model := splitTranslatorModel(modelID)
	prefix := ""
	if parts := strings.SplitN(modelID, "/", 2); len(parts) == 2 {
		prefix = parts[0]
	}
	// Provider-node definido pelo usuário resolve antes da ACL, como no chat.
	if provider != "" && prefix != "" {
		if nodeID := g.providerNodeID(r.Context(), prefix); nodeID != "" {
			provider = nodeID
		}
	}
	if provider != "" && !g.providerAllowed(key, provider, prefix) {
		g.webError(w, 403, `Provider "`+provider+`" is not allowed for this API key`)
		return
	}
	// requestDetails para todo request roteado (clientRaw em bruto).
	if provider != "" {
		clientRaw, _ := json.Marshal(body)
		usage := &requestUsage{provider: provider, model: model, live: g.LiveUsage, inputEstimate: estimateInputTokens(body), clientRaw: clientRaw, detailID: newDetailID(), started: time.Now()}
		if usage.live != nil {
			usage.live.Track(model, provider, "", true, false)
		}
		r = r.WithContext(context.WithValue(r.Context(), usageContextKey{}, usage))
		defer g.finishUsage(r, usage)
	}
	switch provider {
	case "codex":
		g.Send.SendCodexImages(w, r, provider, model, body)
	case "openai":
		g.imagesOpenAIProxy(w, r)
	default:
		g.webError(w, 501, "Image generation is not implemented for provider: "+provider)
	}
}

// imagesOpenAIProxy preserva o caminho antigo: apikey da conexão openai
// repassada ao /v1/images/generations oficial (dall-e-*, gpt-image-1).
func (g *Gateway) imagesOpenAIProxy(w http.ResponseWriter, r *http.Request) {
	connection, err := g.connection(r.Context(), "openai")
	if err != nil {
		nodeReply(w, 404, map[string]any{"error": "No active connection"})
		return
	}
	metadata, _ := connection["providerSpecificData"].(map[string]any)
	g.proxy(w, r, "https://api.openai.com/v1/images/generations", map[string]string{"Authorization": "Bearer " + ttsString(connection["apiKey"]), "Content-Type": "application/json"}, metadata)
}

// imagesEditsBody normaliza o corpo de /images/edits: multipart/form-data
// (partes image/image[]/mask + campos de texto) vira o mesmo mapa JSON que o
// generations usa, com "images" como lista de data URIs. JSON passa direto
// pelo poolInput (codexImageInputs aceita os formatos image/images).
func imagesEditsBody(r *http.Request) (map[string]any, error) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if !strings.HasPrefix(mediaType, "multipart/") {
		return poolInput(r)
	}
	if err := r.ParseMultipartForm(codexImageMaxBytes); err != nil {
		return nil, fmt.Errorf("invalid multipart form: %w", err)
	}
	defer func() {
		if r.MultipartForm != nil {
			r.MultipartForm.RemoveAll()
		}
	}()
	body := map[string]any{}
	for _, field := range []string{"model", "prompt", "n", "size", "quality", "background", "output_format", "output_compression", "moderation", "input_fidelity"} {
		if value := r.FormValue(field); value != "" {
			body[field] = value
		}
	}
	files := append([]*multipart.FileHeader{}, r.MultipartForm.File["image"]...)
	files = append(files, r.MultipartForm.File["image[]"]...)
	images := make([]any, 0, len(files))
	for _, header := range files {
		data, err := readFilePart(header)
		if err != nil {
			return nil, err
		}
		images = append(images, imageDataURI(data, header.Header.Get("Content-Type")))
	}
	if len(images) > 0 {
		body["images"] = images
	}
	if masks := r.MultipartForm.File["mask"]; len(masks) > 0 {
		data, err := readFilePart(masks[0])
		if err != nil {
			return nil, err
		}
		body["mask"] = imageDataURI(data, masks[0].Header.Get("Content-Type"))
	}
	if ttsString(body["prompt"]) == "" {
		return nil, fmt.Errorf("Prompt is required")
	}
	if ttsString(body["model"]) == "" {
		return nil, fmt.Errorf("Model is required")
	}
	return body, nil
}

func readFilePart(header *multipart.FileHeader) ([]byte, error) {
	file, err := header.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to read image part: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("failed to read image part: %w", err)
	}
	if len(data) > codexImageMaxBytes {
		return nil, fmt.Errorf("image part exceeds %d bytes", codexImageMaxBytes)
	}
	return data, nil
}

// imageDataURI empacota bytes de imagem num data URI, usando o Content-Type
// da parte quando útil e detectando pelos magic bytes caso contrário.
func imageDataURI(data []byte, contentType string) string {
	sniffed := codexImageMime(data)
	if sniffed == "" {
		sniffed = "image/png"
	}
	if declared, _, _ := mime.ParseMediaType(contentType); strings.HasPrefix(declared, "image/") {
		sniffed = declared
	}
	return "data:" + sniffed + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// imagesCombo espelha o chatCombo (open-sse/services/combo.js) para combos
// kind=image: fallback/round-robin tentam cada modelo em ordem; fusion não
// faz sentido para imagem e é recusado com 501.
func (g *Gateway) imagesCombo(w http.ResponseWriter, r *http.Request, key, body map[string]any) bool {
	name := ttsString(body["model"])
	var exists int
	if err := g.DB.QueryRowContext(r.Context(), "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='combos'").Scan(&exists); err != nil {
		g.webError(w, 500, "Failed to load combos")
		return true
	}
	if exists == 0 {
		return false
	}
	combo, err := (database.Combos{DB: g.DB}).ByName(r.Context(), name)
	if err != nil {
		g.webError(w, 500, "Failed to load combos")
		return true
	}
	if combo == nil {
		return false
	}
	if kind := ttsString(combo["kind"]); kind != "image" {
		g.webError(w, 400, `Combo "`+name+`" is not an image combo`)
		return true
	}
	if !gatewayPermission(key, "allowedCombos", name) {
		g.webError(w, 403, `Combo "`+name+`" is not allowed for this API key`)
		return true
	}
	entries, _ := combo["models"].([]any)
	models, err := g.expandComboEntries(r, name, entries)
	if err != nil {
		g.webError(w, 400, err.Error())
		return true
	}
	if len(models) == 0 {
		g.webError(w, 400, "No models configured for combo: "+name)
		return true
	}
	settings, err := database.ReadAuthSettings(r.Context(), g.DB)
	if err != nil {
		g.webError(w, 500, "Failed to load settings")
		return true
	}
	strategy := comboStrategy(settings, name)
	if strategy != "fallback" && strategy != "round-robin" {
		g.webError(w, 501, "Combo strategy not implemented: "+strategy)
		return true
	}
	models = providers.RotateCombo(models, name, strategy, int(pxpipeNum(settings["comboStickyRoundRobinLimit"])))
	// Regra de produto do chat: esgotar todas as conexões do provider antes
	// de saltar para o próximo modelo do combo.
	models, connectionsByProvider, err := g.expandComboConnections(r, models)
	if err != nil {
		g.webError(w, 500, err.Error())
		return true
	}
	occurrences := map[string]int{}
	var last, firstFailure *comboAttempt
	for _, model := range models {
		if r.Context().Err() != nil {
			return true
		}
		candidate := map[string]any{}
		for k, v := range body {
			candidate[k] = v
		}
		candidate["model"] = model
		encoded, err := json.Marshal(candidate)
		if err != nil {
			g.webError(w, 400, err.Error())
			return true
		}
		request := r.Clone(r.Context())
		request.Body = io.NopCloser(bytes.NewReader(encoded))
		attempt := &comboAttempt{destination: w}
		// Repetição do model fixa a próxima conexão ativa (sticky do combo).
		occurrences[model]++
		if fixed := g.comboConnectionCandidate(r, model, occurrences[model], connectionsByProvider); fixed != nil {
			request = request.WithContext(context.WithValue(request.Context(), comboConnectionKey{}, fixed))
		}
		g.Images(attempt, request)
		if attempt.committed || attempt.status >= 200 && attempt.status < 300 {
			if !attempt.committed {
				attempt.commit()
			}
			return true
		}
		if firstFailure == nil {
			firstFailure = attempt
		}
		last = attempt
		if !comboShouldFallback(attempt.status, attempt.failure.String()) {
			// Cadeia interrompida apenas por conteúdo bloqueado.
			last.finalError()
			return true
		}
	}
	if last != nil {
		// Status do PRIMEIRO candidato que falhou + mensagem do ÚLTIMO.
		status := 502
		if firstFailure != nil && firstFailure.status != 0 {
			status = firstFailure.status
		}
		g.webError(w, status, comboFailureMessage(last.failure.Bytes(), last.status))
	} else {
		g.webError(w, 503, "All accounts unavailable")
	}
	return true
}
