// The life of an account, in a demonstration of its own: these tests change
// accounts, and confirming gives the session a new token.
const { test: base, expect } = require("@playwright/test");
const { AxeBuilder } = require("@axe-core/playwright");
const { signIn, start, fresh, password } = require("./faraman");

const test = base.extend({
  site: async ({}, use, info) => {
    const demo = await start(8200 + info.workerIndex);
    await use(demo.url);
    demo.stop();
  },
});

test.describe.configure({ mode: "parallel" });
test.use({ actionTimeout: 10_000 });

const rules = async (page) => expect((await new AxeBuilder({ page }).analyze()).violations.map((v) => v.id)).toEqual([]);

// Gives the password and the next code again, as a change asks.
async function confirm(page, name, used) {
  const now = await fresh(page, name, used);
  await page.fill("#current-password", password);
  await page.fill("#current-code", now);
}

for (const javaScriptEnabled of [true, false]) {
  test(`an administrator creates, limits and removes an account, JavaScript ${javaScriptEnabled ? "on" : "off"}`, async ({ browser, site }) => {
    test.setTimeout(120_000);
    const passes = javaScriptEnabled ? rules : async () => {}; // the checker is a script
    const context = await browser.newContext({ locale: "fr-FR", javaScriptEnabled });
    const page = await context.newPage();
    const used = await signIn(page, site);

    // A refused form says why and keeps what was typed. A group comes first.
    await page.goto(site + "/admin/new-group");
    await confirm(page, "demo", used);
    await page.fill("#name", "Réseau");
    await page.getByLabel("DHCP-DEMO").check();
    await page.click("main button");
    await expect(page.locator(".saved")).toContainText("enregistrées");
    await expect(page.locator("tbody")).toContainText("Réseau");

    // The confirmation holds for the next changes.
    await page.goto(site + "/admin/users");
    await page.getByRole("link", { name: "Créer un compte" }).click();
    await page.fill("#name", "Claire Martin");
    await page.click("main button");
    await expect(page.getByRole("alert")).toBeVisible();
    await expect(page).toHaveTitle(/^Erreur/);
    await expect(page.locator("#name")).toHaveValue("claire martin");
    await passes(page);
    await page.fill("#name", "claire");
    await page.fill("#email", "claire@example.org");
    await page.getByLabel("Réseau").check();
    await page.click("main button");
    const link = await page.locator("input[readonly]").inputValue();
    await passes(page);

    // The person chooses a password and a second factor, in their browser.
    const theirs = await browser.newContext({ locale: "fr-FR", javaScriptEnabled });
    const other = await theirs.newPage();
    await other.goto(link);
    await expect(other.getByRole("img", { name: /QR/ })).toBeVisible();
    await passes(other);
    const code = async () => (await other.locator(".panel").innerText()).match(/\b\d{6}\b/)[0];
    await other.fill("#new-password", "claire1234");
    await other.fill("#again", "claire1234");
    await other.fill("#code", await code());
    await other.click("main button");
    await expect(other.getByRole("alert")).toContainText("trop court");
    await other.fill("#new-password", "Tr0uble in Paris");
    await other.fill("#again", "Tr0uble in Paris");
    await other.fill("#code", await code());
    await other.click("main button");
    await expect(other).toHaveURL(/\/login/);
    await expect(other.locator(".saved")).toContainText("prêt");
    await other.goto(link);
    await expect(other.locator("h1")).toContainText("Lien non valable");
    await passes(other);

    // Someone else, whose code can be read here, is blocked while signed in.
    const guest = await (await browser.newContext({ locale: "fr-FR", javaScriptEnabled })).newPage();
    await signIn(guest, site, "guest");
    await expect(guest.locator("main")).toContainText("VPN-DEMO");
    await expect(guest.locator("body")).not.toContainText("DHCP-DEMO");
    await expect(guest.locator("body")).not.toContainText("Administration");
    await page.goto(site + "/admin/sessions");
    await expect(page.locator("tbody tr")).toHaveCount(2);
    await page.locator("tbody tr", { hasText: "guest" }).getByRole("link").click();
    await expect(page.locator("h1")).toContainText("guest");
    await passes(page);
    await page.click("main button");
    await guest.goto(site + "/account");
    await expect(guest).toHaveURL(/\/login/);
    await page.goto(site + "/admin/users/guest/block");
    await page.click("main button");
    await expect(page.locator("main")).toContainText("Bloqué");

    await page.goto(site + "/admin/users/claire/delete");
    await page.click("main button");
    await expect(page.locator("tbody")).not.toContainText("claire");
    await context.close();
  });
}

test("the longest names fit a narrow screen and very large text", async ({ browser, site }) => {
  test.setTimeout(90_000);
  const context = await browser.newContext({ locale: "fr-FR", viewport: { width: 320, height: 640 } });
  const page = await context.newPage();
  const used = await signIn(page, site);
  const group = "Administrateurs_des_machines_de_Provence";
  const person = "jean-christophe.vandenbroucke-ma";
  await page.goto(site + "/admin/new-group");
  await confirm(page, "demo", used);
  await page.fill("#name", group);
  await page.getByLabel("DHCP-DEMO").check();
  await page.click("main button");
  await page.goto(site + "/admin/new-user");
  await page.fill("#name", person);
  await page.fill("#email", person + "@messagerie.example.org");
  await page.getByLabel(group).check();
  await page.click("main button");
  await expect(page.locator("input[readonly]")).toBeVisible();
  const groups = await page.goto(site + "/admin/groups").then(() => page.locator("tbody a").evaluateAll((all) => all.map((a) => a.getAttribute("href"))));
  await page.goto(site + "/display");
  await page.check("input[name=size][value=larger]");
  await page.click("main button");
  for (const path of ["/admin/users", `/admin/users/${person}`, `/admin/users/${person}/edit`, `/admin/users/${person}/delete`, ...groups, ...groups.map((g) => g + "/delete")]) {
    await page.goto(site + path);
    const excess = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(excess, path).toBeLessThanOrEqual(0);
  }
  await context.close();
});

test("someone who forgot their password chooses another one", async ({ browser, site }) => {
  test.setTimeout(90_000);
  const page = await (await browser.newContext({ locale: "fr-FR" })).newPage();
  await page.goto(site + "/login");
  await page.getByRole("link", { name: /perdu/ }).click();
  await rules(page);
  await page.fill("#name", "guest");
  await page.getByLabel("Mon mot de passe").check();
  await page.click("main button");
  await expect(page.locator(".saved")).toContainText("un message est en route");
  await rules(page);
  // The demonstration shows the message instead of sending it.
  await page.locator(".message a", { hasText: "/access" }).first().click();
  await rules(page);
  await page.fill("#new-password", "Tr0uble in Paris");
  await page.fill("#again", "Tr0uble in Paris");
  await page.fill("#code", (await page.locator(".panel").innerText()).match(/\b\d{6}\b/)[0]);
  await page.click("main button");
  await expect(page.locator(".saved")).toContainText("prêt");
  await page.goto(site + "/forgot");
  await expect(page.locator(".panel").last()).toContainText("votre mot de passe a été changé");
});
