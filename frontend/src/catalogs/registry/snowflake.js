export default {
  id: "snowflake",
  priority: 50,
  alias: "snowflake",
  display: {
    name: "Snowflake Cortex",
    icon: "ac_unit",
    color: "#29B5E8",
    textIcon: "SF",
    website: "https://www.snowflake.com",
  },
  category: "apikey",
  authType: "apikey",
  transport: {
    baseUrl: "https://{account}.snowflakecomputing.com/api/v2",
    validateUrl: "https://{account}.snowflakecomputing.com/api/v2",
  },
  models: [],
};
