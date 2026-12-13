import assert from "node:assert/strict";
import path from "node:path";
import { selectSession } from "./app-page-actions.mjs";

export async function verifyTeamTemplates(browser, baseURL, output) {
  for (const zh of [false, true]) {
    const page = await browser.newPage({ locale: zh ? "zh-CN" : "en-US", viewport: { width: 1280, height: 820 },
      reducedMotion: "reduce", colorScheme: zh ? "light" : "dark" });
    const failures = [];
    page.setDefaultTimeout(10000);
    page.on("pageerror", error => failures.push(error.message));
    const section = page.locator(".settings-page--team");
    const button = name => section.getByRole("button", { name, exact: true });
    async function checkLayout(name, widths) {
      for (const width of widths) {
        await page.setViewportSize({ width, height: width < 500 ? 800 : 820 });
        await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
        const overflow = await section.evaluate(container => {
          const area = container.getBoundingClientRect();
          return [...container.querySelectorAll("button, input, textarea, .team-template__member, .team-template__preview")]
            .filter(node => {
              const box = node.getBoundingClientRect();
              return box.width && (box.left < area.left-2 || box.right > area.right+2 || node.scrollWidth > node.clientWidth + 3 && node.tagName === "BUTTON");
            }).map(node => node.className + " " + node.textContent?.slice(0, 60));
        });
        await page.screenshot({ path: path.join(output, `templates-${zh?"zh":"en"}-${name}-${width}.png`) });
        assert.deepEqual(overflow, [], name+" layout at "+width);
      }
      await page.setViewportSize({ width: 1280, height: 820 });
    }
    try {
      await page.goto(baseURL + "/?mock=deepseek_upgrade&bench=1&platform=windows",{ waitUntil:"domcontentloaded" });
      const session = page.locator("textarea.composer__input:not([aria-hidden=true])");
      await session.fill("Draft in the initial session");
      await page.locator(".team-sidebar__empty").click();
      await section.locator(".team-settings__member-editor").waitFor();
      await page.evaluate(theme => { document.documentElement.dataset.theme = theme; },zh ? "light" : "dark");
      await button(zh ? "团队使用指南" : "Team guide").click();
      await section.locator(".team-help").filter({hasText: "references/team.md"}).waitFor();
      await section.locator(".team-help").getByRole("heading", { level:3 }).nth(2).waitFor();
      assert.equal(await section.locator(".team-help").getByRole("heading", { level:3 }).count(),3);
      await checkLayout("guide", [1280,400]);
      await button(zh ? "从模板创建" : "Use a template").click();
      await section.locator(".team-template__gallery").waitFor();
      assert.equal(await section.locator("[data-template]").count(), 4);
      await checkLayout("gallery", [1280,900,400]);
      for (const template of ["software", "design", "research", "review"]) {
        await section.locator('[data-template="'+template+'"]').click();
        const members = section.locator(".team-template__member");
        await members.first().waitFor();
        const count = template === "review" ? 2 : 3;
        assert.equal(await members.count(),count);
        assert.equal(await section.locator("button[type=submit]").isDisabled(),true);
        assert.equal(await section.locator(".team-template__summary").filter({hasText: zh ? "仅可查看" : "Read only"}).count(), count);
        if (template !== "review") await button(zh ? "返回模板" : "Back to templates").click();
      }
      const form = section.locator("form.team-template");
      const submit = form.locator("button[type=submit]");
      await checkLayout("review", [1280,400]);
      await form.getByRole("button", { name: zh ? "发言模式" : "Speaking mode", exact:true }).click();
      await page.locator('.settings-select-menu [data-value="everyone"]').click();
      await form.locator(".team-template__preview").filter({hasText:zh ? "审阅员 → 实现者" : "Reviewer → Implementer"}).waitFor();
      const first = form.locator(".team-template__member").first();
      await first.locator(".team-template__summary").click();
      const name = first.getByRole("textbox",{name:zh?"名称":"Name",exact:true});
      const role = first.getByRole("textbox",{name:zh?"角色":"Role",exact:true});
      await name.fill(zh ? "审阅员" : "Reviewer");
      assert.equal(await name.getAttribute("aria-invalid"),"true");
      await name.fill("Builder");
      await role.fill("Implementation");
      const model = first.getByRole("button", { name: zh ? "初始模型" : "Initial model", exact:true });
      await model.click();
      await page.locator('.settings-select-menu [data-value="deepseek/deepseek-v4-pro"]').click();
      assert.match(await model.innerText(), /DeepSeek-V4-Pro/);
      const folder = first.getByRole("textbox", {name:zh?"工作目录":"Working directory",exact:true});
      await folder.fill("C:\\Projects\\review");
      await first.getByRole("button",{name:zh?"权限":"Permissions",exact:true}).click();
      await page.locator('.settings-select-menu [data-value="workspace-write"]').click();
      await form.locator(".team-template__preview").filter({hasText:"Builder"}).waitFor();
      await checkLayout("member", [400,900]);
      await button(zh ? "返回模板" : "Back to templates").click();
      await page.getByRole("button",{name:zh?"继续编辑":"Keep editing",exact:true}).click();
      assert.equal(await name.inputValue(),"Builder");
      assert.equal(await role.inputValue(),"Implementation");
      assert.match(await model.innerText(), /DeepSeek-V4-Pro/);
      assert.equal(await folder.inputValue(),"C:\\Projects\\review");
      await form.locator("input[type=checkbox]").check();
      assert.equal(await submit.isEnabled(),true);
      await submit.click();
      await section.locator(".team-template__example").waitFor();
      assert.equal(await section.locator(".agent-preset-row").count(),2);
      const roles=section.locator(".agent-preset-row .cap-skill-card__desc");
      assert.deepEqual(await roles.allTextContents(),["Implementation"],"hide just the role that repeats the member name");
      const group = section.locator("[data-team-id]").filter({has:page.locator(".team-template__example")});
      await group.getByRole("button",{name:zh?"进入群聊":"Open group chat",exact:true}).click();
      const composer = page.locator(".team-chat textarea");
      await composer.waitFor();
      assert.equal(await composer.inputValue(),"","example is not inserted into the user's draft");
      assert.equal(await page.locator(".team-chat [data-sequence]").count(),0);
      const builder = page.locator(".team-chat").getByRole("checkbox", { name: "Builder", exact: true });
      await composer.fill("Private to this group");
      await builder.check();
      const back = page.locator(".topicbar").getByRole("button", { name: zh ? "返回原会话" : "Back to previous chat", exact:true });
      await back.click();
      await session.waitFor();
      assert.equal(await session.inputValue(),"Draft in the initial session","keep the original session draft after opening the template group");
      await session.fill("Changed while the group is in the background");
      await page.locator(".team-sidebar").getByRole("button", { name: zh ? /代码审阅/ : /Code review/ }).click();
      await composer.waitFor();
      assert.equal(await composer.inputValue(),"Private to this group");
      assert.equal(await builder.isChecked(),true);
      await back.click();
      await session.waitFor();
      assert.equal(await session.inputValue(),"Changed while the group is in the background");
      const waitForSession = async text => page.waitForFunction(expected => {
        const field = document.querySelector("textarea.composer__input:not([aria-hidden=true])");
        return field && !field.disabled && !field.readOnly && field.value === expected;
      },text);
      await page.getByText("joyquant-sys", { exact:true }).click();
      await selectSession(page, "20260523 p3b P&D");
      await waitForSession("");
      await session.fill("Second project");
      await selectSession(page, zh ? "00 制定项目开发规范" : "00 Establish project dev standards");
      await waitForSession("Changed while the group is in the background");
      await selectSession(page,"20260523 p3b P&D");
      await waitForSession("Second project");
      assert.deepEqual(failures,[]);
      console.log("PASS template creation, safe defaults, consent, draft and layout", zh ? "zh" : "en");
    } catch (error) {
      await page.screenshot({path:path.join(output,"template-failure.png")}).catch(()=>{});
      throw error;
    } finally {
      await page.close();
    }
  }
}
