import { test } from "node:test";
import assert from "node:assert/strict";
import { makeMockTeamBindings } from "../lib/teamMock";
import { teamSettingsEn, teamSettingsZh, type useTeamT } from "../lib/teamSettings.i18n";
import { makeTemplateDraft, teamTemplateIDs, templateProblems } from "../lib/teamTemplates";

function emptyTeam() {
  return makeMockTeamBindings({
    presets: async () => ({ current: "default", locked: false, presets: [], problems: [] }),
    createSession: async () => { throw Error("templates must not open sessions"); },
  });
}

test("localized Team template drafts are independent, least privileged and start no sessions", async () => {
  for (const dict of [teamSettingsEn, teamSettingsZh]) {
    const translate = ((key: keyof typeof dict) => dict[key]) as ReturnType<typeof useTeamT>;
    for (const kind of teamTemplateIDs) {
      const host = emptyTeam(), roster = (await host.GetTeam()).roster;
      const draft = makeTemplateDraft(kind, roster, translate);
      assert.equal(draft.members.length, kind === "review" ? 2 : 3);
      assert.ok(draft.members.every(m => m.name && m.instructions && m.permission === "read-only" && !m.initialModel && !m.folder));
      assert.equal(draft.mode, "admin");
      assert.equal(draft.confirmManager, false);
      const request = { ...draft, requestId: "template-request" };
      assert.equal((await host.ApplyTeamTemplate(request)).outcome, "rejected");
      assert.equal((await host.GetTeam()).roster.revision, 0);
      request.confirmManager = true;
      const result = await host.ApplyTeamTemplate(request);
      assert.equal(result.outcome, "applied");
      assert.deepEqual(result.view.seats, []);
      assert.equal(result.view.roster.revision, 1);
      assert.equal(result.view.roster.agents.filter(m => m.main).length, 1);
      assert.equal(result.view.roster.groups[0].admin, result.view.roster.agents[draft.adminIndex].id);
      assert.equal((await host.ApplyTeamTemplate(request)).targetId, result.targetId);
      const more = makeTemplateDraft(kind, result.view.roster, translate);
      assert.equal(templateProblems(more, result.view.roster).invalid, false);
      assert.ok(more.members.every(m => !draft.members.some(other => m.name === other.name)));
      more.members[1].name = "  "+more.members[0].name.toLowerCase();
      assert.equal(templateProblems(more, result.view.roster).members[0], "team.duplicateAgent");
      assert.equal(templateProblems(more, result.view.roster).members[1], "team.duplicateAgent");
    }
  }
});

test("Team settings locale keys and placeholders match", () => {
  assert.deepEqual(Object.keys(teamSettingsEn).sort(), Object.keys(teamSettingsZh).sort());
  for (const k of Object.keys(teamSettingsEn) as (keyof typeof teamSettingsEn)[]) {
    const placeholders = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort();
    assert.deepEqual(placeholders(teamSettingsEn[k]), placeholders(teamSettingsZh[k]), k);
  }
});
