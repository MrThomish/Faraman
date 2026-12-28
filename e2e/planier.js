// Starts one demonstration for each test worker, and signs in.
const { test: base, expect } = require("@playwright/test");
const { spawn } = require("node:child_process");
const path = require("node:path");

const binary = process.env.PLANIER || path.join(__dirname, "..", "planier");

async function signIn(page, url) {
  await page.goto(url + "/login");
  const text = await page.locator(".panel p").innerText();
  await page.fill("#name", "demo");
  await page.fill("#password", "planier-demo");
  await page.fill("#code", text.match(/\b\d{6}\b/)[0]);
  await page.click("main button");
  await expect(page).toHaveURL(url + "/");
}

const test = base.extend({
  site: [
    async ({}, use, info) => {
      const port = 8100 + info.workerIndex;
      const child = spawn(binary, ["demo", "-port", String(port)], { stdio: "ignore" });
      const url = `http://localhost:${port}`;
      for (let i = 0; ; i++) {
        try {
          if ((await fetch(url + "/healthz")).ok) break;
        } catch (e) {
          if (i === 50) throw e;
        }
        await new Promise((r) => setTimeout(r, 100));
      }
      await use(url);
      child.kill();
    },
    { scope: "worker" },
  ],
  // A code works once, so that each worker signs in once and shares it.
  session: [
    async ({ browser, site }, use) => {
      const page = await browser.newPage({ locale: "fr-FR" });
      await signIn(page, site);
      const state = await page.context().storageState();
      await page.close();
      await use(state);
    },
    { scope: "worker" },
  ],
});

module.exports = { test, expect, signIn };
