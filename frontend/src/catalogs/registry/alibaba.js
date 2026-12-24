export default {
  id: "alibaba",
  priority: 50,
  alias: "ali",
  display: {
    name: "Alibaba DashScope",
    icon: "cloud_queue",
    color: "#FF6600",
    textIcon: "AL",
    website: "https://dashscope-intl.aliyuncs.com",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/chat/completions",
    validateUrl: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1/models",
  },
  models: [],
};
