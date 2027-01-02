// Automatic checks find only part of accessibility problems. They come on top
// of a manual review, listed in docs/accessibility.md.
const { test, expect } = require("./faraman");
const { AxeBuilder } = require("@axe-core/playwright");

// The tests do not depend on each other: they are shared between the workers.
test.describe.configure({ mode: "parallel" });

const tags = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"];
const pages = [
  "/", "/s/dhcp/dhcp/subnets", "/s/dhcp/dhcp/leases?sort=name&q=a", "/s/dhcp/dhcp/leases?q=nothing-like-this",
  "/s/dhcp/dhcp/reservations", "/s/dhcp/dhcp/options", "/s/vpn/vpn/sessions",
  "/s/vpn/wireguard/peers", "/s/vpn/wireguard/interfaces",
  "/s/pve/pve/guests", "/s/pve/pve/backups", "/s/pve/pve/nodes", "/s/pve/pve/storage", "/s/pve/pve/network",
  "/s/linux/linux/machine", "/s/linux/linux/updates", "/s/linux/linux/services", "/s/linux/linux/disks", "/s/linux/linux/certificates",
  "/machines", "/s/vpn/linux/machine", "/s/vpn/linux/integrity",
  "/s/ntp/time/clock", "/s/ntp/time/sources", "/s/ntp/time/clients",
  "/search?q=nas", "/search?q=alice", "/search?q=x",
  "/device?mac=02:00:5e:00:00:0d", "/device?mac=02:00:5e:00:00:00", "/device?mac=02:00:5e:00:01:02", "/device?mac=02:00:5e:ff:ff:ff",
  "/?did=full", "/?did=remove&block=dhcp/dhcp/leases&at=1", "/?did=before&block=vpn", "/display?saved", "/help", "/privacy", "/forgot", "/forgot?sent", "/missing",
  "/account", "/account/password", "/account/code", "/account/email",
  "/admin/users", "/admin/users?done=saved", "/admin/groups", "/admin/sessions", "/admin/new-user", "/admin/new-group",
  "/admin/users/demo", "/admin/users/guest", "/admin/users/guest/edit", "/admin/users/guest/block", "/admin/users/guest/reset",
  "/admin/users/guest/delete", "/admin/groups/remote", "/admin/groups/remote/delete", "/admin/sessions/none/end",
  "/admin/certificate", "/admin/certificate/new-request",
];

// An overview with a service, long and short tables, one that cannot be read, the
// machines last, and none at all.
const layouts = ["dhcp/dhcp/leases.vpn.vpn/vpn/sessions.pve/pve/guests.vpn/vpn/gone.-dhcp", "-dhcp.-vpn.-pve.-ntp.-@machines"];
const choose = (context, site, value) => context.addCookies([{ name: "faraman-overview", value, url: site }]);

// Everything in the menu is unfolded, so that its links are checked too.
async function unfold(page) {
  await page.evaluate(() => document.querySelectorAll("details").forEach((d) => (d.open = true)));
}

