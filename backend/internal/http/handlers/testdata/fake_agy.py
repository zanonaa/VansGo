#!/usr/bin/env python3
"""Fake `agy acp` para testes: fala JSON-RPC pelo stdin/stdout como o agy real.

Comportamento controlado pela env FAKE_ACP_MODE:
  - "ok" (padrão): initialize, session/new com catálogo, set_model, prompt com
    chunks + usage, session/close. Registra cada método em FAKE_ACP_LOG.
  - "auth": session/new devolve -32000 (Authentication required).
  - "permission": durante o prompt pede permissão (session/request_permission)
    antes de emitir os chunks; registra a resposta do cliente no log.
"""
import json, os, sys, threading, time

MODE = os.environ.get("FAKE_ACP_MODE", "ok")
LOG = os.environ.get("FAKE_ACP_LOG", "")
state = {"prompt_started": False}


def log(entry):
    if LOG:
        with open(LOG, "a") as handle:
            handle.write(json.dumps(entry) + "\n")


TOKEN_FILE = os.environ.get("FAKE_ACP_TOKEN_FILE", "")


def has_token():
    return bool(TOKEN_FILE) and os.path.exists(TOKEN_FILE)


def write_token(gemini_dir, email):
    # Espelha o agy: <gemini-dir>/antigravity-cli/antigravity-oauth-token-unified.
    if gemini_dir:
        target = os.path.join(gemini_dir, "antigravity-cli", "antigravity-oauth-token-unified")
    else:
        target = TOKEN_FILE
    os.makedirs(os.path.dirname(target), exist_ok=True)
    with open(target, "w") as handle:
        json.dump({"token": {"access_token": "fake"}, "auth_method": "consumer", "unified": True, "id_token_email": email}, handle)
    session_file = target + "-session"
    if not os.path.exists(session_file):
        open(session_file, "w").close()


def send(payload):
    sys.stdout.write(json.dumps(payload) + "\n")
    sys.stdout.flush()


def notify(method, params):
    send({"jsonrpc": "2.0", "method": method, "params": params})


def emit_turn(session_id):
    if MODE == "permission":
        # Pede permissão como o agy faz; o cliente deve negar.
        send({"jsonrpc": "2.0", "id": 9001, "method": "session/request_permission", "params": {
            "sessionId": session_id,
            "toolCall": {"toolCallId": "tc1", "title": "Run shell", "kind": "execute"},
            "options": [
                {"optionId": "allow", "name": "Allow", "kind": "allow_once"},
                {"optionId": "reject", "name": "Reject", "kind": "reject_once"},
            ],
        }})
    if os.environ.get("FAKE_ACP_TOOLS") == "1":
        # Modo decisor de tool call: responde o turno com um bloco
        # ```tool_call``` (contrato do protocolo do gateway) em chunks que
        # espelham o stream do agy real — o fence pode fechar só no fim.
        for text in ["Consulta recebida.\n\n", "```tool_call\n{\"name\": \"lookup\", \"arguments\": {\"q\": \"x\"}}\n", "```"]:
            notify("session/update", {"sessionId": session_id, "update": {
                "sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": text}}})
            time.sleep(0.02)
        notify("session/update", {"sessionId": session_id, "update": {
            "sessionUpdate": "usage_update", "used": 11535, "size": 1048576}})
        return
    if os.environ.get("FAKE_ACP_FENCE") == "1":
        # Fence comum (não é tool call): o conteúdo retido pelo streamGuard
        # precisa voltar como texto no fim do turno, intacto.
        for text in ["Exemplo:\n\n", "```json\n{\"exemplo\": true}\n", "```"]:
            notify("session/update", {"sessionId": session_id, "update": {
                "sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": text}}})
            time.sleep(0.02)
        notify("session/update", {"sessionId": session_id, "update": {
            "sessionUpdate": "usage_update", "used": 11535, "size": 1048576}})
        return
    for text in ["Olá", ", ", "mundo!"]:
        notify("session/update", {"sessionId": session_id, "update": {
            "sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": text}}})
        time.sleep(0.02)
    notify("session/update", {"sessionId": session_id, "update": {
        "sessionUpdate": "usage_update", "used": 11535, "size": 1048576}})


