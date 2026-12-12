import { Settings } from "lucide-react";
import { TeamAvatar } from "./TeamAvatar";
import { useT } from "../lib/i18n";
import type { Item } from "../lib/useController";
import "./TeamPrivateIdentity.css";

export type TeamPrivateIdentity = NonNullable<Item["speaker"]> & { onManage: () => void; onActivity?:()=>void; pending?:number; groupLabel?:string };

export function TeamPrivateHeader({ member }: { member: TeamPrivateIdentity }) {
  const t = useT();
  return <div className="team-private-header">
    <TeamAvatar name={member.name} icon={member.glyph} image={member.image} color={member.color} />
    <strong>{member.name}</strong><span>{member.groupLabel??t("team.privateChat")}</span>
    {member.onActivity&&<button type="button" className="chip" onClick={member.onActivity}>{member.pending?t("team.activityPending",{count:member.pending}):t("team.tabActivity")}</button>}
    <button type="button" className="chip" onClick={member.onManage} aria-label={t("team.memberSettings")}>
      <Settings size={14} /><span>{t("team.memberSettings")}</span>
    </button>
  </div>;
}
