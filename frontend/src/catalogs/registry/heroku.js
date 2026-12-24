export default {
  id: "heroku",
  priority: 50,
  alias: "heroku",
  display: {
    name: "Heroku AI",
    icon: "cloud_upload",
    color: "#7C3AED",
    textIcon: "HK",
    website: "https://www.heroku.com",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://us.inference.heroku.com/v1/chat/completions",
    validateUrl: "https://us.inference.heroku.com/v1/models",
  },
  models: [],
};