async function check(page, rules) {
  const axe = new AxeBuilder({ page });
  const result = await (rules ? axe.withRules(rules) : axe.withTags(tags)).analyze();
  expect(result.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target + " " + n.failureSummary).join(" | ")}`)).toEqual([]);
}

// In two parts, so that a slow machine has the time for each.
const middle = Math.ceil(pages.length / 2);
const parts = { "first half": pages.slice(0, middle), "second half": pages.slice(middle) };

// The structure is the same in both languages: one theme is enough.
for (const [part, paths] of Object.entries(parts)) {
  test(`every page passes the rules, ${part}, in English`, async ({ browser, site, session }) => {
    test.setTimeout(180_000);
    const context = await browser.newContext({ storageState: session, colorScheme: "light", locale: "en-GB" });
    const page = await context.newPage();
    for (const path of paths) {
      await test.step(path, async () => {
        await page.goto(site + path);
        await expect(page.locator("html")).toHaveAttribute("lang", "en");
        await unfold(page);
        await check(page);
      });
    }
    await context.close();
  });
}

for (const colorScheme of ["light", "dark"]) {
  for (const [part, paths] of Object.entries(parts)) {
    test(`every page passes the rules, ${part}, ${colorScheme} theme`, async ({ browser, site, session }) => {
      test.setTimeout(180_000);
      const context = await browser.newContext({ storageState: session, colorScheme, locale: "fr-FR" });
      const page = await context.newPage();
      for (const path of paths) {
        await test.step(path, async () => {
          await page.goto(site + path);
          await check(page);
          await unfold(page);
          await check(page);
          await expect(page.locator("h1")).toHaveCount(1);
          await expect(page).toHaveTitle(/ – Faraman$/);
        });
      }
      await context.close();
    });
  }

  test(`the overview passes the rules, ${colorScheme} theme`, async ({ browser, site, session }) => {
    test.setTimeout(180_000);
    const context = await browser.newContext({ storageState: session, colorScheme, locale: "fr-FR" });
    const page = await context.newPage();
    for (const layout of layouts) {
      await test.step(layout, async () => {
        await choose(context, site, layout);
        await page.goto(site + "/");
        await check(page);
        // Each menu is checked open, one at a time.
        const menus = await page.locator(".add summary, .handle summary").all();
        for (const menu of menus) {
          await menu.click();
          await check(page);
          await page.keyboard.press("Escape");
        }
      });
    }
    await context.close();
  });

  test(`sign-in passes the rules, ${colorScheme} theme`, async ({ browser, site }) => {
    const context = await browser.newContext({ colorScheme, locale: "fr-FR" });
    const page = await context.newPage();
    await page.goto(site + "/login");
    await check(page);
    await page.fill("#name", "demo");
    await page.fill("#password", "wrong");
    await page.fill("#code", "000000");
    await page.click("main button");
    await expect(page.getByRole("alert")).toContainText("Connexion refusée");
    await expect(page).toHaveTitle(/^Erreur/);
    await check(page);
    await context.close();
  });
}

// The sets of colours only change colours: the other rules are checked above,
// with the first set.
for (const palette of ["slate", "salt", "garrigue", "contrast"]) {
  for (const colorScheme of ["light", "dark"]) {
    test(`every page has enough contrast, ${palette} colours, ${colorScheme} theme`, async ({ browser, site, session }) => {
      test.setTimeout(180_000);
      const context = await browser.newContext({ storageState: session, colorScheme, locale: "fr-FR" });
      await context.addCookies([{ name: "faraman-palette", value: palette, url: site }]);
      const page = await context.newPage();
      const rules = ["color-contrast", ...(palette === "contrast" ? ["color-contrast-enhanced"] : [])];
      const look = async (path) => {
        await page.goto(site + path);
        await expect(page.locator("html")).toHaveAttribute("data-palette", palette);
        await unfold(page);
        await check(page, rules);
      };
      for (const path of pages) await test.step(path, () => look(path));
      for (const layout of layouts) {
        await choose(context, site, layout);
        await test.step(layout, () => look("/"));
      }
      await context.close();
    });
  }
}

test("failures pass the rules and are written in words", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR" });
  const page = await context.newPage();
  await page.goto(site + "/");
  const change = async (situation) => {
    await page.selectOption("#demo-vpn", situation);
    await page.locator("form", { has: page.locator("#demo-vpn") }).getByRole("button").click();
  };
  for (const [situation, words] of [["down", "Lecture impossible"], ["stopped", "Incomplet"], ["unknown", "Non pris en charge"]]) {
    await change(situation);
    await expect(page.getByRole("region", { name: "VPN-DEMO" })).toContainText(words);
    await expect(page.getByRole("region", { name: "DHCP-DEMO" })).toContainText("Données à jour");
    await check(page);
  }
  await change("ok");
  for (const [situation, words] of [["other-agent", "en version 0.0.1"], ["old-agent", "ne donne pas sa version"]]) {
    await page.selectOption("#demo-dhcp", situation);
    await page.locator("form", { has: page.locator("#demo-dhcp") }).getByRole("button").click();
    await expect(page.getByRole("region", { name: "DHCP-DEMO" })).toContainText(words);
    await check(page);
    await page.setViewportSize({ width: 320, height: 640 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), situation).toBeLessThanOrEqual(0);
    await page.setViewportSize({ width: 1280, height: 720 });
  }
  await page.selectOption("#demo-dhcp", "ok");
  await page.locator("form", { has: page.locator("#demo-dhcp") }).getByRole("button").click();
  await page.selectOption("#demo-pve", "writer");
  await page.locator("form", { has: page.locator("#demo-pve") }).getByRole("button").click();
  await expect(page.getByRole("region", { name: "PVE-DEMO" })).toContainText("refuse de l’utiliser");
  await check(page);
  await page.selectOption("#demo-pve", "ok");
  await page.locator("form", { has: page.locator("#demo-pve") }).getByRole("button").click();
  await context.close();
});

test("pages fit a narrow screen and very large text", async ({ browser, site, session }) => {
  // 320 px wide is a 1280 px screen zoomed to 400 % (WCAG 1.4.10).
  const context = await browser.newContext({ storageState: session, viewport: { width: 320, height: 640 }, locale: "fr-FR" });
  const page = await context.newPage();
  for (const size of ["normal", "larger"]) {
    await page.goto(site + "/display");
    await page.check(`input[name=size][value=${size}]`);
    await page.click("main button");
    const fits = async (path, name) => {
      await page.goto(site + path);
      await unfold(page);
      const excess = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(excess, `${name}, ${size} text`).toBeLessThanOrEqual(0);
    };
    for (const path of pages) await fits(path, path);
    await choose(context, site, layouts[0]);
    await fits("/", "arranged overview");
    await context.clearCookies({ name: "faraman-overview" });
  }
  await context.close();
});

test("forced colours follow the device, whatever theme was chosen", async ({ browser, site, session }) => {
  const context = await browser.newContext({ storageState: session, locale: "fr-FR", colorScheme: "dark", forcedColors: "active" });
  await context.addCookies([{ name: "faraman-theme", value: "light", url: site }]);
  const page = await context.newPage();
  await page.goto(site + "/s/dhcp/dhcp/leases?sort=name");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "light");
  // The sort arrow and the ground must not both be dark.
  const [ground, arrow] = await page.evaluate(() => {
    const light = (colour) => colour.match(/\d+/g).slice(0, 3).reduce((a, b) => a + Number(b), 0) / 3;
    return [getComputedStyle(document.body).backgroundColor, getComputedStyle(document.querySelector(".arrow.ascending .up")).fill].map(light);
  });
  expect(Math.abs(ground - arrow), `ground ${ground}, arrow ${arrow}`).toBeGreaterThan(128);
  await context.close();
});

test("targets are large enough", async ({ browser, site, session }) => {
  // WCAG 2.5.8: 24 by 24 px, except for links inside a sentence.
  const context = await browser.newContext({ storageState: session, locale: "fr-FR" });
  const page = await context.newPage();
  await choose(context, site, layouts[0]);
  for (const path of pages) {
    await page.goto(site + path);
    await unfold(page);
    const small = await page.evaluate(() =>
      [...document.querySelectorAll("a, button, summary, input:not([type=hidden]), select, textarea")]
        .filter((e) => !e.matches("p a, .skip"))
        .map((e) => [e.outerHTML.slice(0, 80), e.getBoundingClientRect()])
        .filter(([, r]) => r.width < 24 || r.height < 24 && r.height > 0)
        .map(([html, r]) => `${html} ${r.width}x${r.height}`));
    // A radio button or a check box counts with its label, which is 44 px high.
    expect(small.filter((s) => !/type="(radio|checkbox)"/.test(s)), path).toEqual([]);
  }
  await context.close();
});

test("forms, lists and tags keep their meaning", async ({ browser, site, session }) => {
  test.setTimeout(180_000);
  const context = await browser.newContext({ storageState: session, locale: "fr-FR" });
  const page = await context.newPage();
  const faults = () => page.evaluate(() => {
    const all = (selector) => [...document.querySelectorAll(selector)];
    const show = (e) => e.outerHTML.slice(0, 100);
    return [
      // A field that must be filled says so in its label, in words (RGAA 11.10).
      ...all("[required]").filter((e) => ![...e.labels].some((l) => l.innerText.includes("(obligatoire)"))).map((e) => `not said to be required: ${show(e)}`),
      // Safari no longer calls a list without markers a list, except in a menu
      // or when it has the role (RGAA 9.3).
      ...all("ul:not(nav ul, [role=list])").filter((e) => getComputedStyle(e).listStyleType === "none").map((e) => `not a list in Safari: ${show(e)}`),
      // Tags are not there for their look (RGAA 8.9).
      ...all("i, b, u, s, big, center, font, p:empty, h1:empty, h2:empty, h3:empty").map((e) => `only for its look: ${show(e)}`),
    ];
  });
  for (const path of pages) {
    await page.goto(site + path);
    expect(await faults(), path).toEqual([]);
  }
  await context.clearCookies();
  await page.goto(site + "/login");
  await expect(page.locator("[required]")).toHaveCount(3);
  expect(await faults(), "sign-in").toEqual([]);
  await context.close();
});

for (const colorScheme of ["light", "dark"]) {
  test(`a refused form points at the field, ${colorScheme} theme`, async ({ browser, site, session }) => {
    const context = await browser.newContext({ storageState: session, colorScheme, locale: "fr-FR", reducedMotion: "reduce" });
    const page = await context.newPage();
    await page.goto(site + "/account/password");
    await expect(page.locator("[aria-invalid]")).toHaveCount(0);
    const border = () => page.locator("#again").evaluate((e) => getComputedStyle(e).border);
    const before = await border();
    await page.fill("#new-password", "Tr0uble-in-Paris");
    await page.fill("#again", "Tr0uble-in-Pari");
    await page.fill("#current-password", "-");
    await page.fill("#current-code", "0");
    await page.click("main form button");
    await expect(page.getByRole("alert")).toContainText("sont différents");
    await expect(page.locator("[aria-invalid=true]")).toHaveCount(1);
    await expect(page.locator("#again")).toHaveAttribute("aria-invalid", "true");
    await expect(page.locator("#again")).toHaveAccessibleDescription(/sont différents/);
    // Seen without colour too: the border is thicker.
    expect(before).toMatch(/^1px/);
    expect(await border()).toMatch(/^2px/);
    await check(page);
    await context.close();
  });
}

test("nothing is lost with wide spaces or with text twice as large", async ({ browser, site, session }) => {
  test.setTimeout(180_000);
  const context = await browser.newContext({ storageState: session, viewport: { width: 1280, height: 800 }, locale: "fr-FR" });
  const page = await context.newPage();
  const styles = {
    // WCAG 1.4.12 (RGAA 10.12)
    "wide spaces": "* { line-height: 1.5 !important; letter-spacing: 0.12em !important; word-spacing: 0.16em !important } p { margin-bottom: 2em !important }",
    // WCAG 1.4.4 (RGAA 10.4)
    "text twice as large": "html { font-size: 200% !important }",
  };
  const losses = (css) => {
    const sheet = new CSSStyleSheet();
    sheet.replaceSync(css);
    document.adoptedStyleSheets = [sheet];
    const out = [];
    const root = document.documentElement;
    if (root.scrollWidth > root.clientWidth) out.push(`the page is ${root.scrollWidth - root.clientWidth} px too wide`);
    for (const e of document.querySelectorAll("body *:not(svg, svg *, .hidden, .skip, .swatch, .swatch *)")) {
      const { overflowX, overflowY } = getComputedStyle(e);
      if (/hidden|clip/.test(overflowX + overflowY) && (e.scrollWidth > e.clientWidth + 1 || e.scrollHeight > e.clientHeight + 1)) out.push(`cut: ${e.outerHTML.slice(0, 100)}`);
    }
    // Texts that cover each other
    const lines = [];
    const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (texts.nextNode()) {
      const parent = texts.currentNode.parentElement;
      if (!texts.currentNode.data.trim() || !parent.checkVisibility() || parent.closest(".hidden, .skip, .menu-panel, option, textarea")) continue;
      const range = document.createRange();
      range.selectNodeContents(texts.currentNode);
      const frame = parent.closest(".scroll")?.getBoundingClientRect();
      for (const r of range.getClientRects()) if (r.width > 1 && !(frame && (r.left > frame.right || r.right < frame.left))) lines.push([r, parent]);
    }
    lines.sort(([a], [b]) => a.top - b.top);
    lines.forEach(([a, one], i) => {
      for (let j = i + 1; j < lines.length && lines[j][0].top < a.bottom - 5; j++) {
        const [b, other] = lines[j];
        if (one !== other && Math.min(a.right, b.right) - Math.max(a.left, b.left) > 2) out.push(`"${one.textContent.trim().slice(0, 40)}" covers "${other.textContent.trim().slice(0, 40)}"`);
      }
    });
    return out;
  };
  for (const path of pages) {
    await page.goto(site + path);
    await page.evaluate(() => document.querySelectorAll("nav details").forEach((d) => (d.open = true)));
    for (const [name, css] of Object.entries(styles)) expect(await page.evaluate(losses, css), `${path}, ${name}`).toEqual([]);
  }
  await context.close();
});
