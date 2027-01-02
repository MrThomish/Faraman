const { test, expect } = require("./faraman");

test("everything can be done with the keyboard", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR" });
  const page = await context.newPage();
  await page.goto(site + "/");
  await page.keyboard.press("Tab");
  await expect(page.locator(".skip")).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.locator("main")).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(page.locator(".heading .add summary")).toBeFocused();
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

test("a service and its machine lead to each other", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, javaScriptEnabled: false, locale: "fr-FR" });
  const page = await context.newPage();
  const menu = page.locator(".menu");
  await page.goto(site + "/s/vpn/vpn/sessions");
  await page.getByRole("link", { name: "Voir sa machine" }).press("Enter");
  await expect(page.locator("h1")).toHaveText("Machine VPN-DEMO");
  await expect(menu.getByRole("link", { name: "Machines", exact: true })).toHaveAttribute("aria-current", "true");
  await page.getByRole("link", { name: "Toutes les machines" }).press("Enter");
  await expect(page).toHaveTitle(/^Machines – /);
  await expect(menu.getByRole("link", { name: "Machines", exact: true })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("rowheader")).toHaveCount(4);
  await page.getByRole("rowheader", { name: /^NTP-DEMO/ }).getByRole("link").press("Enter");
  await page.getByRole("link", { name: "Heure (chrony)" }).press("Enter");
  await expect(page.locator("h1")).toHaveText("Horloge NTP-DEMO");
  await context.close();
});

test("a search leads to a device, and the device to its tables", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, javaScriptEnabled: false, locale: "fr-FR" });
  const page = await context.newPage();
  const known = (name) => page.locator("section.source", { has: page.getByRole("heading", { name }) });
  await page.goto(site + "/search?q=laptop-alice");
  await page.getByRole("rowheader").getByRole("link", { name: "198.18.10.100" }).press("Enter");
  await expect(page).toHaveTitle("laptop-alice – Appareil – Faraman");
  await expect(known("Baux DHCP-DEMO")).toContainText("Actif");
  // What only has the same name is under a title that says so.
  await expect(page.getByRole("heading", { level: 2 })).toHaveText(["Baux DHCP-DEMO", "Clients NTP NTP-DEMO", "Sous le même nom, sans certitude"]);
  await expect(page.getByRole("heading", { level: 3 })).toHaveText(["Sessions VPN-DEMO"]);
  await page.getByRole("link", { name: "Actualiser" }).press("Enter");
  await expect(page.locator("h1")).toHaveText("laptop-alice Appareil");
  await page.getByRole("link", { name: "Baux", exact: true }).press("Enter");
  await expect(page.locator("h1")).toHaveText("Baux DHCP-DEMO");
  await expect(page.locator("tbody tr")).toHaveCount(1);

  await page.goto(site + "/s/pve/pve/guests");
  await page.getByRole("link", { name: "nas", exact: true }).press("Enter");
  await expect(known("Machines virtuelles PVE-DEMO")).toContainText("Réussie");
  await expect(known("Machine LINUX-DEMO")).toContainText("dont 3 de sécurité");
  await context.close();
});

const titles = (page) => page.locator(".sources h2").allInnerTexts();
const handle = (page, name) => page.locator(".handle summary", { hasText: `Déplacer ou supprimer ${name}` });

