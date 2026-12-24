export default {
  id: "zenmux",
  priority: 116,
  alias: "zenmux",
  uiAlias: "zenmux",
  display: {
    name: "ZenMux",
    icon: "layers",
    color: "#6366F1",
    textIcon: "ZM",
    website: "https://zenmux.ai",
    notice: {
      apiKeyUrl: "https://zenmux.ai",
    },
  },
  category: "apikey",
  transport: {
    baseUrl: "https://zenmux.ai/v1/chat/completions",
    validateUrl: "https://zenmux.ai/v1/models",
  },
  serviceKinds: ["llm", "embedding", "image"],
  embeddingConfig: {
    baseUrl: "https://zenmux.ai/v1/embeddings",
    authType: "apikey",
    authHeader: "bearer",
  },
  imageConfig: {
    baseUrl: "https://zenmux.ai/v1/images/generations",
  },
  models: [],
  modelsFetcher: { url: "https://zenmux.ai/v1/models", type: "openai" },
  passthroughModels: true,
};
