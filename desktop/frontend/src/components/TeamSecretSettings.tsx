import { useEffect, useState } from "react";
import type { SaveTeamSecretRequest, TeamSecretMetadata, TeamSecretRequest, TeamView } from "../generated/desktopContract.generated";
import { app } from "../lib/bridge";
import { useT } from "../lib/i18n";
import { notifyTeamChanged } from "../lib/useTeam";
import { useTeamSecrets } from "../lib/useTeamSecrets";
import { useTeamOperation } from "../lib/useTeamOperation";
import { SettingsFeedback, useSettingsDraft } from "./SettingsExperience";
import { SettingsField, SettingsSection } from "./SettingsForm";
import { useTeamCardFocus } from "./useTeamCardFocus";
import { InlineConfirmButton } from "./InlineConfirmButton";

export function TeamSecretSettings({team,recordId}:{team:TeamView;recordId?:string}){
  const t=useT(),secrets=useTeamSecrets(),operation=useTeamOperation();
  const [editing,setEditing]=useState<{secret:TeamSecretMetadata;request?:TeamSecretRequest;revision:number;rosterRevision:number}|null>(null);
  const [saved,setSaved]=useState("");
  const view=secrets.view?.available&&!secrets.error?secrets.view:null;
  const focus=useTeamCardFocus(recordId,!!view&&!editing);
  const begin=(secret:TeamSecretMetadata,request?:TeamSecretRequest)=>{setSaved("");operation.clearError();if(view)setEditing({secret,request,revision:view.revision,rosterRevision:view.rosterRevision});};
  const done=async()=>{await secrets.reload();setSaved("");setEditing(null);notifyTeamChanged();};
  const savedSecret=async(name?:string)=>{
    await done();
    if(name){setSaved(name);focus.focus(name);}
  };
  const remove=(secret:TeamSecretMetadata)=>view&&operation.run({name:secret.name,revision:view.revision},requestId=>app.SaveTeamSecret({expectedRevision:view.revision,expectedRosterRevision:view.rosterRevision,requestId,operation:"delete",name:secret.name,purpose:"",value:"",agents:[],secretRequestId:"",confirmForget:false}),done);
  return <SettingsSection title={t("team.secrets")}>
    <SettingsFeedback kind="info">
      <strong>{t("team.secretStorageTitle")}</strong>
      <div>{t("team.secretStorageHint")}</div>
    </SettingsFeedback>
    {!secrets.view&&!secrets.error&&<SettingsFeedback kind="loading"/>}
    {((secrets.view&&!secrets.view.available)||secrets.error)&&<SettingsFeedback kind="error" onRetry={()=>void secrets.reload()}>{t("team.secretsUnavailable")}</SettingsFeedback>}
    {focus.missing&&<SettingsFeedback kind="info">{t("team.secretRequestUnavailable")}</SettingsFeedback>}
    {view&&view.pendingCleanup>0&&<SettingsFeedback kind="info">{t("team.secretCleanupPending")}</SettingsFeedback>}
    {operation.error&&<SettingsFeedback kind="error" onRetry={()=>{operation.clearError();void secrets.reload();}}>{operation.error==="conflict"?t("team.conflict"):t("team.secretFailed")}</SettingsFeedback>}
    {editing?<TeamSecretEditor key={`${editing.secret.name}:${editing.revision}`} initial={editing.secret} request={editing.request} revision={editing.revision} rosterRevision={editing.rosterRevision} team={view?team:{...team,writable:false}} onSaved={savedSecret} onCancel={()=>setEditing(null)}/>:view&&<>
      <button className="btn btn--small" type="button" disabled={!team.writable} onClick={()=>begin({name:"",purpose:"",agents:[],updatedAt:new Date().toISOString()})}>{t("team.secretAdd")}</button>
      {view.requests.map(request=><article className="cap-skill-card" key={request.id} {...focus.props(request.id)}><h3>{request.name}</h3><p>{team.roster.agents.find(a=>a.id===request.agent)?.name??request.agent} · {request.purpose}</p><button className="btn" type="button" disabled={!team.writable} onClick={()=>begin({name:request.name,purpose:request.purpose,agents:[request.agent],updatedAt:request.at},request)}>{t("team.secretRespond")}</button></article>)}
      {view.secrets.map(secret=><article className="cap-skill-card" key={secret.name} {...focus.props(secret.name)}><h3>{secret.name}</h3>
        {saved===secret.name&&<SettingsFeedback kind="success">{t("settings.changesSaved")}</SettingsFeedback>}<p>{secret.purpose}</p><p>{secret.agents.map(id=>team.roster.agents.find(a=>a.id===id)?.name??id).join(", ")||t("team.secretNobody")}</p><div className="agent-preset-row__actions"><button className="btn" type="button" disabled={!team.writable} onClick={()=>begin(secret)}>{t("common.edit")}</button><InlineConfirmButton label={t("common.delete")} confirmLabel={t("common.delete")} cancelLabel={t("common.cancel")} danger disabled={!team.writable||operation.busy} onConfirm={async()=>{await remove(secret);}}/></div></article>)}
      {view.retiredCount>0&&<InlineConfirmButton label={t("team.secretForget")} confirmLabel={t("team.secretForgetConfirm")} cancelLabel={t("common.cancel")} danger disabled={!team.writable||operation.busy} onConfirm={async()=>{await operation.run({revision:view.revision,forget:true},requestId=>app.SaveTeamSecret({expectedRevision:view.revision,expectedRosterRevision:view.rosterRevision,requestId,operation:"forget_retired",name:"",purpose:"",value:"",agents:[],secretRequestId:"",confirmForget:true}),done);}}/>}
    </>}
  </SettingsSection>;
}