for (const javaScriptEnabled of [true, false]) {
  test(`the overview is arranged with the keyboard, JavaScript ${javaScriptEnabled ? "on" : "off"}`, async ({ browser, site, session }) => {
    const context = await browser.newContext({ storageState: session, javaScriptEnabled, locale: "fr-FR" });
    const page = await context.newPage();
    await page.goto(site + "/");
    expect(await titles(page)).toEqual(["DHCP-DEMO", "VPN-DEMO", "PVE-DEMO", "NTP-DEMO", "Machines"]);

    // Add a table. The focus goes to it.
    await page.locator(".add summary").press("Enter");
    await page.getByRole("button", { name: "Sessions VPN (OpenVPN) – VPN-DEMO" }).press("Enter");
    await expect(page.locator("#notice")).toContainText("« Sessions (VPN-DEMO) » a été ajouté, en position 6 sur 6");
    expect(await titles(page)).toEqual(["DHCP-DEMO", "VPN-DEMO", "PVE-DEMO", "NTP-DEMO", "Machines", "Sessions VPN-DEMO"]);
    await expect(handle(page, "Sessions (VPN-DEMO)")).toBeFocused();
    await expect(handle(page, "Sessions (VPN-DEMO)")).toBeInViewport();

    // Move it. The menu stays open on the same button, so that the same key
    // goes further, then on the only button that still works.
    await page.keyboard.press("Enter");
    const menu = page.getByRole("region", { name: "Sessions VPN-DEMO" }).first();
    const before = menu.getByRole("button", { name: "Déplacer avant" });
    await before.press("Enter");
    await expect(page.locator("#notice")).toContainText("position 5 sur 6");
    await expect(before).toBeFocused();
    await expect(before).toHaveAccessibleDescription(/position 5 sur 6/);
    for (const position of [4, 3, 2, 1]) {
      await page.keyboard.press("Enter");
      await expect(page.locator("#notice")).toContainText(`position ${position} sur 6`);
    }
    await expect(before).toBeDisabled();
    await expect(menu.getByRole("button", { name: "Déplacer après" })).toBeFocused();

    // Remove another one, and undo it with the key that comes next.
    await handle(page, "VPN-DEMO").nth(0).press("Enter");
    await page.getByRole("region", { name: "VPN-DEMO", exact: true }).getByRole("button", { name: "Supprimer de la page" }).press("Enter");
    await expect(page.locator("#notice")).toContainText("« VPN-DEMO » a été supprimé de cette page");
    expect(await titles(page)).toEqual(["Sessions VPN-DEMO", "DHCP-DEMO", "PVE-DEMO", "NTP-DEMO", "Machines"]);
    await expect(page.getByRole("button", { name: "Annuler" })).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.locator("#notice")).toContainText("« VPN-DEMO » a été ajouté, en position 3 sur 6");

    await page.locator(".add summary").press("Enter");
    await page.getByRole("button", { name: "Rétablir la vue d’origine" }).press("Enter");
    await expect(page.locator("#notice")).toContainText("rétablie");
    expect(await titles(page)).toEqual(["DHCP-DEMO", "VPN-DEMO", "PVE-DEMO", "NTP-DEMO", "Machines"]);
    await context.close();
  });
}

test("blocks are dragged to another place and to the bin", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR", viewport: { width: 1280, height: 800 } });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => m.type() === "error" && errors.push(m.text()));
  await page.goto(site + "/");
  const block = (name) => page.locator(".sources > section").filter({ has: page.locator("h2", { hasText: new RegExp(`^${name}`) }) });
  const centre = async (locator) => {
    const b = await locator.boundingBox();
    return [b.x + b.width / 2, b.y + b.height / 2];
  };
  const grab = async (name) => {
    await handle(page, name).first().scrollIntoViewIfNeeded();
    await page.mouse.move(...(await centre(handle(page, name).first())));
    await page.mouse.down();
  };

  // To the right half of the second block: it comes after it.
  await expect(page.locator("#bin")).toBeHidden();
  await grab("DHCP-DEMO");
  const [x, y] = await centre(block("VPN-DEMO"));
  await page.mouse.move(x + 40, y, { steps: 8 });
  await expect(page.locator("#bin")).toBeVisible();
  await expect(page.locator(".ghost")).toHaveCount(1);
  await expect(block("VPN-DEMO")).toHaveClass(/drop after beside/);
  await page.mouse.up();
  await expect(page.locator("#notice")).toContainText("« DHCP-DEMO » est maintenant en position 2 sur 5");
  expect(await titles(page)).toEqual(["VPN-DEMO", "DHCP-DEMO", "PVE-DEMO", "NTP-DEMO", "Machines"]);
  await expect(page).toHaveURL(site + "/");
  await expect(page.locator("#bin")).toBeHidden();

  // Escape gives up, and so does coming back to the same place.
  await grab("DHCP-DEMO");
  await page.mouse.move(400, 400, { steps: 4 });
  await page.keyboard.press("Escape");
  await expect(page.locator(".ghost")).toHaveCount(0);
  await page.mouse.up();
  await grab("DHCP-DEMO");
  const [hx, hy] = await centre(handle(page, "DHCP-DEMO"));
  await page.mouse.move(hx - 60, hy + 30, { steps: 4 });
  await page.mouse.move(hx, hy, { steps: 4 });
  await page.mouse.up();
  await expect(page.locator(".handle[open]")).toHaveCount(0);
  expect(await titles(page)).toEqual(["VPN-DEMO", "DHCP-DEMO", "PVE-DEMO", "NTP-DEMO", "Machines"]);

  // A click opens the menu, a click elsewhere or Escape closes it.
  await handle(page, "DHCP-DEMO").click();
  await expect(page.locator(".handle[open]")).toHaveCount(1);
  await page.locator("h1").click();
  await expect(page.locator(".handle[open]")).toHaveCount(0);
  await page.locator(".add summary").click();
  await page.keyboard.press("Escape");
  await expect(page.locator(".add[open]")).toHaveCount(0);
  await expect(page.locator(".add summary")).toBeFocused();

  // To the bin.
  await grab("VPN-DEMO");
  await page.mouse.move(600, 500, { steps: 4 });
  await page.mouse.move(...(await centre(page.locator("#bin"))), { steps: 4 });
  await expect(page.locator("#bin")).toHaveClass(/over/);
  await page.mouse.up();
  await expect(page.locator("#notice")).toContainText("« VPN-DEMO » a été supprimé de cette page");
  expect(await titles(page)).toEqual(["DHCP-DEMO", "PVE-DEMO", "NTP-DEMO", "Machines"]);
  await page.getByRole("button", { name: "Annuler" }).click();
  await expect(page.locator("#notice")).toContainText("« VPN-DEMO » a été ajouté, en position 1 sur 5");
  expect(errors).toEqual([]);
  await context.close();
});

