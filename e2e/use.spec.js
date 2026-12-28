const { test, expect } = require("./planier");

test("everything can be done with the keyboard", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR" });
  const page = await context.newPage();
  await page.goto(site + "/");
  await page.keyboard.press("Tab");
  await expect(page.locator(".skip")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.locator("main")).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(page.locator(".heading a").first()).toBeFocused();

  // Search, open the table, sort it, scroll it.
  await page.goto(site + "/");
  for (let i = 0; i < 3; i++) await page.keyboard.press("Tab");
  await expect(page.locator("#q")).toBeFocused();
  await page.keyboard.type("alice");
  await page.keyboard.press("Enter");
  await expect(page.locator("main")).toContainText("résultats pour");
  await page.goto(site + "/s/dhcp/dhcp/leases");
  await page.locator("thead a").nth(1).focus();
  await page.keyboard.press("Enter");
  await expect(page.locator("thead th").nth(1)).toHaveAttribute("aria-sort", "ascending");

  // Every stop of the Tab key shows where it is.
  await page.goto(site + "/s/vpn/vpn/sessions");
  for (let i = 0; i < 25; i++) {
    await page.keyboard.press("Tab");
    const visible = await page.evaluate(() => {
      const e = document.activeElement;
      return e === document.body || parseFloat(getComputedStyle(e).outlineWidth) >= 2;
    });
    expect(visible).toBe(true);
  }
  await context.close();
});

test("services fold and unfold in the menu, and stay so", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR" });
  const page = await context.newPage();
  const service = (name) => page.locator(".menu details", { hasText: name });
  await page.goto(site + "/");
  await expect(page.locator(".menu details[open]")).toHaveCount(0);

  // With the keyboard, then with the mouse.
  await service("DHCP-DEMO").locator("summary").focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("Tab");
  await expect(service("DHCP-DEMO").getByRole("link").first()).toBeFocused();
  await service("DHCP-DEMO").getByRole("link", { name: "Baux" }).click();
  await expect(page).toHaveURL(site + "/s/dhcp/dhcp/leases");
  await expect(service("DHCP-DEMO").getByRole("link", { name: "Baux" })).toHaveAttribute("aria-current", "page");
  await service("PVE-DEMO").locator("summary").click();
  await expect(service("PVE-DEMO").getByRole("link").first()).toBeVisible();

  await page.goto(site + "/");
  await expect(page.locator(".menu details[open]")).toHaveCount(2);
  await service("DHCP-DEMO").locator("summary").press("Space");
  await expect(service("DHCP-DEMO").getByRole("link").first()).toBeHidden();
  await page.reload();
  await expect(page.locator(".menu details[open]")).toHaveCount(1);
  await expect(service("PVE-DEMO")).toHaveAttribute("open", "");

  // A page opened from elsewhere unfolds its service, without remembering it.
  await page.goto(site + "/s/vpn/vpn/sessions");
  await expect(service("VPN-DEMO").getByRole("link", { name: "Sessions" })).toBeVisible();
  await page.goto(site + "/");
  await expect(service("VPN-DEMO")).not.toHaveAttribute("open");
  await context.close();
});