export function TeamSecretRequestCards({tabID,onManage}:{tabID:string;onManage:(recordId:string)=>void}){
  const t=useT(),secrets=useTeamSecrets();
  const [agent,setAgent]=useState("");
  useEffect(()=>{let active=true;setAgent("");void app.TeamSecretSeatForTab(tabID).then(seat=>{if(active&&!seat.groupId)setAgent(seat.agentId);},()=>{});return()=>{active=false;};},[tabID]);
  if(!agent||!secrets.view?.available)return null;
  const requests=secrets.view.requests.filter(request=>request.agent===agent);
  return requests.length?<aside aria-label={t("team.secretRequests")}>{requests.map(request=><article className="cap-skill-card" key={request.id}><h3>{request.name}</h3><p>{request.purpose}</p><button className="btn" type="button" onClick={()=>onManage(request.id)}>{t("team.secretRespond")}</button></article>)}</aside>:null;
}

function TeamSecretEditor({initial,request,revision,rosterRevision,team,onSaved,onCancel}:{initial:TeamSecretMetadata;request?:TeamSecretRequest;revision:number;rosterRevision:number;team:TeamView;onSaved:(name?:string)=>Promise<void>;onCancel:()=>void}){
  const t=useT(),operation=useTeamOperation();
  const [draft,setDraft]=useState(initial),[value,setValue]=useState("");
  const existing=initial.name!==""&&!request;
  const authorized=draft.agents.map(id=>team.roster.agents.find(member=>member.id===id)?.name??t("team.activityOther"));
  const valid=/^[A-Z][A-Z0-9_]{0,39}$/.test(draft.name)&&(value.length>=4||(!value&&existing));
  const canSave=team.writable&&valid&&operation.error!=="conflict";
  const dirty=value!==""||JSON.stringify(draft)!==JSON.stringify(initial);
  const submit=(decline=false)=>{
    const input:Omit<SaveTeamSecretRequest,"requestId">={expectedRevision:revision,expectedRosterRevision:rosterRevision,operation:decline?"decline":value?"save":"authorize",name:draft.name,purpose:draft.purpose,value:decline?"":value,agents:draft.agents,secretRequestId:request?.id??"",confirmForget:false};
    return operation.run(input,requestId=>app.SaveTeamSecret({...input,requestId}),async()=>{setValue("");await onSaved(decline?undefined:draft.name);});
  };
  const guard=useSettingsDraft({label:t("team.secrets"),order:5,dirty,busy:operation.busy,canSave,save:()=>submit(),discard:()=>{setDraft(initial);setValue("");}});
  return <form aria-busy={operation.busy} onSubmit={e=>{e.preventDefault();if(canSave&&!operation.busy)void submit();}} autoComplete="off">
    {operation.error&&<SettingsFeedback kind="error">{operation.error==="conflict"?t("team.conflict"):t("team.secretFailed")}</SettingsFeedback>}
    <SettingsField label={t("team.secretName")} hint={!initial.name?t("team.secretNameHint"):undefined}><input className="mem-input" autoFocus={!initial.name} value={draft.name} disabled={operation.busy||!team.writable} readOnly={Boolean(initial.name)} maxLength={40} aria-invalid={!!draft.name&&!/^[A-Z][A-Z0-9_]{0,39}$/.test(draft.name)} onChange={e=>setDraft({...draft,name:e.target.value.toUpperCase()})}/></SettingsField>
    <SettingsField label={t("team.secretPurpose")}><input className="mem-input set-grow" value={draft.purpose} disabled={operation.busy||!team.writable} maxLength={200} onChange={e=>setDraft({...draft,purpose:e.target.value})}/></SettingsField>
    <SettingsField label={t("team.secretValue")} hint={t(existing?"team.secretValueHint":"team.secretValueNew")}><input className="mem-input set-grow" type="password" autoComplete="new-password" value={value} disabled={operation.busy||!team.writable} minLength={4} maxLength={16384} onChange={e=>setValue(e.target.value)}/></SettingsField>
    <SettingsField label={t("team.secretMembers")} hint={t("team.secretMembersHint")}><div>{team.roster.agents.map(member=><label className="agent-preset-modes__option" key={member.id}><input type="checkbox" checked={draft.agents.includes(member.id)} disabled={operation.busy||!team.writable} onChange={e=>setDraft({...draft,agents:e.target.checked?[...draft.agents,member.id]:draft.agents.filter(id=>id!==member.id)})}/>{member.name}</label>)}</div></SettingsField>
    <p role="status" className="team-settings__preview">
      {authorized.length?t("team.secretGrantPreview",{names:authorized.join(" · ")}):t("team.secretNobody")}
    </p>
    <div className="settings-save-bar"><button className="btn" type="button" disabled={operation.busy} onClick={()=>guard.leave(onCancel)}>{t("common.cancel")}</button>{request&&<button className="btn" type="button" disabled={!team.writable||operation.busy||operation.error==="conflict"} onClick={()=>void submit(true)}>{t("team.secretDecline")}</button>}<button className="btn btn--primary" disabled={!canSave||operation.busy}>{t("common.save")}</button></div>
  </form>;
}