test("a finger drags a block on a phone, and the page follows", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR", viewport: { width: 390, height: 700 }, hasTouch: true, isMobile: true });
  const page = await context.newPage();
  await page.goto(site + "/");
  await handle(page, "DHCP-DEMO").scrollIntoViewIfNeeded();
  const b = await handle(page, "DHCP-DEMO").boundingBox();
  const client = await context.newCDPSession(page);
  const touch = (type, x, y) => client.send("Input.dispatchTouchEvent", { type, touchPoints: type === "touchEnd" ? [] : [{ x, y }] });
  await touch("touchStart", b.x + 20, b.y + 20);
  await touch("touchMove", b.x, b.y + 60);
  await expect(page.locator(".ghost")).toHaveCount(1);
  // Held near the bottom, beside the bin, the page goes on to its end.
  await touch("touchMove", 6, 690);
  await expect(page.locator("#demo-title")).toBeInViewport({ timeout: 10_000 });
  await touch("touchEnd");
  await expect(page.locator("#notice")).toContainText("« DHCP-DEMO » est maintenant en position 5 sur 5");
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

test("a set of colours is kept, and gives way to a device that asks for contrast", async ({ browser, site, session }) => {
  const ground = (page) => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  const context = await browser.newContext({ storageState: session, colorScheme: "dark", locale: "fr-FR" });
  const page = await context.newPage();
  await page.goto(site + "/display");
  await page.getByRole("group", { name: "Couleurs" }).getByLabel("Garrigue").check();
  await page.click("main button");
  await page.goto(site + "/");
  expect(await ground(page)).toBe("rgb(22, 28, 23)");
  await page.goto(site + "/display");
  await expect(page.getByLabel("Garrigue")).toBeChecked();
  await expect(page.getByText("Votre appareil demande plus de contraste")).toBeHidden();
  await page.emulateMedia({ contrast: "more" });
  expect(await ground(page)).toBe("rgb(0, 0, 0)");
  await expect(page.getByText("Votre appareil demande plus de contraste")).toBeVisible();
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

test("Faraman works without JavaScript", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, javaScriptEnabled: false, locale: "fr-FR" });
  const page = await context.newPage();
  await page.goto(site + "/");
  await page.locator(".menu summary", { hasText: "DHCP-DEMO" }).click();
  await page.locator(".menu").getByRole("link", { name: "Baux" }).click();
  await page.fill("#contains", "printer");
  await page.locator(".filters button").click();
  await expect(page.locator("tbody tr")).toHaveCount(1);
  const [download] = await Promise.all([page.waitForEvent("download"), page.locator(".above a").click()]);
  expect(download.suggestedFilename()).toMatch(/^faraman-dhcp-dhcp-leases-.*\.csv$/);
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
