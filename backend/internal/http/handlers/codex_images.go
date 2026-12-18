package handlers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// codexImagesChatModel mapeia o modelo image pedido para o par (chat model,
// tool model) do backend Codex. O upstream só aceita image_generation com um
// chat model no body; validação empírica (2026-12): gpt-image-* roda com
// gpt-5.6-terra e a tool carrega o modelo image pedido; os sufixados
// "-image" rodam no chat base com a tool gpt-image-1.5.
func codexImagesChatModel(model string) (string, string) {
	if strings.HasPrefix(model, "gpt-image") {
		return "gpt-5.6-terra", model
	}
	if strings.HasSuffix(model, "-image") {
		return strings.TrimSuffix(model, "-image"), "gpt-image-1.5"
	}
	return "gpt-5.6-terra", model
}

// codexImageModerationError marca falha de moderação do upstream (saída
// bloqueada pelo safety system) para propagar ao cliente e abortar o
// fallback do combo sem insistir na mesma recusa.
type codexImageModerationError struct {
	code    string
	message string
}

func (e *codexImageModerationError) Error() string { return e.message }

// codexImagesResultFromSSE extrai os base64 dos image_generation_call do SSE
// do Codex. foldResponsesStream não serve: só guarda response.completed, e a
// imagem chega antes, em response.output_item.done (item.result). Itens com
// status failed (ex.: moderação de saída) viram falha tipada em vez de um
// genérico "no image".
func codexImagesResultFromSSE(raw []byte) ([]string, error) {
	results := []string{}
	var failure error
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return nil, fmt.Errorf("Invalid provider SSE JSON: %w", err)
		}
		switch ttsString(event["type"]) {
		case "response.output_item.done":
			item, _ := event["item"].(map[string]any)
			if ttsString(item["type"]) == "image_generation_call" {
				if b64 := ttsString(item["result"]); b64 != "" {
					results = append(results, b64)
				}
				if itemErr, ok := item["error"].(map[string]any); ok {
					code := ttsString(itemErr["code"])
					message := firstNonEmptyString(itemErr["message"], itemErr["type"])
					if code == "" && message == "" {
						continue
					}
					if message == "" {
						message = "image generation item failed upstream"
					}
					if strings.Contains(strings.ToLower(code), "moderation") {
						failure = &codexImageModerationError{code: code, message: fmt.Sprintf("content-blocked: upstream image moderation rejected the output (%s): %s", code, message)}
					} else {
						failure = fmt.Errorf("%s: %s", code, message)
					}
				}
			}
		case "response.failed", "response.incomplete":
			response, _ := event["response"].(map[string]any)
			message := ""
			if errObject, ok := response["error"].(map[string]any); ok {
				message = firstNonEmptyString(errObject["message"], errObject["code"])
			}
			if message == "" {
				message = "Provider responded with an error"
			}
			failure = fmt.Errorf("%s", message)
		default:
			if event["error"] != nil {
				failure = fmt.Errorf("Provider stream returned an error: %s", codexNestedMessage(event["error"], 0))
			}
		}
	}
	if len(results) == 0 {
		if failure != nil {
			return nil, failure
		}
		return nil, fmt.Errorf("Provider returned no image")
	}
	return results, nil
}

// codexImageInputs extrai e normaliza as imagens de entrada de um request de
// edição/combinação. Aceita o campo "image" (string ou lista) e o "images"
// (lista); cada entrada pode ser data URI, base64 cru, URL http(s) ou objeto
// {image_url: ...}. URLs remotas são baixadas para data URI porque o backend
// do Codex não baixa imagens; file_id não é suportado.
func codexImageInputs(ctx context.Context, body map[string]any) ([]string, error) {
	raws := []any{}
	if value := body["image"]; value != nil {
		switch item := value.(type) {
		case []any:
			raws = append(raws, item...)
		default:
			raws = append(raws, item)
		}
	}
	if values, ok := body["images"].([]any); ok {
		raws = append(raws, values...)
	}
	if len(raws) == 0 {
		return nil, nil
	}
	if len(raws) > 16 {
		return nil, fmt.Errorf("too many input images (max 16)")
	}
	images := make([]string, 0, len(raws))
	for _, raw := range raws {
		reference := ""
		switch item := raw.(type) {
		case string:
			reference = strings.TrimSpace(item)
		case map[string]any:
			switch url := item["image_url"].(type) {
			case string:
				reference = strings.TrimSpace(url)
			case map[string]any:
				reference = strings.TrimSpace(ttsString(url["url"]))
			}
			if reference == "" {
				reference = strings.TrimSpace(firstNonEmptyString(item["url"], item["b64_json"]))
			}
			if reference == "" && item["file_id"] != nil {
				return nil, fmt.Errorf("image file_id is not supported; send the image bytes or a URL")
			}
		default:
			return nil, fmt.Errorf("invalid image entry type %T", raw)
		}
		if reference == "" {
			return nil, fmt.Errorf("image entry without data or URL")
		}
		switch {
		case strings.HasPrefix(reference, "data:"):
			images = append(images, reference)
		case strings.HasPrefix(reference, "http://"), strings.HasPrefix(reference, "https://"):
			fetched := codexFetchImageDataURI(ctx, reference)
			if fetched == "" {
				return nil, fmt.Errorf("failed to fetch input image from URL (blocked, private or unreachable)")
			}
			images = append(images, fetched)
		default:
			decoded, err := base64.StdEncoding.DecodeString(reference)
			if err != nil {
				if decoded, err = base64.RawStdEncoding.DecodeString(reference); err != nil {
					return nil, fmt.Errorf("input image is neither a data URI, a URL nor valid base64")
				}
			}
			images = append(images, imageDataURI(decoded, ""))
		}
	}
	return images, nil
}

