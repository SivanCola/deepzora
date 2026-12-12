import { useMemo } from "react";
import { useTeam } from "./useTeam";
import type { Item } from "./useController";

// The caller supplies the displayed transcript's host-owned seat identity.
// Sidebar selection and a pending navigation never change its speaker.
export function useTeamSpeaker(agentID?:string):Item["speaker"] {
  return useTeamSeat(agentID).speaker;
}

export function useTeamSeat(agentID?:string,groupID?:string) {
  const team=useTeam(Boolean(agentID||groupID));
  const member=[...(team.view?.roster.agents??[]),...(team.view?.roster.retiredAgents??[])].find(member=>member.id===agentID);
  const id=member?.id,name=member?.name,glyph=member?.avatar.glyph,image=member?.avatar.image,color=member?.avatar.color;
  const speaker=useMemo(()=>id?{id,name:name??id,glyph,image,color}:undefined,[id,name,glyph,image,color]);
  return {speaker,...team};
}
