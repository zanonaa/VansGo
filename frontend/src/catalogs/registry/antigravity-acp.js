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
  // Live catalog comes from the agy itself (session/new) via
  // /api/providers/{id}/models — same mechanism as cursor/zed.
  passthroughModels: true,
  features: {
    // Quota tracker: served by the agy's own `/usage` (ACP slash command, no
    // model turn consumed) — same family windows (Gemini / Claude & GPT,
    // 5h + weekly) the direct provider reads from retrieveUserQuotaSummary.
    usage: true,
  },
  // Static snapshot (Google AI Pro, agy 1.6.4) — fallback when the live
  // catalog is unavailable. ids are the ACP modelIds; "name" is the agy's
  // own displayName.
  models: [
    // auto/<family>: the gateway resolves to the best level the signed-in
    // account offers (high → medium → low). Listed first on purpose.
    { id: "auto/sonnet", name: "Claude Sonnet (auto)" },
    { id: "auto/opus", name: "Claude Opus (auto)" },
    { id: "auto/neon", name: "Gemini Neon (auto)" },
    { id: "auto/hydrogen", name: "Gemini Hydrogen (auto)" },
    { id: "auto/carbon", name: "Gemini Carbon (auto)" },
    { id: "auto/helium", name: "Gemini Helium (auto)" },
    { id: "gemini-4-neon-high", name: "Gemini Neon (High)" },
    { id: "gemini-4-neon-xhigh", name: "Gemini Neon (XHigh)" },
    { id: "gemini-4-neon-medium", name: "Gemini Neon (Medium)" },
    { id: "gemini-4-neon-low", name: "Gemini Neon (Low)" },
    { id: "gemini-4-carbon-high", name: "Gemini Carbon (High)" },
    { id: "gemini-4-carbon-medium", name: "Gemini Carbon (Medium)" },
    { id: "gemini-4-carbon-low", name: "Gemini Carbon (Low)" },
    { id: "gemini-helium-high", name: "Gemini Helium (High)" },
    { id: "gemini-helium-xhigh", name: "Gemini Helium (XHigh)" },
    { id: "gemini-helium-medium", name: "Gemini Helium (Medium)" },
    { id: "gemini-helium-low", name: "Gemini Helium (Low)" },
    { id: "gemini-4-hydrogen-high", name: "Gemini Hydrogen (High)" },
    { id: "gemini-4-hydrogen-xhigh", name: "Gemini Hydrogen (XHigh)" },
    { id: "gemini-4-hydrogen-medium", name: "Gemini Hydrogen (Medium)" },
    { id: "gemini-4-hydrogen-low", name: "Gemini Hydrogen (Low)" },
    { id: "gemini-pro-orchestrator-neon", name: "Orchestrator (Neon)" },
    { id: "gemini-pro-orchestrator", name: "Orchestrator (Carbon)" },
    { id: "claude-opus-5-5-high", name: "Claude Opus 5.5 (High)" },
    { id: "claude-opus-5-5-medium", name: "Claude Opus 5.5 (Medium)" },
    { id: "claude-opus-5-5-low", name: "Claude Opus 5.5 (Low)" },
    { id: "claude-sonnet-5-5-high", name: "Claude Sonnet 5.5 (High)" },
    { id: "claude-sonnet-5-5-medium", name: "Claude Sonnet 5.5 (Medium)" },
    { id: "claude-sonnet-5-5-low", name: "Claude Sonnet 5.5 (Low)" },
  ],
};
