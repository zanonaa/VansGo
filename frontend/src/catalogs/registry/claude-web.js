export default {
  id: "claude-web",
  priority: 150,
  alias: "claude-web",
  aliases: [
    "cw",
  ],
  uiAlias: "cw",
  display: {
    name: "Claude Web (Subscription)",
    icon: "smart_toy",
    color: "#D97757",
    textIcon: "CW",
    website: "https://claude.ai",
  },
  category: "apikey",
  authType: "cookie",
  authHint: "Paste your sessionKey cookie value from claude.ai (sk-ant-sid01-...)",
  transport: {
    baseUrl: "https://claude.ai/api/organizations",
    format: "claude-web",
    authType: "cookie",
  },
  models: [],
  passthroughModels: true,
};
