export default {
  id: "databricks",
  priority: 50,
  alias: "databricks",
  display: {
    name: "Databricks",
    icon: "table_chart",
    color: "#F97316",
    textIcon: "DB",
    website: "https://www.databricks.com",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://adb-0000000000000000.0.azuredatabricks.net/serving-endpoints",
    validateUrl: "https://adb-0000000000000000.0.azuredatabricks.net/serving-endpoints",
  },
  models: [],
};
