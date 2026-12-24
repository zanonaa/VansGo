export default {
  id: "nscale",
  priority: 50,
  alias: "nscale",
  display: {
    name: "nScale",
    icon: "token",
    color: "#0891B2",
    textIcon: "NS",
    website: "https://nscale.com",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://inference.api.nscale.com/v1/chat/completions",
    validateUrl: "https://inference.api.nscale.com/v1/models",
  },
  models: [],
  hasFree: true,
  freeNote: "$5 free credits on signup for inference testing",
};