// SendCodexImages executa /v1/images/generations e /v1/images/edits sobre o
// transporte Responses do Codex: body de chat com a tool image_generation
// forçada (tool_choice), SSE dobrado numa resposta OpenAI Images
// {created, data:[{b64_json}]}. Imagens de entrada (edição/combinação) entram
// como partes input_image no input do usuário, ao lado do prompt.
func (t *TranslatorSend) SendCodexImages(w http.ResponseWriter, r *http.Request, provider, model string, body map[string]any) {
	fail := func(status int, message string) {
		nodeReply(w, status, map[string]any{"success": false, "error": message})
	}
	prompt := ttsString(body["prompt"])
	if prompt == "" {
		fail(400, "Prompt is required")
		return
	}
	images, err := codexImageInputs(r.Context(), body)
	if err != nil {
		fail(400, err.Error())
		return
	}
	connections, err := t.Connections.List(r.Context(), provider, nil)
	if err != nil {
		fail(500, err.Error())
		return
	}
	connection := comboConnectionFor(r.Context(), provider, connections)
	if connection == nil {
		fail(400, "No active connection for provider: "+provider)
		return
	}
	usageSelected(r.Context(), connection)
	chatModel, toolModel := codexImagesChatModel(model)
	tool := map[string]any{"type": "image_generation", "model": toolModel}
	// Parâmetros opcionais da Images API vão DENTRO da tool: a whitelist
	// final codexResponsesFields removeria chaves top-level desconhecidas.
	for _, field := range []string{"size", "quality", "background", "output_format", "output_compression", "moderation", "input_fidelity"} {
		if value, ok := body[field]; ok && value != nil {
			tool[field] = value
		}
	}
	// Entrada multimodal: prompt + imagens de referência (edição/combinação).
	content := []any{map[string]any{"type": "input_text", "text": prompt}}
	for _, image := range images {
		content = append(content, map[string]any{"type": "input_image", "image_url": image, "detail": "auto"})
	}
	targetBody := map[string]any{
		"model":       chatModel,
		"input":       []any{map[string]any{"type": "message", "role": "user", "content": content}},
		"tools":       []any{tool},
		"tool_choice": map[string]any{"type": "image_generation"},
	}
	t.TokenSaver.Apply(r.Context(), r, targetBody, "openai-images", model, provider)
	prepared, resolvedModel, session, err := prepareCodexBody(targetBody, chatModel, connection, r.Header)
	if err != nil {
		fail(400, err.Error())
		return
	}
	codexPrefetchImages(r.Context(), prepared) // imagens já entram como data URI; no-op na prática
	encoded, err := json.Marshal(prepared)
	if err != nil {
		fail(500, err.Error())
		return
	}
	target, headers, err := translatorPlan(provider, resolvedModel, true, connection)
	if err != nil {
		fail(501, err.Error())
		return
	}
	headers["Accept"] = "text/event-stream"
	headers["session_id"] = session
	metadata, _ := connection["providerSpecificData"].(map[string]any)
	accountID := firstNonEmptyString(metadata["workspaceId"], metadata["chatgptAccountId"], metadata["accountId"])
	if accountID != "" {
		headers["ChatGPT-Account-ID"] = accountID
	}
	newRequest := func() (*http.Request, error) {
		request, err := http.NewRequestWithContext(r.Context(), "POST", target, bytes.NewReader(encoded))
		if err != nil {
			return nil, err
		}
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		return request, nil
	}
	client, relay, cleanup, err := connectionHTTP(r.Context(), metadata, t.GetPool, t.Client)
	if err != nil {
		fail(500, err.Error())
		return
	}
	defer cleanup()
	refreshTried := false
	for {
		request, err := newRequest()
		if err != nil {
			fail(500, err.Error())
			return
		}
		if err := rewriteConnectionRelay(request, relay); err != nil {
			fail(500, err.Error())
			return
		}
		response, err := client.Do(request)
		if err != nil {
			fail(500, err.Error())
			return
		}
		if (response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden) && !refreshTried {
			refreshTried = true
			patch, refreshErr := t.refreshConnection(r.Context(), provider, connection)
			if refreshErr != nil {
				response.Body.Close()
				fail(500, refreshErr.Error())
				return
			}
			if patch != nil {
				response.Body.Close()
				if ttsString(connection["apiKey"]) == "" {
					headers["Authorization"] = "Bearer " + ttsString(patch["accessToken"])
				}
				continue
			}
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			details, _ := io.ReadAll(response.Body)
			response.Body.Close()
			nodeReply(w, response.StatusCode, map[string]any{"success": false, "error": fmt.Sprintf("Provider error: %d", response.StatusCode), "details": string(details)})
			return
		}
		if isHTMLContentType(response.Header.Get("Content-Type")) {
			response.Body.Close()
			fail(502, fmt.Sprintf("Provider %s returned HTML instead of a chat response", provider))
			return
		}
		raw, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil {
			fail(502, err.Error())
			return
		}
		results, parseErr := codexImagesResultFromSSE(raw)
		if parseErr != nil {
			var moderationErr *codexImageModerationError
			if errors.As(parseErr, &moderationErr) {
				// 422 com marcador "content-blocked": a mensagem entra no corpo
				// e o imagesCombo reconhece o marcador em comboNoFallbackTexts,
				// interrompendo a cadeia sem repetir a mesma recusa.
				fail(422, parseErr.Error())
				return
			}
			fail(502, parseErr.Error())
			return
		}
		data := make([]any, 0, len(results))
		for _, result := range results {
			data = append(data, map[string]any{"b64_json": result})
		}
		nodeReply(w, http.StatusOK, map[string]any{"created": time.Now().Unix(), "data": data})
		return
	}
}
