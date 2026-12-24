// Antigravity via ACP (Agent Client Protocol) — the official `agy acp` CLI.
//
// Unlike every other provider here, nothing talks HTTP to an upstream: the
// gateway spawns `agy acp` (bundled in the VansGo image) per request and runs
// one ACP turn (session/new → set_model → prompt). Google's own client owns
// the token refresh and the usage policy, which is what makes this the
// sanctioned path (the direct Cloud Code Assist provider is deprecated).
//
// Login is also different: the dashboard starts `agy acp --login`, shows the
// Google URL the CLI prints and relays the pasted authorization code back to
// its stdin (AntigravityACPAuthModal). The credential lives on the host's
// DATA_DIR, never in the VansGo DB.
export default {
  id: "antigravity-acp",
  priority: 5,
  alias: "agp",
  uiAlias: "agp",
  display: {
    name: "Antigravity",
    icon: "rocket_launch",
    color: "#F59E0B",
    website: "https://antigravity.google",
    notice: {
      signupUrl: "https://antigravity.google",
    },
  },
  category: "acp",
  authType: "acp",
  authModes: ["acp"],
  hasOAuth: true,
  // The dashboard renders a dedicated modal instead of OAuthModal.
  authModal: "antigravity-acp",
  serviceKinds: ["llm"],
  // Nenhum modelo escrito aqui. A lista do provider é a que ele entrega
  // (agy session/new via /api/providers/{id}/models) e a que o usuário
  // importou em "Import models" (kv customModels). Snapshot manual envelhece
  // e ninguém sabe de onde veio — mesmo desenho do zed.
  passthroughModels: true,
  features: {
    // Quota tracker: served by the agy's own `/usage` (ACP slash command, no
    // model turn consumed) — same family windows (Gemini / Claude & GPT,
    // 5h + weekly) the direct provider reads from retrieveUserQuotaSummary.
    usage: true,
  },
  models: [],
};
