const { defineConfig } = require("@playwright/test");

module.exports = defineConfig({
  testDir: ".",
  workers: 3,
  retries: 0,
  reporter: [["list"]],
  use: { locale: "fr-FR", timezoneId: "Europe/Paris" },
});
