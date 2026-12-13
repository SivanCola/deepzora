import assert from "node:assert/strict";

// The browser mock owns all state here. No real credential or provider is used.
async function assertActionVisible(locator) {
  await locator.waitFor();
  const result = await locator.evaluate(element => {
    const { top, left, width, height, bottom, right } = element.getBoundingClientRect();
    const visible = top >= 0 && left >= 0 && bottom <= innerHeight && right <= innerWidth;
    const uncovered = [3, height / 2, height - 3].every(offset =>
      element.contains(document.elementFromPoint(left + width / 2, top + offset)));
    return { visible, uncovered, top, bottom, height };
  });
  assert.ok(result.visible && result.uncovered && result.height >= 24,
    `action outside the viewport or covered by feedback: ${JSON.stringify(result)}`);
}

async function verifySetup(page, base) {
  await page.goto(`${base}/?mock=fresh&platform=darwin`);
  await page.locator(".first-launch-welcome__connect").click();
  const detail = page.locator(".provider-catalog__detail");
  const primary = detail.locator(".btn--primary");
  await assertActionVisible(primary);
  assert.equal(await detail.locator("details").getAttribute("open"), null);
  assert.equal(await detail.locator('input[type="password"]').inputValue(), "");
  await detail.locator('button[id$="-model"]').click();
  await page.locator('.settings-select-menu [data-value="deepseek-v4-pro"]').click();
  await detail.locator('input[type="password"]').fill("browser-fixture");
  await assertActionVisible(primary);
  await primary.click();
  await detail.locator(".settings-feedback--success").waitFor();
  assert.match(await detail.locator(".settings-feedback--success").innerText(), /deepseek-v4-pro/);
  await assertActionVisible(primary);
  await primary.click();
  await page.locator(".settings-screen").waitFor({ state: "hidden" });
  await page.locator("#composer-input:enabled").waitFor();
  await page.waitForFunction(() => /pro/i.test(document.querySelector(".modelsw__label")?.textContent || ""));
}

async function verifyReferencesAndStats(page, base) {
  await page.goto(`${base}/?mock=bench&bench=1&platform=darwin`);
  const composer = page.locator("#composer-input");
  await composer.fill("Follow up #readme");
  const picker = page.locator(".session-reference-picker");
  const current = picker.locator('[role="option"][aria-selected="true"]');
  await current.waitFor();
  assert.match(await current.innerText(), /README/i);
  assert.equal(await picker.locator("input").count(), 0);
  assert.ok(await composer.evaluate(input => input === document.activeElement &&
    document.getElementById(input.getAttribute("aria-activedescendant"))?.getAttribute("aria-selected") === "true"));
  await composer.press("Escape");
  await picker.waitFor({ state: "hidden" });
  assert.equal(await composer.inputValue(), "Follow up #readme");
  await composer.fill("@past:chats");
  await page.getByRole("option", { name: "past:chats", exact: true }).waitFor();
  await composer.press("Enter");
  const search = picker.locator("input");
  await search.waitFor();
  assert.ok(await search.evaluate(input => input === document.activeElement));
  await search.fill("payment");
  await current.waitFor();
  assert.match(await current.innerText(), /payment/i);
  await search.press("Enter");
  await page.locator(".composer-context__item--session").waitFor();
  await page.waitForFunction(() => document.activeElement?.id === "composer-input");

  const details = page.locator(".statusbar__details-trigger");
  await assertActionVisible(details);
  assert.ok(await page.locator(".statusbar").evaluate(bar =>
    [bar, bar.querySelector(".statusbar__group")].every(item => item.scrollWidth <= item.clientWidth)));
  await details.click();
  await page.locator(".statusbar-details dl dd").first().waitFor();
  await page.keyboard.press("Escape");
  await page.locator(".statusbar-details").waitFor({ state: "hidden" });
  assert.ok(await details.evaluate(button => button === document.activeElement));

  // While reading older text, a fullscreen review on a narrow display must
  // return to the same place and must not blur or replace the draft.
  await page.setViewportSize({ width: 600, height: 740 });
  await composer.fill("Keep this draft");
  await page.waitForFunction(() => {
    const el = document.querySelector(".transcript");
    return el.scrollTop > 400 && el.scrollHeight - el.clientHeight - el.scrollTop < 5;
  });
  const transcript = page.locator(".transcript");
  await transcript.hover();
  await page.mouse.wheel(0, -360);
  await page.waitForFunction(() => {
    const el = document.querySelector(".transcript");
    return el.scrollHeight - el.clientHeight - el.scrollTop > 200;
  });
  const reading = await transcript.evaluate(el => el.scrollTop);
  await page.locator(".workspace-changes-badge").click();
  await page.locator(".workspace-change-scope").nth(1).waitFor();
  await page.getByRole("button", { name: "关闭工作区面板", exact: true }).click();
  await page.waitForFunction(() => document.activeElement?.id === "composer-input");
  await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  assert.equal(await composer.inputValue(), "Keep this draft");
  assert.ok(Math.abs(await transcript.evaluate(el => el.scrollTop) - reading) <= 2, "review preserves reading position");
}

export async function verifyDesktopExperience(browser, base) {
  for (const [width, height, locale] of [[1024, 660, "zh-CN"], [1280, 800, "en-US"], [900, 660, "zh-CN"]]) {
    const page = await browser.newPage({ viewport: { width, height }, locale, reducedMotion: "reduce" });
    page.setDefaultTimeout(10_000);
    const errors = [];
    page.on("pageerror", error => errors.push(error.message));
    try {
      if (width === 900) await verifyReferencesAndStats(page, base);
      else await verifySetup(page, base);
      assert.deepEqual(errors, []);
      console.log(`  PASS desktop experience ${width}×${height} ${locale}`);
    } finally {
      await page.close();
    }
  }
}
