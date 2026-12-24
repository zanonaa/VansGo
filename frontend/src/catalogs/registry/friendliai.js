export default {
  id: "friendliai",
  priority: 50,
  alias: "friendli",
  display: {
    name: "FriendliAI",
    icon: "handshake",
    color: "#EC4899",
    textIcon: "FR",
    website: "https://friendli.ai",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://api.friendli.ai/serverless/v1/chat/completions",
    validateUrl: "https://api.friendli.ai/serverless/v1/models",
  },
  models: [],
  hasFree: true,
  freeNote: "Free tier for serverless inference — no credit card required",
};
