import { expect, open, test } from "nsh/test";

const window = { width: 980, height: 672, platform: "macos" } as const;

test("The first profile requires TUN consent and a valid URL", async () => {
  const app = await open("./FirstRun.tsx", window);
  await app.waitFor("Not configured");
  await app.press("id:add-profile");
  expect(app.enabled("Add and enable TUN")).toBe(false);
  await app.type("id:url", "file:///profile");
  await app.press("id:confirm-add");
  await app.waitFor("Enter a valid HTTP or HTTPS subscription URL.");
  await app.clear("id:url");
  await app.type("id:url", "https://subscriptions.example/path");
  await app.press("id:confirm-add");
  await app.waitFor("TUN active");
  await app.press("id:tun-switch");
  await app.waitFor("Ratash is stopped");
  await app.press("Start Ratash");
  await app.waitFor("TUN active");
});

test("The grid adapts to the window and uses the same selection for arrows and clicks", async () => {
  const app = await open("./Fixture.tsx", window);
  await app.waitFor("id:node-0");
  expect(app.layout("id:node-3")?.y).toBe(app.layout("id:node-0")?.y);
  expect(app.layout("id:node-4")!.y).toBeGreaterThan(app.layout("id:node-0")!.y);
  await app.press("id:node-1");
  await app.waitUntil(() => !!app.accessibility("id:node-1")?.selected);
  await app.setViewport(796, 550);
  await app.waitUntil(() => app.layout("id:node-3")!.y > app.layout("id:node-0")!.y);
  await app.keyboard.press("Home");
  await app.keyboard.press("ArrowDown");
  await app.keyboard.press("ArrowRight");
  await app.keyboard.press("Enter");
  await app.waitUntil(() => !!app.accessibility("id:node-4")?.selected);
  await app.press("id:test-1");
  await app.waitFor("27 ms");
  expect(app.accessibility("id:node-4")?.selected).toBe(true);
  await app.keyboard.press("Meta+w");
  await app.waitUntil(() => !app.shows("id:nodes"));
  await app.keyboard.press("Meta+1");
  await app.waitUntil(() => !!app.accessibility("id:node-4")?.selected);
  await app.press("id:group");
  await app.chooseMenuItem("Automatic");
  await app.waitUntil(() => !app.enabled("id:node-1"));
});

test("The last of 10,000 nodes and 20,000 rules is reachable without rendering every item", async () => {
  const app = await open("./Scale.tsx", window);
  await app.waitFor("10000 nodes");
  expect(app.shows("id:node-9999")).toBe(false);
  await app.setViewport(2576, 1510);
  const lowerCard = () => app.accessibility("id:node-228")?.name;
  await app.waitUntil(() => !!lowerCard()?.includes("228"));
  const original = lowerCard();
  await app.press("id:sort");
  await app.waitUntil(() => !!lowerCard() && lowerCard() !== original);
  await app.press("id:sort");
  await app.waitUntil(() => lowerCard() === original);
  await app.keyboard.press("End");
  await app.waitUntil(() => !!app.accessibility("id:node-9999")?.name?.includes("9999"));
  await app.press("id:locate");
  await app.waitUntil(() => !!app.accessibility("id:node-2")?.selected);
  await app.setViewport(window.width, window.height);
  await app.type("id:search", "9999");
  await app.waitFor("1 node");
  expect(app.accessibility("id:node-0")?.name).toContain("9999");
  await app.waitFor("Queued");
  await app.press("id:test-0");
  await app.waitFor("27 ms");
  expect(app.accessibility("id:node-0")?.selected).toBe(false);
  await app.press("id:node-0");
  await app.waitUntil(() => !!app.accessibility("id:node-0")?.selected);
  const selected = app.accessibility("id:node-0")!.name!;
  await app.clear("id:search");
  await app.waitFor("10000 nodes");
  await app.press("id:sort");
  await app.waitUntil(() => app.enabled("id:locate"));
  await app.press("id:locate");
  await app.waitFor(selected);
  await app.press("id:nav-Rules");
  await app.waitFor("20000");
  await app.type("id:search", "site-19999");
  await app.waitFor("site-19999.example");
  await app.press("id:edit-0");
  expect(app.value("id:rule")).toBe("DOMAIN,site-19999.example,Primary");
});

test("Inserting before a filtered rule preserves the actual position and previews the target", async () => {
  const app = await open("./Fixture.tsx", window);
  await app.press("id:nav-Rules");
  await app.type("id:search", "cdn");
  await app.waitFor("cdn.example.net");
  await app.waitFor("1");
  await app.press("id:before-0");
  expect(app.value("id:position")).toBe("2");
  await app.type("id:rule", "DOMAIN,cdn.example.org,REJECT");
  await app.waitFor("REJECT");
  await app.press("id:save-rule");
  await app.waitFor("cdn.example.org");
  await app.waitFor("cdn.example.net");
  expect(app.layout("cdn.example.org")!.y).toBeLessThan(app.layout("cdn.example.net")!.y);
  await app.press("id:delete-0");
  await app.press("id:save-rule");
  await app.waitUntil(() => !app.shows("cdn.example.org"));
  expect(app.shows("cdn.example.net")).toBe(true);
});

test("An old snapshot cannot keep TUN or cached connections live", async () => {
  const app = await open("./Stale.tsx", window);
  await app.waitFor("TUN active");
  await app.waitFor("Connection lost");
  expect(app.shows("TUN active")).toBe(false);
  expect(app.enabled("id:tun-switch")).toBe(false);
  expect(app.shows("id:nodes")).toBe(false);
  await app.press("id:nav-Settings");
  await app.waitFor("Unknown");
});
