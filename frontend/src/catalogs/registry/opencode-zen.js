export default {
  id: "opencode-zen",
  priority: 205,
  alias: "ocz",
  aliases: ["opencode-zen"],
  uiAlias: "ocz",
  display: {
    name: "OpenCode Zen",
    icon: "terminal",
    color: "#E87040",
    textIcon: "OZ",
    website: "https://opencode.ai/auth",
    notice: {
      text: "OpenCode Zen pay-as-you-go: API key from https://opencode.ai/auth.",
      apiKeyUrl: "https://opencode.ai/auth",
    },
  },
  category: "apikey",
  transport: {
    baseUrl: "https://opencode.ai/zen/v1/chat/completions",
    // Keyed lane mirrors the free lane: gateway answers SSE, chatCore aggregates.
    forceStream: true,
    headers: {},
    usage: {
      url: "https://opencode.ai/zen/v1/usage",
    },
  },
  // Multi-endpoint: pick the transport matching the client sourceFormat to skip
  // translation. Mirrors opencode-go, pointed at /zen/v1.
  transports: [
    {
      format: "openai",
      baseUrl: "https://opencode.ai/zen/v1/chat/completions",
      auth: { combined: true, header: "Authorization", scheme: "bearer" },
    },
    {
      format: "claude",
      baseUrl: "https://opencode.ai/zen/v1/messages",
      auth: {
        combined: true,
        header: "x-api-key",
        scheme: "raw",
        anthropicVersion: true,
      },
    },
    {
      format: "openai-responses",
      baseUrl: "https://opencode.ai/zen/v1/responses",
      auth: { combined: true, header: "Authorization", scheme: "bearer" },
    },
  ],
  // supportedFormats follow endpoint table in https://opencode.ai/docs/zen/.
  // Paid catalog only: "-free" ids pass through (passthroughModels) and are sent
  // with the official-client fingerprint + the user's key by OpenCodeExecutor.
  models: [],
  passthroughModels: true,
  features: {
    usage: true,
    usageApikey: true,
  },
};
