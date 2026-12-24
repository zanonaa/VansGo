export default {
  id: "bytez",
  priority: 50,
  alias: "bytez",
  display: {
    name: "Bytez",
    icon: "api",
    color: "#6366F1",
    textIcon: "BZ",
    website: "https://bytez.com",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://api.bytez.com/models/v2/openai/v1/chat/completions",
    validateUrl: "https://api.bytez.com/models/v2/openai/v1/models",
  },
  models: [],
  hasFree: true,
  freeNote: "$1 free credits, refreshes every 4 weeks",
};
