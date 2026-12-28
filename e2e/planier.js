// Starts one demonstration for each test worker, and signs in.
const { test: base, expect } = require("@playwright/test");
const { spawn } = require("node:child_process");
const path = require("node:path");

const binary = process.env.PLANIER || path.join(__dirname, "..", "planier");

const password = "planier-demo";

// The demonstration shows the code of each of its accounts. A code works once,
// so that the next one has to be waited for: fresh() does it.
const code = async (page, name) =>
  (await page.locator(".panel p", { hasText: name }).first().innerText()).match(/\b\d{6}\b/)[0];

async function fresh(page, name, used) {
  let now = await code(page, name);
  while (now === used) {
    await new Promise((r) => setTimeout(r, 1000));
    await page.reload();
    now = await code(page, name);
  }
  return now;
}

async function signIn(page, url, name = "demo") {
  await page.goto(url + "/login");
  const now = await code(page, name);
  await page.fill("#name", name);
  await page.fill("#password", password);
  await page.fill("#code", now);
  await page.click("main button");
  await expect(page).toHaveURL(url + "/");
  return now;
}

async function start(port) {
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
  return { url, stop: () => child.kill() };
}

const test = base.extend({
  site: [
    async ({}, use, info) => {
      const demo = await start(8100 + info.workerIndex);
      await use(demo.url);
      demo.stop();
    },
    { scope: "worker" },
  ],
  // A code works once, so that each worker signs in once and shares it. Tests
  // that change accounts start their own demonstration instead.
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

module.exports = { test, expect, signIn, start, fresh, password };
