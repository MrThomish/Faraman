// Takes the pictures of README.md, in docs/images, from the demonstration: they
// can only hold made-up data. Not a test. Run it with the published program:
//   FARAMAN=/path/to/faraman-X.Y.Z-linux-amd64 node screenshots.js
const path = require("node:path");
const { chromium } = require("@playwright/test");
const { start, signIn } = require("./faraman");

// name, address, height, theme
const pictures = [
  ["overview", "/", 870, "light"],
  ["search", "/search?q=laptop-alice", 720, "light"],
  ["linux-machine-dark", "/s/linux/linux/machine", 720, "dark"],
  ["virtual-machines", "/s/pve/pve/guests", 1060, "light"],
  ["leases", "/s/dhcp/dhcp/leases", 1060, "light"],
];

(async () => {
  process.env.TZ = "UTC"; // the pages of the demonstration use the time zone of the machine
  const demo = await start(8099);
  const browser = await chromium.launch(process.env.CHROMIUM ? { executablePath: process.env.CHROMIUM } : {});
  try {
    const context = await browser.newContext({ locale: "en-GB", viewport: { width: 1200, height: 800 }, deviceScaleFactor: 1.5 });
    const page = await context.newPage();
    await signIn(page, demo.url);
    for (const [name, address, height, colorScheme] of pictures) {
      await page.emulateMedia({ colorScheme });
      await page.setViewportSize({ width: 1200, height });
      await page.goto(demo.url + address);
      await page.screenshot({ path: path.join(__dirname, "..", "docs", "images", name + ".png") });
    }
  } finally {
    await browser.close();
    demo.stop();
  }
})();
