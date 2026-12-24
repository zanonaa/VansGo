export default {
  id: "publicai",
  priority: 50,
  alias: "publicai",
  display: {
    name: "PublicAI",
    icon: "public",
    color: "#059669",
    textIcon: "PA",
    website: "https://publicai.co",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://api.publicai.co/v1/chat/completions",
    validateUrl: "https://api.publicai.co/v1/models",
  },
  models: [],
};
