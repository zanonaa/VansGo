export default {
  id: "tokenharbor",
  priority: 118,
  alias: "tokenharbor",
  uiAlias: "tokenharbor",
  aliases: ["th", "tokenharbor"],
  display: {
    name: "Token Harbor",
    icon: "anchor",
    color: "#10B981",
    textIcon: "TH",
    website: "https://tokenharbor.ai",
    notice: {
      apiKeyUrl: "https://tokenharbor.ai/dashboard",
    },
  },
  category: "apikey",
  transport: {
    baseUrl: "https://tokenharbor.ai/v1/chat/completions",
    validateUrl: "https://tokenharbor.ai/v1/models",
  },
  transports: [
    {
      format: "openai",
      baseUrl: "https://tokenharbor.ai/v1/chat/completions",
      auth: { combined: true, header: "Authorization", scheme: "bearer" },
    },
    {
      format: "claude",
      baseUrl: "https://tokenharbor.ai/v1/messages",
      auth: {
        combined: true,
        header: "x-api-key",
        scheme: "raw",
        anthropicVersion: true,
      },
    },
    {
      format: "openai-responses",
      baseUrl: "https://tokenharbor.ai/v1/responses",
      auth: { combined: true, header: "Authorization", scheme: "bearer" },
    },
  ],
  serviceKinds: ["llm", "image"],
  imageConfig: {
    baseUrl: "https://tokenharbor.ai/v1/images/generations",
  },
  models: [],
  modelsFetcher: { url: "https://tokenharbor.ai/v1/models", type: "openai" },
  passthroughModels: true,
};
