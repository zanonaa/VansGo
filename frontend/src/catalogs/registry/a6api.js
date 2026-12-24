export default {
  id: "a6api",
  priority: 115,
  alias: "a6api",
  uiAlias: "a6",
  display: {
    name: "A6API",
    icon: "bolt",
    color: "#EF4444",
    textIcon: "A6",
    website: "https://a6api.com/?auth=register&aff=Ksbw",
    notice: {
      apiKeyUrl: "https://a6api.com/?auth=register&aff=Ksbw",
    },
  },
  category: "apikey",
  transport: {
    baseUrl: "https://a6api.com/v1/chat/completions",
    validateUrl: "https://a6api.com/v1/models",
    thinkingFormat: "openai",
  },
  serviceKinds: ["llm", "embedding", "image"],
  embeddingConfig: {
    baseUrl: "https://a6api.com/v1/embeddings",
    authType: "apikey",
    authHeader: "bearer",
  },
  imageConfig: {
    baseUrl: "https://a6api.com/v1/images/generations",
  },
  models: [
    // GPT
    // Claude (Top 5)
    // Gemini (Top 5)
    // Grok (Top 5)
    { id: "grok-imagine-image", name: "Grok Imagine Image", kind: "image" },

    // DeepSeek & Kimi & Major Models
    { id: "gpt-image-2", name: "GPT Image 2", kind: "image" },
    { id: "gemini-3.1-flash-image", name: "Gemini 3.1 Flash Image", kind: "image" },
  ],
  modelsFetcher: { url: "https://a6api.com/v1/models", type: "openai" },
  passthroughModels: true,
};
