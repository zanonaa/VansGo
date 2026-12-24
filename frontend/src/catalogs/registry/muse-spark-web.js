export default {
  id: "muse-spark-web",
  priority: 150,
  alias: "muse-spark-web",
  aliases: [
    "muse",
  ],
  uiAlias: "muse",
  display: {
    name: "Muse Spark Web (Meta AI)",
    icon: "psychology",
    color: "#0064FF",
    textIcon: "MS",
    website: "https://www.meta.ai",
  },
  category: "apikey",
  authType: "cookie",
  authHint: "Paste your ecto_1_sess= cookie value from meta.ai",
  transport: {
    baseUrl: "https://www.meta.ai/api/graphql",
    format: "muse-spark-web",
    authType: "cookie",
  },
  models: [],
  passthroughModels: true,
};
