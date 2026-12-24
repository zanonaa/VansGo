export default {
  id: "tokenrouter",
  priority: 117,
  alias: "tokenrouter",
  uiAlias: "tokenrouter",
  display: {
    name: "TokenRouter",
    icon: "route",
    color: "#8B5CF6",
    textIcon: "TR",
    website: "https://www.tokenrouter.com",
    notice: {
      apiKeyUrl: "https://www.tokenrouter.com",
    },
  },
  category: "apikey",
  transport: {
    baseUrl: "https://api.tokenrouter.com/v1/chat/completions",
    validateUrl: "https://api.tokenrouter.com/v1/models",
  },
  serviceKinds: ["llm", "embedding", "image"],
  embeddingConfig: {
    baseUrl: "https://api.tokenrouter.com/v1/embeddings",
    authType: "apikey",
    authHeader: "bearer",
  },
  imageConfig: {
    baseUrl: "https://api.tokenrouter.com/v1/images/generations",
  },
  models: [],
  modelsFetcher: { url: "https://api.tokenrouter.com/v1/models", type: "openai" },
  passthroughModels: true,
};
