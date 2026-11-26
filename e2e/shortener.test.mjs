// End-to-end tests against `docker compose up` (default http://localhost:8080, override with E2E_BASE_URL).
// Run: cd e2e && npm ci && npx playwright install chromium && npm test
import { test, before, after } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const require = createRequire(import.meta.url);
const { chromium } = require("playwright");

const BASE = (process.env.E2E_BASE_URL || "http://localhost:8080").replace(/\/$/, "");
const SHOTS = join(dirname(fileURLToPath(import.meta.url)), "..", "docs", "screenshots");
const VIEWPORT = { width: 1280, height: 800 };
mkdirSync(SHOTS, { recursive: true });

// A loopback target on another host name than the one the browser uses, so it is not
// blocked as "the shortener itself" and the redirect lands on a page that always exists.
const target = () => `${BASE.replace("localhost", "127.0.0.1")}/health?e2e=${Date.now()}`;

let browser;
before(async () => { browser = await chromium.launch(); });
after(async () => { await browser?.close(); });

async function newPage(opts = {}) {
  const ctx = await browser.newContext({ viewport: VIEWPORT, ...opts });
  const page = await ctx.newPage();
  page.on("dialog", (d) => d.accept());
  return page;
}

test("health endpoint reports the database", async () => {
  const res = await fetch(`${BASE}/health`);
  assert.equal(res.status, 200);
  assert.deepEqual(await res.json(), { status: "ok", checks: { db: "ok" } });
  assert.equal(res.headers.get("cache-control"), "no-store");
});

test("home page renders with security headers (light screenshot)", async () => {
  const page = await newPage({ colorScheme: "light" });
  const res = await page.goto(BASE + "/");
  assert.equal(res.status(), 200);
  const h = res.headers();
  assert.match(h["content-security-policy"], /frame-ancestors 'none'/);
  assert.equal(h["x-content-type-options"], "nosniff");
  await page.getByRole("heading", { name: "Shorten a link" }).waitFor();
  await page.screenshot({ path: join(SHOTS, "home-light.png") });
  await page.context().close();
});

test("create → redirect → stats show 1 click → QR loads → delete with edit token → 404", async () => {
  const page = await newPage({ colorScheme: "light" });
  await page.goto(BASE + "/");
  const alias = `e2e-${Date.now().toString(36)}`;
  const dest = target();
  await page.getByLabel("Long URL").fill(dest);
  await page.getByLabel(/Custom alias/).fill(alias);
  await page.getByRole("button", { name: "Shorten" }).click();
  await page.getByRole("heading", { name: "Your short link is ready" }).waitFor();

  const shortUrl = await page.getByTestId("short-url").inputValue();
  const token = await page.getByTestId("edit-token").inputValue();
  assert.ok(shortUrl.endsWith("/" + alias), shortUrl);
  assert.match(token, /^[0-9a-f]{64}$/);

  // QR code image is a real PNG that the browser decoded.
  const qr = page.getByTestId("qr");
  await qr.evaluate((img) => img.complete || new Promise((r) => (img.onload = r)));
  assert.ok((await qr.evaluate((img) => img.naturalWidth)) > 100, "QR image did not load");
  await page.screenshot({ path: join(SHOTS, "created.png") });

  // Visiting the short URL answers 302 and the browser follows it to the target.
  const visit = await page.goto(shortUrl);
  assert.equal(page.url(), dest);
  assert.equal(visit.status(), 200);
  const first = await visit.request().redirectedFrom().response();
  assert.equal(first.status(), 302);
  assert.equal(first.headers()["location"], dest);

  // Clicks are written asynchronously: poll the stats page.
  let total = "";
  for (let i = 0; i < 25 && total !== "1"; i++) {
    await page.goto(`${BASE}/links/${alias}`);
    total = (await page.getByTestId("total-clicks").textContent()).trim();
    if (total !== "1") await page.waitForTimeout(200);
  }
  assert.equal(total, "1");
  await page.getByTestId("referrer-list").getByText("direct").waitFor();

  // Wrong token is refused.
  await page.getByLabel("Edit token").fill("0".repeat(64));
  await page.getByRole("button", { name: "Disable link" }).click();
  await page.getByText("That edit token does not match this link.").waitFor();

  // Delete with the right token.
  await page.getByLabel("Edit token").fill(token);
  await page.getByRole("button", { name: "Delete link" }).click();
  await page.getByRole("heading", { name: "Link deleted" }).waitFor();

  const gone = await page.goto(shortUrl);
  assert.equal(gone.status(), 404);
  await page.getByRole("heading", { name: "Link not found" }).waitFor();
  await page.context().close();
});