def handle(msg):
    method = msg.get("method")
    rid = msg.get("id")
    params = msg.get("params", {})
    log({"method": method, "id": rid, "params": params})
    if method == "initialize":
        send({"jsonrpc": "2.0", "id": rid, "result": {
            "protocolVersion": 1,
            "agentCapabilities": {"loadSession": True, "sessionCapabilities": {"close": {}}},
            "agentInfo": {"name": "Fake Antigravity ACP Server", "version": "0.0.1"},
            "authMethods": [{"id": "oauth-personal", "name": "Continue with Google"}]}})
    elif method == "session/new":
        if MODE == "auth" and not has_token():
            send({"jsonrpc": "2.0", "id": rid, "error": {"code": -32000, "message": "Authentication required"}})
            return
        send({"jsonrpc": "2.0", "id": rid, "result": {
            "sessionId": "fake-session-1",
            "models": {"availableModels": [
                {"modelId": "gemini-helium-low", "name": "Gemini Helium (Low)"},
                {"modelId": "claude-sonnet-5-5-high", "name": "Claude Sonnet 5.5 (High)"},
            ], "currentModelId": "gemini-helium-low"},
            "modes": {"availableModes": [{"id": "default", "name": "Default"}], "currentModeId": "default"},
            "_meta": {"antigravity": {"tier": {"name": "Google AI Pro", "id": "g1-pro-tier"}}}}})
    elif method == "session/set_model":
        if params.get("modelId") == "unknown-model":
            send({"jsonrpc": "2.0", "id": rid, "error": {"code": -32602, "message": "Unknown model ID: unknown-model"}})
            return
        send({"jsonrpc": "2.0", "id": rid, "result": {}})
    elif method == "session/set_mode":
        send({"jsonrpc": "2.0", "id": rid, "result": {}})
    elif method == "session/prompt":
        state["prompt_started"] = True
        blocks = params.get("prompt", [])
        text = blocks[0].get("text", "") if blocks else ""
        if text == "/usage":
            # Mesmo contrato do agy: slash command que não consome turno de
            # modelo e responde as janelas por família em markdown.
            for chunk in [
                "### Session\n- Context: 0 / 1048576 tokens (0%)\n- Total tokens: 0\n\n### Quota\n",
                "- **Gemini Models**\n  - Weekly Limit Remaining: 93% (resets 2026-12-24 20:33 -03)\n",
                "  - Five Hour Limit Remaining: 98% (resets 2026-12-24 18:52 -03)\n",
                "- **Claude and GPT models**\n  - Weekly Limit Remaining: 99% (resets 2026-12-31 14:31 -03)\n",
                "  - Five Hour Limit Remaining: 99% (resets 2026-12-24 19:31 -03)\n",
            ]:
                notify("session/update", {"sessionId": params["sessionId"], "update": {
                    "sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": chunk}}})
            send({"jsonrpc": "2.0", "id": rid, "result": {"stopReason": "end_turn", "usage": {}}})
            return
        emit_turn(params["sessionId"])
        send({"jsonrpc": "2.0", "id": rid, "result": {"stopReason": "end_turn", "usage": {
            "inputTokens": 11509, "outputTokens": 26, "cachedReadTokens": 0,
            "cachedWriteTokens": 0, "thoughtTokens": 24, "totalTokens": 11535}}})
    elif method == "session/cancel":
        # Notificação sem id: registra pra o teste verificar o cancelamento.
        log({"method": method, "id": None, "params": params})
    elif method == "session/close":
        send({"jsonrpc": "2.0", "id": rid, "result": {}})
    elif rid is not None:
        # Resposta do cliente a um request do servidor (ex.: permissão).
        log({"client_response": msg})
    elif method is None and rid is not None:
        log({"client_response": msg})


def main():
    # `agy acp --login`: imprime a URL do Google, lê o código do stdin e
    # grava o token quando o código é o esperado (mesmo contrato do agy real).
    if "--login" in sys.argv:
        print("Open this link in a browser to log in with Google:")
        print()
        print("  https://accounts.google.com/o/oauth2/auth?code_challenge=FAKE&client_id=fake")
        print()
        print("Then paste the authorization code, or the full URL of the page you land on, and press Enter:")
        sys.stdout.flush()
        for line in sys.stdin:
            code = line.strip()
            if not code:
                print("login cancelled: no authorization code was entered")
                return
            if code.startswith("http"):
                code = code.split("code=", 1)[-1].split("&", 1)[0]
            if code == "valid-code":
                gemini_dir = sys.argv[sys.argv.index("--gemini-dir") + 1] if "--gemini-dir" in sys.argv else None
                write_token(gemini_dir, "fake-user@gmail.com")
                print("Logged in as fake-user@gmail.com")
                return
            print("couldn't log in: token exchange failed: oauth2: \"invalid_grant\" \"Malformed auth code.\"")
            return
        return
    for line in sys.stdin:
        line = line.strip()
        if not line:
            continue
        try:
            msg = json.loads(line)
        except Exception:
            continue
        if "method" in msg:
            threading.Thread(target=handle, args=(msg,), daemon=True).start()
        else:
            log({"client_response": msg})


if __name__ == "__main__":
    main()
