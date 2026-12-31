// Opens every page at three sizes, light and dark, saves screenshots and fails on layout problems.
// Needs the dev app on BASE, and the packages playwright and axe-core next to this script. See CLAUDE.md.
import { chromium } from "playwright";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";

const BASE = process.env.BASE ?? "http://127.0.0.1:8080";
const axe = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
const SIZES = { phone: [390, 844], tablet: [820, 1100], desktop: [1440, 900] };
const problems = [];

async function check(page, name) {
  await page.waitForTimeout(400);
  await page.screenshot({ path: `shots/${name}.png` });
  const found = await page.evaluate((phone) => {
    const out = [];
    if (document.documentElement.scrollWidth > innerWidth) out.push("page is wider than the screen");
    for (const l of document.querySelectorAll("[data-list]")) if (l.scrollWidth > l.clientWidth + 1) out.push("list is wider than its box");
    for (const d of document.querySelectorAll("[role=dialog], [role=dialog] *")) {
      if (d.textContent && d.clientWidth && d.scrollWidth > d.clientWidth + 1 && getComputedStyle(d).overflowX !== "visible") out.push(`text runs out of the window: ${d.textContent.slice(0, 60)}`);
    }
    const sheet = document.querySelector(".sheet");
    if (sheet && sheet.clientHeight > innerHeight * 0.86) out.push("the filter sheet covers the page");
    if (phone) {
      for (const e of document.querySelectorAll("button, a, input:not([type=checkbox]):not([type=radio]):not([type=hidden])")) {
        // A password field is a bare input inside its styled box.
        const r = (e.closest(".mantine-Input-wrapper") && e.tagName === "INPUT" ? e.closest(".mantine-Input-wrapper") : e).getBoundingClientRect();
        if (r.width && r.height && r.height < 43.5) out.push(`small target ${Math.round(r.width)}x${Math.round(r.height)}: ${e.getAttribute("aria-label") ?? e.textContent}`);
      }
    }
    for (const e of document.querySelectorAll(".mantine-Badge-label, td .mono")) {
      if (e.scrollWidth > e.clientWidth + 1 && e.clientWidth) out.push(`cut off: ${e.textContent}`);
      if (e.matches(".mono") && e.getClientRects().length > 1) out.push(`broken over lines: ${e.textContent}`);
    }
    return out;
  }, name.startsWith("phone"));
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => axe.run(document, { runOnly: ["color-contrast", "button-name", "label", "link-name"] }));
  for (const v of violations) found.push(`${v.id}: ${v.nodes.map((n) => n.target.join(" ")).slice(0, 3).join(" | ")}`);
  problems.push(...found.map((f) => `${name}: ${f}`));
}

async function run(browser, session, size, scheme) {
  const [width, height] = SIZES[size];
  const phone = size === "phone";
  const context = await browser.newContext({ viewport: { width, height }, colorScheme: scheme, hasTouch: phone, isMobile: phone, reducedMotion: "reduce" });
  const page = await context.newPage();
  const id = (n) => `${size}-${scheme}-${n}`;
  await page.goto(BASE);
  await page.getByLabel("Username").waitFor();
  await check(page, id("login"));
  await context.addCookies(session);
  const open = async (path) => { await page.goto(`${BASE}/${path}`); await page.locator("[data-list]").first().waitFor(); };

  await open("ipmap");
  await check(page, id("ipmap"));
  await page.getByRole("button", { name: /^Show free/ }).click();
  await check(page, id("ipmap-free"));
  await page.getByText("10.89.0.20", { exact: true }).click();
  await page.getByRole("button", { name: "Delete reservation" }).waitFor();
  await check(page, id("panel"));
  await page.getByRole("button", { name: "Delete reservation" }).click();
  await page.getByRole("button", { name: "Cancel" }).waitFor();
  await check(page, id("confirm"));
  await page.keyboard.press("Escape");
  await page.waitForTimeout(300);
  if (!(await page.getByRole("button", { name: "Delete reservation" }).isVisible())) problems.push(`${id("confirm")}: Escape also closed the panel`);

  await open("dhcp");
  await check(page, id("leases"));
  await page.getByText("10.89.0.150", { exact: true }).click();
  await page.getByRole("button", { name: "Save label and note" }).waitFor();
  await check(page, id("lease-card"));
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({ state: "detached" });
  await page.getByRole("tab", { name: "Reservations" }).click();
  await check(page, id("reservations"));
  await page.getByRole("button", { name: "Add reservation" }).click();
  await check(page, id("reservation-form"));
  await open("dns");
  await check(page, id("dns"));
  await page.getByText("nas.lan", { exact: true }).first().click();
  await page.getByLabel("Points to").waitFor();
  await check(page, id("dns-form"));
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({ state: "detached" });
  if (phone) {
    await page.getByRole("button", { name: /^Actions for/ }).first().click();
    await check(page, id("menu"));
    await page.getByRole("menuitem", { name: "Delete" }).click();
  } else {
    await page.getByRole("button", { name: "Delete", exact: true }).first().click();
  }
  // The first name is a very long one in the sample data.
  await page.getByRole("button", { name: "Cancel" }).waitFor();
  await check(page, id("confirm-dns"));
  await page.keyboard.press("Escape");
  if (phone) {
    await page.getByRole("button", { name: "Filters" }).click();
    await check(page, id("filters"));
  }
  await open("subnets");
  await check(page, id("subnets"));
  await page.getByRole("button", { name: "Add subnet" }).click();
  await check(page, id("subnet-form"));
  await open("subnets");
  await page.getByText("10.89.0.0/24", { exact: true }).click();
  await page.getByLabel("Pool 1 start").waitFor();
  await check(page, id("subnet-edit"));
  await page.getByRole("button", { name: "Save" }).scrollIntoViewIfNeeded();
  await check(page, id("subnet-edit-end"));
  await open("changelog");
  await check(page, id("changelog"));
  await context.close();
}

async function signIn(browser) {
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.goto(BASE);
  await page.getByLabel("Username").fill(process.env.IPAM_ADMIN_USER);
  await page.locator("input[type=password]").fill(process.env.IPAM_ADMIN_PASSWORD);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.waitForURL("**/ipmap");
  return context.cookies();
}

const browser = await chromium.launch();
const session = await signIn(browser); // once: many sign-ins at the same time hit the app's rate limit
const jobs = Object.keys(SIZES).flatMap((s) => ["light", "dark"].map((c) => [s, c]));
const results = await Promise.allSettled(jobs.map(([s, c]) => run(browser, session, s, c)));
results.forEach((r, i) => r.status === "rejected" && problems.push(`${jobs[i].join("-")}: ${r.reason}`));
await browser.close();
console.log(problems.length ? problems.join("\n") : "No problems found.");
process.exit(problems.length ? 1 : 0);
