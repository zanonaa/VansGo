export default {
  id: "iflow",
  hidden: true,
  priority: 110,
  alias: "if",
  display: {
    name: "iFlow AI",
    icon: "water_drop",
    color: "#6366F1",
    website: "https://iflow.cn",
    notice: {
      signupUrl: "https://iflow.cn",
    },
  },
  category: "oauth",
  transport: {
    baseUrl: "https://apis.iflow.cn/v1/chat/completions",
    thinkingFormat: "openai",
    headers: {
      "User-Agent": "iFlow-Cli",
    },
  },
  models: [],
  oauth: {
    clientId: "10009311001",
    clientSecret: "4Z3YjXycVsQvyGF1etiNlIBB4RsqSDtW",
    authorizeUrl: "https://iflow.cn/oauth",
    tokenUrl: "https://iflow.cn/oauth/token",
    userInfoUrl: "https://iflow.cn/api/oauth/getUserInfo",
    extraParams: {
      loginMethod: "phone",
      type: "phone",
    },
    refreshLeadMs: 86400000,
  },
};