test("the overview is customised with the keyboard, without JavaScript", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, javaScriptEnabled: false, locale: "fr-FR" });
  const page = await context.newPage();
  const titles = () => page.locator(".sources h2").allInnerTexts();
  await page.goto(site + "/");
  expect(await titles()).toEqual(["DHCP-DEMO", "VPN-DEMO", "PVE-DEMO"]);

  // Choose the blocks.
  await page.getByRole("link", { name: "Personnaliser" }).press("Enter");
  await page.getByRole("group", { name: "VPN-DEMO" }).getByLabel("Sessions").press("Space");
  await page.getByRole("group", { name: "PVE-DEMO" }).getByLabel("État du service").press("Space");
  await page.getByRole("button", { name: "Enregistrer" }).press("Enter");
  await expect(page.getByRole("status").filter({ hasText: "Vos choix sont enregistrés" })).toBeVisible();

  // Move the table to the first place. The focus follows it, so that the same
  // key can be pressed again, then goes to the only button that still works.
  const up = page.getByRole("button", { name: "Monter – Sessions, VPN-DEMO" });
  await up.focus();
  await page.keyboard.press("Enter");
  await expect(page.locator("#moved")).toContainText("position 2 sur 3");
  await expect(up).toBeFocused();
  await expect(up).toHaveAccessibleDescription(/position 2 sur 3/);
  await page.keyboard.press("Enter");
  await expect(page.locator("#moved")).toContainText("position 1 sur 3");
  await expect(up).toBeDisabled();
  await expect(page.getByRole("button", { name: "Descendre – Sessions, VPN-DEMO" })).toBeFocused();

  await page.getByRole("link", { name: "Revenir à la vue d’ensemble" }).press("Enter");
  expect(await titles()).toEqual(["Sessions VPN-DEMO", "DHCP-DEMO", "VPN-DEMO"]);
  await expect(page.getByRole("region", { name: "Sessions VPN-DEMO" }).first()).toContainText("phone-bob");

  await page.goto(site + "/customize");
  await page.getByRole("button", { name: "Rétablir la vue d’origine" }).press("Enter");
  await page.goto(site + "/");
  expect(await titles()).toEqual(["DHCP-DEMO", "VPN-DEMO", "PVE-DEMO"]);
  await context.close();
});

test("choices of display are kept", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, colorScheme: "light", locale: "fr-FR" });
  const page = await context.newPage();
  await page.goto(site + "/display");
  await page.check("input[value=dark]");
  await page.check("input[value=en]");
  await page.click("main button");
  await page.goto(site + "/");
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await expect(page.locator("h1")).toHaveText("Overview");
  const ground = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  expect(ground).toBe("rgb(14, 27, 34)");
  await context.close();
});

test("the reader is told when the page gets old", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR" });
  const page = await context.newPage();
  await page.clock.install();
  await page.goto(site + "/");
  await expect(page.locator("#stale p")).toBeHidden();
  await page.clock.fastForward("02:05");
  await expect(page.locator("#stale p")).toBeVisible();
  await expect(page.locator("#stale")).toContainText("2 minutes");
  await context.close();
});

test("Planier works without JavaScript", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, javaScriptEnabled: false, locale: "fr-FR" });
  const page = await context.newPage();
  await page.goto(site + "/");
  await page.locator(".menu summary", { hasText: "DHCP-DEMO" }).click();
  await page.locator(".menu").getByRole("link", { name: "Baux" }).click();
  await page.fill("#contains", "printer");
  await page.locator(".filters button").click();
  await expect(page.locator("tbody tr")).toHaveCount(1);
  const [download] = await Promise.all([page.waitForEvent("download"), page.locator(".above a").click()]);
  expect(download.suggestedFilename()).toMatch(/^planier-dhcp-dhcp-leases-.*\.csv$/);
  await context.close();
});

test("nothing is loaded from another site and nothing is blocked", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR" });
  const page = await context.newPage();
  const foreign = [];
  const errors = [];
  page.on("request", (r) => r.url().startsWith(site) || foreign.push(r.url()));
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  for (const path of ["/", "/s/dhcp/dhcp/subnets", "/display", "/help", "/privacy"]) await page.goto(site + path);
  expect(foreign).toEqual([]);
  expect(errors).toEqual([]);
  await context.close();
});

test("signing in leads back to the page asked for", async ({ browser, site }) => {
  test.setTimeout(60_000);
  const page = await browser.newPage({ locale: "fr-FR" });
  await page.goto(site + "/s/vpn/vpn/sessions");
  await expect(page).toHaveURL(/\/login\?next=/);
  await expect(page.locator("input[name=next]")).toHaveValue("/s/vpn/vpn/sessions");
  await page.close();
});
