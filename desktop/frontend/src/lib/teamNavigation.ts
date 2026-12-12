export type TeamChatTarget = { kind: "agent" | "group"; id: string };
export type TeamSection = "roster" | "activity" | "memory" | "schedules" | "secrets" | "usage";
export type TeamDestination = TeamChatTarget | { kind: "section"; section: TeamSection; recordId?: string };
export type TeamFocus = { target: "team"; requestId: number; destination: TeamDestination };
export type OpenTeamChat = (target: TeamChatTarget) => void;
