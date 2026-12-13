import type { ApplyTeamTemplateRequest, TeamRosterView } from "../generated/desktopContract.generated";
import type { TeamSettingsKey, useTeamT } from "./teamSettings.i18n";

type TeamRole =
  "PM" | "Developer" | "QA" | "Implementer" | "Reviewer" | "Interaction" | "Frontend" | "Researcher" | "Analyst" | "Editor";
type Template = {
  name: TeamSettingsKey;
  task: TeamSettingsKey;
  example: TeamSettingsKey;
  roles: readonly TeamRole[];
  lead: number;
};

export const teamTemplates = {
  software: {
    name: "team.templateSoftware",
    task: "team.templateSoftwareTask",
    example: "team.templateSoftwareExample",
    roles: ["PM", "Developer", "QA"],
    lead: 0,
  },
  review: {
    name: "team.templateReview",
    task: "team.templateReviewTask",
    example: "team.templateReviewExample",
    roles: ["Implementer", "Reviewer"],
    lead: 1,
  },
  design: {
    name: "team.templateDesign",
    task: "team.templateDesignTask",
    example: "team.templateDesignExample",
    roles: ["PM", "Interaction", "Frontend"],
    lead: 0,
  },
  research: {
    name: "team.templateResearch",
    task: "team.templateResearchTask",
    example: "team.templateResearchExample",
    roles: ["Researcher", "Analyst", "Editor"],
    lead: 0,
  },
} as const satisfies Record<string, Template>;

export type TeamTemplateID = keyof typeof teamTemplates;
export type TeamTemplateDraft = Omit<ApplyTeamTemplateRequest, "requestId">;
export const teamTemplateIDs = Object.keys(teamTemplates) as TeamTemplateID[];

function unique(base: string, taken: readonly { name?: string }[]) {
  const used = new Set(taken.map((m) => m.name?.toLowerCase()));
  let candidate = base;
  for (let i = 2; used.has(candidate.toLowerCase()); ++i) candidate = base + " " + i;
  return candidate;
}

export function makeTemplateDraft(
  id: TeamTemplateID,
  roster: TeamRosterView,
  t: ReturnType<typeof useTeamT>,
): TeamTemplateDraft {
  const source = teamTemplates[id];
  return {
    expectedRevision: roster.revision,
    template: id,
    name: unique(t(source.name), roster.groups),
    mode: "admin",
    adminIndex: source.lead,
    confirmManager: false,
    folder: "",
    notice: t(source.task),
    members: source.roles.map((role) => {
      const name = t(`team.role${role}`);
      return {
        name: unique(name, roster.agents),
        role: name,
        instructions: t(`team.task${role}`),
        permission: "read-only",
        folder: "",
        initialModel: "",
      };
    }),
  };
}

export function templateProblems(draft: TeamTemplateDraft, roster: TeamRosterView) {
  const normalize = (name: string) => name.trim().toLowerCase();
  const groupName = normalize(draft.name);
  const duplicateGroup = roster.groups.some((g) => normalize(g.name ?? "") === groupName);
  const names = draft.members.map((m) => normalize(m.name));
  const taken = new Set(roster.agents.map((a) => normalize(a.name)));
  const members = draft.members.map((m, i) => {
    if (!names[i]) return "team.nameRequired" as const;
    if (taken.has(names[i]) || names.indexOf(names[i]) !== names.lastIndexOf(names[i]))
      return "team.duplicateAgent" as const;
    if (!m.role.trim()) return "team.templateRoleRequired" as const;
    return null;
  });
  const capacity = roster.agents.length + draft.members.length > 32 || roster.groups.length >= 16;
  return { duplicateGroup, members, capacity, invalid: capacity || !groupName || duplicateGroup || members.some(Boolean) };
}
