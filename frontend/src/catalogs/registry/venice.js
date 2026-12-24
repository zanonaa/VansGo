export default {
  id: "venice",
  priority: 115,
  alias: "venice",
  aliases: [
    "vn",
  ],
  uiAlias: "venice",
  display: {
    name: "Venice AI",
    icon: "shield",
    color: "#DC2626",
    textIcon: "VE",
    website: "https://venice.ai",
    notice: {
      text: "OpenAI-compatible. Private inference + uncensored models (Venice Uncensored, GLM, Qwen, DeepSeek, Llama).",
      apiKeyUrl: "https://venice.ai/settings/api",
    },
  },
  category: "apikey",
  transport: {
    baseUrl: "https://api.venice.ai/api/v1/chat/completions",
    validateUrl: "https://api.venice.ai/api/v1/models",
    thinkingFormat: "openai",
  },
  // Curated seed; the full live catalogue (90+ text models) is fetched via
  // modelsFetcher and any other id is accepted via passthroughModels.
  models: [
    { id: "text-embedding-3-large", name: "Text Embedding 3 Large", kind: "embedding" },
    { id: "text-embedding-bge-m3", name: "BGE-M3 Embedding", kind: "embedding" },
    { id: "text-embedding-qwen3-8b", name: "Qwen3 8B Embedding", kind: "embedding" },
    { id: "venice-sd35", name: "Venice SD3.5", params: ["n", "size"], kind: "image" },
    { id: "flux-2-pro", name: "FLUX.2 Pro", params: ["n", "size"], kind: "image" },
    { id: "gpt-image-2", name: "GPT Image 2 (via Venice)", params: ["n", "size", "quality"], kind: "image" },
  ],
  serviceKinds: ["llm", "embedding", "image"],
  embeddingConfig: {
    baseUrl: "https://api.venice.ai/api/v1/embeddings",
    authType: "apikey",
    authHeader: "bearer",
  },
  imageConfig: {
    baseUrl: "https://api.venice.ai/api/v1/images/generations",
  },
  modelsFetcher: { url: "https://api.venice.ai/api/v1/models", type: "openai" },
  passthroughModels: true,
};
