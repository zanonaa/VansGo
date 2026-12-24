export default {
  id: "deepinfra",
  priority: 50,
  alias: "deepinfra",
  display: {
    name: "DeepInfra",
    icon: "hub",
    color: "#2563EB",
    textIcon: "DI",
    website: "https://deepinfra.com",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://api.deepinfra.com/v1/openai/chat/completions",
    validateUrl: "https://api.deepinfra.com/v1/openai/models",
  },
  models: [],
  hasFree: true,
  freeNote: "Free signup credits for API testing and model exploration",
};
