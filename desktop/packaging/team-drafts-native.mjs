// A normal session owns context cards. Team group drafts own the audience.
// Exercise both through the shipped renderer, with a real service restart.
import assert from "node:assert/strict";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { waitForSmokeCondition } from "./smoke-poll.mjs";

const pixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";

export async function verifyTeamDrafts({ home, page, invoke, restart, record, capture }) {
  const project = join(home, "draft-project");
  mkdirSync(project);
  const file = join(project,"checklist.md");
  writeFileSync(file, "# Review\n");
  const team = await invoke("GetTeam");
  const request = {
    expectedRevision:team.roster.revision, requestId:crypto.randomUUID(), template:"review",
    name:"Draft review", mode:"admin", adminIndex:1, confirmManager:team.roster.agents.length===0,
    folder:project, notice:"Review this file.",
    members:["Draft builder","Draft reviewer"].map(name=>({
      name,role:name,instructions:"Review only",initialModel:"fixture/model",permission:"read-only",folder:"",
    })),
  };
  const result = await invoke("ApplyTeamTemplate",[request]);
  assert.equal(result.outcome,"applied");
  assert.equal((await invoke("ApplyTeamTemplate",[request])).targetId,result.targetId,"a retry must not create a second group");
  const updated = await invoke("GetTeam");
  assert.equal(updated.roster.agents.length,team.roster.agents.length+2);
  assert.equal(updated.roster.groups.length,team.roster.groups.length+1);
  const group = updated.roster.groups.find(item=>item.id===result.targetId);
  assert.equal(group.admin,group.members[1]);
  assert.ok(updated.roster.agents.filter(member=>group.members.includes(member.id)).every(member=>member.permission==="read-only"));
  assert.equal(updated.seats.length,team.seats.length);
  record("native template is atomic, idempotent and starts no agent work");

  const tab = await invoke("EnsureBlankSurface", ["project", project]);
  await invoke("SetActiveTab",[tab.id]);
  const ref = tab.session;
  assert.ok(ref?.sessionId,"project tab has a formal session identity");
  const initial = await invoke("GetSessionComposerState",[ref]);
  const state = await invoke("SaveSessionComposerState",[{ref,expectedRevision:initial.revision,contentVersion:1,
    contentJson:JSON.stringify({text:"An earlier project draft",workspaceRefs:[{path:file}]}),acknowledgeHistory:true}]);
  assert.equal(state.conflict,false);
  // Navigation was deliberately done through RPC. Hydrate the renderer from the service.
  await page.reload();
  const input = () => page.locator("textarea.composer__input:not([aria-hidden=true])");
  const chat = () => page.locator(".team-chat textarea");
  const mention = () => page.locator(".team-chat").getByRole("checkbox",{name:"Draft reviewer",exact:true});
  const openGroup = () => page.locator(".team-sidebar__row").getByText("Draft review",{exact:true}).click();
  const back = () => page.locator(".team-topic-actions button").first().click();
  async function waitInput(field,text) {
    await field.waitFor();
    await waitForSmokeCondition(async()=>await field.isEditable() && await field.inputValue()===text);
  }
  async function checkProject() {
    await waitInput(input(),"New project draft");
    await page.locator(".composer-context__item--workspace").filter({hasText:"checklist.md"}).waitFor();
    await page.locator(".composer-context__item--image, .composer-context__item--attachment").first().waitFor();
    assert.equal(await page.locator(".team-chat textarea").count(),0);
  }
  await waitInput(input(),"An earlier project draft");
  await input().fill("New project draft");
  await input().evaluate((field,png)=>{
    const contents = Uint8Array.from(atob(png),char=>char.charCodeAt(0));
    const files = new DataTransfer();
    files.items.add(new File([contents],"draft.png",{type:"image/png"}));
    field.dispatchEvent(new ClipboardEvent("paste",{bubbles:true,cancelable:true,clipboardData:files}));
  },pixel);
  await checkProject();
  await openGroup();
  await waitInput(chat(),"");
  assert.equal(await page.locator(".composer-context__item").count(),0,"project cards do not enter a group");
  await chat().fill("New group draft");
  await mention().check();
  await back();
  await checkProject();
  await openGroup();
  await waitInput(chat(),"New group draft");
  assert.equal(await mention().isChecked(),true);
  await chat().fill("Last edit before exit");
  page = await restart();
  const restored = JSON.parse((await invoke("GetSessionComposerState",[ref])).contentJson);
  assert.equal(restored.text,"New project draft");
  assert.equal(restored.attachments.length,1);
  assert.equal(restored.workspaceRefs[0].path,file);
  const {draft} = await invoke("ReadTeamGroupDraft",[group.id]);
  assert.equal(draft.text,"Last edit before exit");
  assert.deepEqual(draft.mentions,[group.admin]);
  assert.equal(draft.everyone,false);
  assert.ok(draft.requestId);
  if (!await chat().isVisible()) await openGroup();
  await waitInput(chat(),draft.text);
  assert.equal(await mention().isChecked(),true);
  await capture?.(page,"group-restored");
  await back();
  await checkProject();
  await capture?.(page,"project-restored");
  record("packaged restart preserves separate project text, image, file reference, group text and named recipient");
}
