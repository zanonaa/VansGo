export default {
  id: "ai21",
  priority: 50,
  alias: "ai21",
  display: {
    name: "AI21 Labs",
    icon: "psychology_alt",
    color: "#0284C7",
    textIcon: "AI21",
    website: "https://www.ai21.com",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://api.ai21.com/studio/v1/chat/completions",
    validateUrl: "https://api.ai21.com/studio/v1/models",
  },
  models: [],
  hasFree: true,
  freeNote: "$10 trial credits on signup (valid 3 months), no credit card required",
};
