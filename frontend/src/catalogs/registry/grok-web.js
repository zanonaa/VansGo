export default {
  id: "grok-web",
  priority: 150,
  alias: "grok-web",
  aliases: [
    "gw",
  ],
  uiAlias: "gw",
  display: {
    name: "Grok Web (Subscription)",
    icon: "auto_awesome",
    color: "#1DA1F2",
    textIcon: "GW",
    website: "https://grok.com",
  },
  category: "apikey",
  authType: "cookie",
  authHint: "Paste your sso= cookie value from grok.com",
  transport: {
    baseUrl: "https://grok.com/rest/app-chat/conversations/new",
    format: "grok-web",
    authType: "cookie",
  },
  models: [],
  passthroughModels: true,
};