test("JSON API: create, click with referrer, stats, delete", async () => {
  const res = await fetch(`${BASE}/api/links`, {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ url: target() }),
  });
  assert.equal(res.status, 201);
  const link = await res.json();
  assert.match(link.code, /^[0-9A-Za-z]{7}$/);
  const r = await fetch(link.shortUrl.replace(/^https?:\/\/[^/]+/, BASE), { redirect: "manual", headers: { referer: "https://github.com/x" } });
  assert.equal(r.status, 302);
  let stats;
  for (let i = 0; i < 25; i++) {
    stats = await (await fetch(`${BASE}/api/links/${link.code}`)).json();
    if (stats.totalClicks === 1) break;
    await new Promise((s) => setTimeout(s, 200));
  }
  assert.equal(stats.totalClicks, 1);
  assert.deepEqual(stats.topReferrers, [{ key: "github.com", count: 1 }]);
  const del = await fetch(`${BASE}/api/links/${link.code}`, { method: "DELETE", headers: { "x-edit-token": link.editToken } });
  assert.equal(del.status, 204);
});

test("invalid URL is rejected with an accessible error", async () => {
  const page = await newPage();
  await page.goto(BASE + "/");
  await page.getByLabel("Long URL").fill("ftp://example.com/file");
  const [res] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith("/links") && r.request().method() === "POST"),
    page.getByRole("button", { name: "Shorten" }).click(),
  ]);
  assert.equal(res.status(), 422);
  await page.getByRole("alert").filter({ hasText: "Only http:// and https:// URLs can be shortened." }).waitFor();
  assert.equal(await page.getByLabel("Long URL").getAttribute("aria-invalid"), "true");
  assert.equal(await page.getByLabel("Long URL").inputValue(), "ftp://example.com/file");

  const api = await fetch(`${BASE}/api/links`, {
    method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ url: "javascript:alert(1)" }),
  });
  assert.equal(api.status, 422);
  assert.equal((await api.json()).field, "url");
  await page.context().close();
});

test("dark mode follows the system and the toggle overrides it", async () => {
  const page = await newPage({ colorScheme: "dark" });
  await page.goto(BASE + "/");
  const bg = () => page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  assert.equal(await bg(), "rgb(11, 18, 32)");
  await page.screenshot({ path: join(SHOTS, "home-dark.png") });

  const toggle = page.getByRole("button", { name: "Switch to light mode" });
  await toggle.click();
  assert.equal(await bg(), "rgb(246, 248, 251)");
  await page.reload();
  assert.equal(await bg(), "rgb(246, 248, 251)", "theme choice should persist");
  await page.getByRole("button", { name: "Switch to dark mode" }).click();
  assert.equal(await bg(), "rgb(11, 18, 32)");
  await page.context().close();
});

test("demo stats page renders the chart (screenshot)", async (t) => {
  const page = await newPage({ colorScheme: "light" });
  const res = await page.goto(BASE + "/links/syncbay");
  if (res.status() === 404) {
    t.skip("SEED_DEMO_DATA is off");
    return;
  }
  assert.equal(await page.locator("svg.chart rect.bar").count(), 14);
  await page.screenshot({ path: join(SHOTS, "stats.png") });
  await page.context().close();
});

test("layout fits a 360 px wide screen", async () => {
  const page = await newPage({ viewport: { width: 360, height: 740 } });
  for (const path of ["/", "/links/syncbay"]) {
    await page.goto(BASE + path);
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    assert.ok(overflow <= 0, `${path} overflows by ${overflow}px`);
  }
  await page.context().close();
});
