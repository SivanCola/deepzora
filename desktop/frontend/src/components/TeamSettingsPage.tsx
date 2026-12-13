import { TeamTemplates } from "./TeamTemplates";
import { CopyButton } from "./CopyButton";
import { TeamDirectoryField } from "./TeamDirectoryField";
import { useTeamT } from "../lib/teamSettings.i18n";
import { useTeamSave } from "../lib/useTeamSave";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import "./AgentPresets.css";
import "./Team.css";
import type { OpenTeamChat, TeamChatTarget, TeamFocus, TeamSection } from "../lib/teamNavigation";
import { useTeamCardFocus } from "./useTeamCardFocus";
import { SettingsOptions } from "./SettingsOptions";
import { removedFromGroups, TeamGroupChanges, TeamMemberRemoval, TeamRejoin } from "./TeamMembership";
import { TeamEditorActions, useRosterName, type NamedTarget } from "./TeamRosterFields";
import { TeamActivitySettings } from "./TeamActivitySettings";
import { ArrowUp, ArrowDown, BookOpen, Plus, RefreshCw } from "lucide-react";
import type { TeamAgentView as Agent, Group, TeamAgentSettings, TeamGroupSettings, TeamMutationResult, TeamPresetDefinition } from "../generated/desktopContract.generated";
import { normalizeToolApprovalMode, type ModelInfo } from "../lib/types";
import { fullAccessProjectConfirmationKey } from "../lib/fullAccessConfirmation";
import { app } from "../lib/bridge";
import { useT } from "../lib/i18n";
import { notifyTeamChanged, useTeam } from "../lib/useTeam";
import { memberSettings } from "../lib/teamAgentSettings";
import { useAgentPresets } from "../lib/useAgentPresets";
import { TeamAvatar } from "./TeamAvatar";
import { AgentPresetIconPicker } from "./AgentPresetIconPicker";
import { AgentPresetEditor, type AgentPresetDraft } from "./AgentPresetEditor";
import { SettingsField, SettingsSection } from "./SettingsForm";
import { SettingsSelect } from "./SettingsSelect";
import { InlineConfirmButton } from "./InlineConfirmButton";
import { PermissionPresetChoice } from "./PermissionPresetChoice";
import { TeamMemorySettings } from "./TeamMemorySettings";
import { TeamScheduleSettings } from "./TeamScheduleSettings";
import { TeamSecretSettings } from "./TeamSecretSettings";
import { TeamUsageSettings } from "./TeamUsageSettings";
import { BotChannelsSettingsPage } from "./BotChannelsSettingsPage";
import { useBotText } from "../lib/botChannels";
import { SettingsFeedback, SettingsSubpageHeader, useSettingsDraft, useSettingsExperience } from "./SettingsExperience";

const TeamGuide = lazy(() => import("./TeamGuide"));

type Editor = { kind: "guide" } | { kind: "template" } | { kind:"agent"; member?:Agent; revision:number; requiredMain:boolean } | { kind:"group"; group?:Group; revision:number; joining?:string };
const groupSettings=(g?:Group):TeamGroupSettings=>({name:g?.name??"",notice:g?.notice??"",members:g?.members??[],admin:g?.admin??"",mode:g?.mode??"everyone",relayLimit:g ? g.relayLimit ?? 0 : 20,folder:g?.folder??"",pinned:g?.pinned??false,hidden:g?.hidden??false,archived:g?.archived??false});
const presetCopy=(p:Omit<AgentPresetDraft,"scope">):TeamPresetDefinition=>({id:p.id,name:p.name,description:p.description,body:p.body,icon:p.icon??"",iconImage:p.iconImage??"",iconColor:p.iconColor??"",keepCoding:p.keepCoding,complete:p.complete,includeRuntimeContext:p.includeRuntimeContext,restrictTools:p.tools!==null,tools:p.tools??[]});

const sections = {
  roster:"team.tabRoster", activity:"team.tabActivity", memory:"team.tabMemory",
  schedules:"team.tabSchedules", secrets:"team.tabSecrets", usage:"team.tabUsage",
} as const;

export function TeamSettingsPage({tabId,workspaceKey,focus,onOpenChat}:{
  tabId:string; workspaceKey:string; focus?:TeamFocus; onOpenChat?:OpenTeamChat;
}) {
  const t=useTeamT();
  const team=useTeam();
  const {requestLeave}=useSettingsExperience();
  const [editor,setEditor]=useState<Editor|null>(null);
  const [section,setSection]=useState<TeamSection>("roster");
  const [recordId,setRecordId]=useState<string>();
  const cards=useTeamCardFocus(undefined,!!team.view&&!team.loading&&!editor&&section==="roster");
  const handledFocus=useRef<number|undefined>(undefined);
  const roster=team.view?.roster;
  const managers=roster?.agents.filter(a=>a.main).length??0;
  const openChat:OpenTeamChat|undefined=onOpenChat?target=>requestLeave(()=>onOpenChat(target)):undefined;
  const showEditor=(target:TeamChatTarget)=>{
    if(!roster)return;
    setNotice("");setActionError("");operation.clearError();setSection("roster");cards.focus(undefined);setRecordId(undefined);
    const revision=roster.revision;
    if(target.kind==="agent"){
      const member=roster.agents.find(a=>a.id===target.id);
      if(!target.id||member){
        const requiredMain=!roster.agents.length||Boolean(member?.main&&managers===1);
        setEditor({kind:"agent",member,revision,requiredMain});
        return;
      }
    }else{
      const group=roster.groups.find(g=>g.id===target.id);
      if(!target.id||group){setEditor({kind:"group",group,revision});return;}
    }
    setEditor(null);setActionError(t("team.targetGone"));
  };
  const edit=(kind:TeamChatTarget["kind"],id="")=>requestLeave(()=>showEditor({kind,id}));
  useEffect(()=>{
    if(!focus||!roster||focus.requestId===handledFocus.current)return;
    handledFocus.current=focus.requestId;
    // SettingsPanel has already resolved any leave prompt for this request.
    if(focus.destination.kind==="section"){
      setEditor(null);setSection(focus.destination.section);setRecordId(focus.destination.recordId);
    }else if(team.view?.writable)showEditor(focus.destination);
    else {setSection("roster");cards.focus(focus.destination.id);}
  },[focus,roster,team.view?.writable]);
  const [notice,setNotice]=useState("");
  const [savedId,setSavedId]=useState("");
  const [starter,setStarter]=useState<{id:string;example:string}>();
  const single = roster?.agents.length===1;
  const guide=()=>requestLeave(()=>{
    setNotice("");setActionError("");operation.clearError();cards.focus(undefined);
    setSection("roster");setEditor({kind:"guide"});
  });
  const templates=()=>requestLeave(()=>{
    setNotice("");setActionError("");operation.clearError();cards.focus(undefined);
    setSection("roster");setEditor({kind:"template"});
  });
  const [restoredId,setRestoredId]=useState("");
  const [changes,setChanges]=useState<ReturnType<typeof removedFromGroups>>([]);
  const confirmation=(id:string)=>notice&&savedId===id?<SettingsFeedback kind="success">{notice}</SettingsFeedback>:null;
  const [actionError,setActionError]=useState("");
  const [stopping,setStopping]=useState(false);
  const [failedTarget,setFailedTarget]=useState({agentId:"",groupId:""});
  const revision=team.view?.roster.revision??0;
  const finish=async(result:TeamMutationResult)=>{
    await team.reload();notifyTeamChanged();
    if(result.outcome!=="applied")return false;
    const saved=result.view.roster;
    const archived=saved.retiredAgents.find(member=>member.id===result.targetId&&member.archived);
    const restored=roster?.retiredAgents.some(member=>member.id===result.targetId&&member.archived);
    const target=archived??[...saved.agents,...saved.groups].find(row=>row.id===result.targetId);
    if(restored || !saved.agents.some(row=>row.id===restoredId)) setRestoredId(restored?result.targetId??"":"");
    setChanges(archived ? removedFromGroups(roster, saved, archived.id) : []);
    setEditor(null);
    setSavedId(target?.id??"");
    setNotice(target?.name?t(archived?"team.archivedSuccess":restored?"team.restoredSuccess":"team.memberSaved",{name:target.name}):t("team.saved"));
    if(target)cards.focus(target.id);
    return true;
  };
  const close=()=>{
    setEditor(null);
    const id=editor?.kind==="agent"?editor.member?.id:editor?.kind==="group"?editor.group?.id:undefined;
    if(id)cards.focus(id);
  };
  const operation=useTeamSave(finish);
  const select=(next:TeamSection)=>{
    if(next===section)return;
    requestLeave(()=>{
      setSection(next);setRecordId(undefined);setNotice("");setActionError("");operation.clearError();cards.focus(undefined);
    });
  };
  const reorder=(kind:"agents"|"groups",id:string,delta:number)=>{
    const roster=team.view?.roster;if(!roster)return;
    const agents=roster.agents.map(member=>member.id),groups=roster.groups.map(group=>group.id);
    const order=kind==="agents"?agents:groups,index=order.indexOf(id),next=index+delta;
    if(index<0||next<0||next>=order.length)return;
    [order[index],order[next]]=[order[next],order[index]];
    const value={agentIds:agents,groupIds:groups,expectedRevision:revision};
    void operation.save(value,requestId=>app.ReorderTeam({...value,requestId}));
  };
  const remove=(agentId:string,groupId:string)=>{setFailedTarget({agentId,groupId});return operation.save({agentId,groupId,revision},requestId=>app.DeleteTeamTarget({agentId,groupId,expectedRevision:revision,requestId}));};
  const archive=(agentId:string)=>{
    setFailedTarget({agentId,groupId:""});
    void operation.save({agentId,revision,action:"archive"},requestId=>
      app.ArchiveTeamAgent({agentId,groupId:"",expectedRevision:revision,requestId}));
  };
  const stopTarget=async()=>{
    if(stopping||!team.view?.writable)return;
    setStopping(true);
    try {
      setActionError("");
      for(const group of team.view?.roster.groups??[])if(group.id===failedTarget.groupId||group.members.includes(failedTarget.agentId))await app.StopTeamGroup(group.id);
      if(failedTarget.agentId)await app.StopTeamSeat(failedTarget.agentId,"");
      operation.clearError();setSavedId("");setNotice(t("team.stopRequested"));
      await team.reload();
    }catch(cause){setActionError(String(cause));}
    finally{setStopping(false);}
  };
  return <section className="team-settings" aria-label={t("settings.tab.team")} aria-busy={team.loading}>
    {!editor&&team.view&&<SettingsOptions className="team-settings__sections" layout="fill" aria-label={t("team.manage")}>
      {(Object.keys(sections) as TeamSection[]).map(key=><button key={key} aria-pressed={key===section} onClick={()=>select(key)}>{t(sections[key])}</button>)}
    </SettingsOptions>}
    {team.error&&<SettingsFeedback kind="error" onRetry={()=>void team.reload()}>{team.error}</SettingsFeedback>}
    {!team.view&&team.loading&&<SettingsFeedback kind="loading"/>}
    {notice&&!savedId&&<SettingsFeedback kind="success">{notice}</SettingsFeedback>}
    {actionError&&<SettingsFeedback kind="error">{actionError}</SettingsFeedback>}
    {operation.error&&<SettingsFeedback kind="error">{operation.error==="name_taken"?<span>{t("team.restoreDuplicate")}</span>:operation.error==="busy"?t("team.busy"):operation.error==="conflict"?t("team.conflict"):operation.error}</SettingsFeedback>}
    {operation.error==="busy"&&(failedTarget.agentId||failedTarget.groupId)&&<InlineConfirmButton label={t("team.stopTarget")} confirmLabel={t("team.confirmStop")} cancelLabel={t("common.cancel")} danger disabled={stopping||!team.view?.writable} onConfirm={stopTarget}/>}
    {team.view&&!team.view.writable&&<SettingsFeedback kind="info">{t("team.readOnly")}</SettingsFeedback>}
    {editor?.kind==="guide"?<Suspense fallback={<SettingsFeedback kind="loading"/>}>
      <TeamGuide writable={!!team.view?.writable} onBack={close} onTemplates={templates} onCreate={()=>edit("agent")}/>
    </Suspense>
    :editor?.kind==="template"&&roster?<TeamTemplates roster={roster} writable={!!team.view?.writable} onCancel={close}
      onSaved={async (result,example)=>{
        const applied=await finish(result);
        if(applied&&result.targetId){
          setStarter({id:result.targetId,example});
          const name=result.view.roster.groups.find(group=>group.id===result.targetId)?.name;
          setNotice(t("team.templateCreated",{name:name??""}));
        }
        return applied;
      }}/>
    :editor?.kind==="agent"?<TeamAgentEditor onGuide={guide} onTemplates={templates} records={roster?.agents??[]} writable={!!team.view?.writable} key={`${editor.member?.id??"new"}:${editor.revision}`} initial={{...memberSettings(editor.member),...(editor.requiredMain?{main:true}:{})}} requiredMain={editor.requiredMain} memberID={editor.member?.id??""} revision={editor.revision}
      tabId={tabId} workspaceKey={workspaceKey} onSaved={finish} onCancel={close} onReload={()=>edit("agent",editor.member?.id)}/>
    :editor?.kind==="group"?<TeamGroupEditor joining={editor.joining} records={roster?.groups??[]} writable={!!team.view?.writable} key={`${editor.group?.id??"new"}:${editor.revision}`} initial={groupSettings(editor.group)} groupID={editor.group?.id??""} revision={editor.revision}
      members={team.view?.roster.agents??[]} onSaved={finish} onCancel={close} onReload={()=>edit("group",editor.group?.id)}/>
    :team.view&&<>
      {section==="roster"&&<>
      <SettingsSection title={t("team.members")} description={t("team.navHint")} actions={<>
        <button className="btn btn--small" type="button" aria-label={t("summary.refresh")} disabled={team.loading} onClick={()=>void team.reload()}><RefreshCw size={14}/></button>
        <button className="btn btn--small" type="button" onClick={guide}><BookOpen size={14} aria-hidden="true"/>{t("team.guide")}</button>
        <button className="btn btn--small" type="button" disabled={!team.view.writable || operation.busy} onClick={templates}>{t("team.fromTemplate")}</button>
        {!single&&<button className="btn btn--small" type="button" disabled={!team.view.writable} onClick={()=>edit("agent")}><Plus size={14}/>{t("team.newAgent")}</button>}
      </>}>
        {!team.view.roster.agents.length&&<SettingsFeedback kind="empty">{t("team.empty")}</SettingsFeedback>}
        <div className="cap-skills">{team.view.roster.agents.map((member,index)=><article className="cap-skill-card agent-preset-row" key={member.id} {...cards.props(member.id)}>
          <div className="agent-preset-row__head"><TeamAvatar name={member.name} icon={member.avatar.glyph} color={member.avatar.color} image={member.avatar.image}/><h3>{member.name}</h3>{member.main&&<span className="cap-skill-badge">{t("team.main")}</span>}</div>
          <p className="cap-skill-card__desc">{member.role}</p>
          {confirmation(member.id)}
          {restoredId===member.id&&team.view?.writable&&!operation.busy&&<TeamRejoin memberId={member.id} roster={team.view.roster}
            onOpenChat={openChat} onReview={group=>requestLeave(()=>{
              setNotice("");operation.clearError();
              setEditor({kind:"group",group,revision,joining:member.id});
            })}/>}

          {team.view?.seats.some(seat=>seat.agentId===member.id&&seat.settingsPending)&&<p role="status">{t("team.pendingConfig")}</p>}
          <div className="agent-preset-row__actions">
            {openChat&&<button type="button" className={single?"btn btn--small btn--primary":"btn btn--small"} onClick={()=>openChat({kind:"agent",id:member.id})}>{t(single?"team.templateStarter":"team.openChat")}</button>}
            {single&&<button className="btn btn--small" type="button" disabled={!team.view?.writable||operation.busy} onClick={()=>edit("agent")}><Plus size={14}/>{t("team.templateSecond")}</button>}
            <button className="btn btn--small" type="button" disabled={!team.view?.writable||operation.busy} onClick={()=>edit("agent",member.id)}>{t("common.edit")}</button>
            {!single&&<><button className="btn btn--small" type="button" aria-label={t("team.moveUp",{name:member.name})} disabled={!team.view?.writable||operation.busy||index===0} onClick={()=>reorder("agents",member.id,-1)}><ArrowUp size={14}/></button>
            <button className="btn btn--small" type="button" aria-label={t("team.moveDown",{name:member.name})} disabled={!team.view?.writable||operation.busy||index===(team.view?.roster.agents.length??0)-1} onClick={()=>reorder("agents",member.id,1)}><ArrowDown size={14}/></button>
            <TeamMemberRemoval key={revision} member={member} groups={roster?.groups??[]}
              disabled={!team.view?.writable||operation.busy} onlyManager={!!member.main&&managers===1}
              onConfirm={action=>action==="archive"?archive(member.id):void remove(member.id,"")}/></>}
          </div>
        </article>)}</div>
      </SettingsSection>
      {team.view.roster.retiredAgents.some(member=>member.archived)&&<SettingsSection title={t("team.archivedMembers")} description={t("team.restoreMemberHint")}>
        {team.view.roster.retiredAgents.filter(member=>member.archived).map(member=>
          <article className="cap-skill-card" key={member.id} {...cards.props(member.id)}>
            <h3>{member.name}</h3>{confirmation(member.id)}
            {savedId===member.id&&notice&&<TeamGroupChanges changes={changes} onOpenChat={openChat}/>}
            <button className="btn btn--small" type="button" disabled={!team.view?.writable||operation.busy} onClick={()=>void operation.save({agentId:member.id,revision,action:"restore"},requestId=>app.RestoreTeamAgent({agentId:member.id,groupId:"",expectedRevision:revision,requestId}))}>{t("team.restoreMember")}</button>
          </article>)}
      </SettingsSection>}
      <SettingsSection title={t("team.groups")} description={team.view.roster.agents.length<2?<span id="team-min-members">{t("team.minMembers")}</span>:undefined}
        actions={<button className="btn btn--small" type="button" aria-describedby={team.view.roster.agents.length<2?"team-min-members":undefined} disabled={!team.view.writable||team.view.roster.agents.length<2} onClick={()=>edit("group")}><Plus size={14}/>{t("team.newGroup")}</button>}>
        <div className="cap-skills">{team.view.roster.groups.map((group,index)=><article className="cap-skill-card" key={group.id} {...cards.props(group.id)}><h3>{group.name}</h3>
          {confirmation(group.id)}
          {starter?.id===group.id&&savedId===group.id&&<div className="team-settings__preview team-template__example">
            <p><strong>{t("team.templateTask")}</strong><br/>{starter.example}</p>
            <CopyButton text={starter.example} className="btn btn--small" label={t("common.copy")}/>
          </div>}
          <p>{t("team.rosterStatus",{count:group.members.length,mode:t(group.mode==="admin"?"team.modeAdmin":"team.modeEveryone")})}
            {group.relayLimit!==20&&" · "+t(group.relayLimit?"team.relayFixed":"team.relayAutomatic",{count:group.relayLimit||3*group.members.length})}
          </p>
          {group.notice&&<p>{group.notice}</p>}
          <p>{group.members.map(id=>team.view?.roster.agents.find(a=>a.id===id)?.name??id).join(" · ")}</p>
          {group.archived&&<span>{t("team.archived")}</span>}<div className="agent-preset-row__actions">
          {openChat&&<button className={starter?.id===group.id?"btn btn--small btn--primary":"btn btn--small"} type="button" onClick={()=>openChat({kind:"group",id:group.id})}>{t(starter?.id===group.id?"team.templateGroupOpen":"team.openChat")}</button>}
          <button className="btn btn--small" type="button" disabled={!team.view?.writable||operation.busy} onClick={()=>edit("group",group.id)}>{t("common.edit")}</button>
          <button className="btn btn--small" type="button" aria-label={t("team.moveUp",{name:group.name??group.id})} disabled={!team.view?.writable||operation.busy||index===0} onClick={()=>reorder("groups",group.id,-1)}><ArrowUp size={14}/></button>
          <button className="btn btn--small" type="button" aria-label={t("team.moveDown",{name:group.name??group.id})} disabled={!team.view?.writable||operation.busy||index===(team.view?.roster.groups.length??0)-1} onClick={()=>reorder("groups",group.id,1)}><ArrowDown size={14}/></button>
          <InlineConfirmButton label={t("common.delete")} confirmLabel={t("team.confirmDelete",{name:group.name??group.id})} cancelLabel={t("common.cancel")} disabled={!team.view?.writable||operation.busy} danger onConfirm={async()=>{await remove("",group.id);}}/></div>
        </article>)}</div>
      </SettingsSection>
      </>}
      {section==="activity"&&<TeamActivitySettings team={team.view} onOpenChat={openChat} reload={team.reload} recordId={recordId}/>}
      {section==="memory"&&<TeamMemorySettings team={team.view} reload={team.reload}/>}
      {section==="schedules"&&<TeamScheduleSettings team={team.view} onOpenChat={openChat} recordId={recordId}/>}
      {section==="secrets"&&<TeamSecretSettings team={team.view} recordId={recordId}/>}
      {section==="usage"&&<TeamUsageSettings team={team.view}/>}

    </>}
  </section>;
}

function TeamCheck({label,checked,disabled,onChange}:{label:string;checked:boolean;disabled:boolean;onChange:(value:boolean)=>void}) {
  return <label className="agent-preset-modes__option"><input type="checkbox" checked={checked} disabled={disabled} onChange={e=>onChange(e.target.checked)}/><span>{label}</span></label>;
}

function TeamAgentEditor({onGuide,onTemplates,records,writable,initial,memberID,requiredMain,revision,tabId,workspaceKey,onSaved,onCancel,onReload}:{onGuide:()=>void;onTemplates:()=>void;records:NamedTarget[];writable:boolean;initial:TeamAgentSettings;memberID:string;requiredMain:boolean;revision:number;tabId:string;workspaceKey:string;onSaved:(result:TeamMutationResult)=>Promise<boolean>;onCancel:()=>void;onReload:()=>void}) {
  const t=useTeamT();
  const bt=useBotText();
  const [draft,setDraft]=useState(initial);
  const [presetID,setPresetID]=useState<string|undefined>();
  const [editingPreset,setEditingPreset]=useState(false);
  const [editingIcon,setEditingIcon]=useState(false);
  const [channelsOpen,setChannelsOpen]=useState(false);
  const [models,setModels]=useState<ModelInfo[]>([]);
  const [modelError,setModelError]=useState<string|null>(null);
  const presets=useAgentPresets(tabId,workspaceKey);
  const operation=useTeamSave(onSaved);
  const patch=(next:Partial<TeamAgentSettings>)=>setDraft(previous=>({...previous,...next}));
  const dirty=editingIcon||JSON.stringify(draft)!==JSON.stringify(initial)||presetID!==undefined;
  const name=useRosterName("agent",memberID,records,draft.name,value=>patch({name:value}),operation);
  const invalid=!writable||!!name.error||!draft.name.trim()||Array.from(draft.name).length>40||editingIcon||operation.error==="conflict";
  const submit=()=>operation.save(draft,requestId=>app.SaveTeamAgent({id:memberID,expectedRevision:revision,requestId,settings:{...draft,name:draft.name.trim()}}));
  const guard=useSettingsDraft({label:t("team.members"),order:1,dirty,busy:operation.busy,canSave:!invalid,save:submit,discard:()=>{setDraft(initial);setPresetID(undefined);}});
  useEffect(()=>{let current=true;void app.Models().then(list=>{if(current)setModels(list);},cause=>{if(current)setModelError(String(cause));});return()=>{current=false;};},[]);
  if(channelsOpen) return <><SettingsSubpageHeader title={`${draft.name} · ${bt.channelsSection}`} description={bt.memberHint} onBack={()=>setChannelsOpen(false)}/><BotChannelsSettingsPage memberId={memberID}/></>;
  if(editingPreset) {
    const p=draft.preset;
    const snapshot:AgentPresetDraft={id:p?.id&&p.id!=="default"?p.id:"team-member",name:p?.name||draft.name,description:p?.description??"",icon:p?.icon??"",iconImage:p?.iconImage??"",iconColor:p?.iconColor??"",body:p?.body??"",keepCoding:p?.keepCoding??true,complete:p?.complete??false,includeRuntimeContext:p?.includeRuntimeContext??true,tools:p?.restrictTools?p.tools:null,scope:"user"};
    return <AgentPresetEditor initial={snapshot} editing presets={presets.view?.presets??[]} busy={operation.busy} onCancel={()=>setEditingPreset(false)} onSave={async value=>{patch({preset:presetCopy(value)});setPresetID(undefined);setEditingPreset(false);return true;}}/>;
  }
  return <><form className="team-settings__member-editor" onSubmit={event=>{event.preventDefault();if(name.error)name.focus();else if(dirty&&!invalid&&!operation.busy)void submit();}}>
    <SettingsSubpageHeader title={memberID?draft.name:t("team.newAgent")} description={t("team.createHint")} onBack={onCancel}
      actions={!memberID&&<>
        <button type="button" className="btn btn--small" disabled={operation.busy} onClick={onGuide}>{t("team.guide")}</button>
        <button type="button" className="btn btn--small" disabled={operation.busy||!writable} onClick={onTemplates}>{t("team.fromTemplate")}</button>
      </>}/>
    {(presets.error||modelError)&&<SettingsFeedback kind="error">{presets.error||modelError}</SettingsFeedback>}
    <SettingsSection>
      <div className="team-settings__member-fields">
        {name.field}
        <SettingsField label={t("team.role")} stacked><input className="mem-input set-grow" placeholder={t("team.roleExample")} maxLength={24} value={draft.role} disabled={operation.busy} onChange={e=>patch({role:e.target.value})}/></SettingsField>
      </div>
      <SettingsField label={t("team.instructions")} stacked><textarea className="mem-textarea" rows={3} placeholder={t("team.instructionsExample")} maxLength={8000} value={draft.instructions} disabled={operation.busy} onChange={e=>patch({instructions:e.target.value})}/></SettingsField>
      <div className="team-settings__member-options">
      <details className="team-settings__options">
        <summary>{t("team.avatarOptions")}</summary>
        <SettingsField label={t("agentPresets.icon")}><AgentPresetIconPicker icon={draft.avatar.glyph} color={draft.avatar.color} image={draft.avatar.image} disabled={operation.busy} onEditingChange={setEditingIcon} onChange={(glyph,image,color)=>patch({avatar:{glyph,image,color}})}/></SettingsField>
      </details>
      <details className="team-settings__options">
        <summary>{t("team.advancedMember")}</summary>
      <SettingsField label={t("team.preset")} hint={t("team.presetHint")}><SettingsSelect value={presetID??""} disabled={operation.busy} onValueChange={id=>{setPresetID(id||undefined);const p=presets.view?.presets.find(p=>p.id===id);if(p)patch({preset:presetCopy(p),avatar:{glyph:p.icon,color:p.iconColor,image:p.iconImage}});}} options={[{value:"",label:t("common.none")},...(presets.view?.presets??[]).map(p=>({value:p.id,label:p.name}))]}/></SettingsField>
      <button className="btn btn--small" type="button" disabled={operation.busy} onClick={()=>setEditingPreset(true)}>{t("agentPresets.edit")}</button>
      <SettingsField label={t("team.model")}><SettingsSelect value={draft.initialModel} disabled={operation.busy} onValueChange={initialModel=>patch({initialModel})} options={[{value:"",label:t("agentPresets.default")},...models.map(m=>({value:m.ref,label:m.displayName||m.ref}))]}/></SettingsField>
      <TeamDirectoryField value={draft.folder} disabled={operation.busy||!writable} onChange={folder=>patch({folder})}/>
      </details>
      </div>
      <div className="team-settings__member-access">
        <SettingsField label={t("settings.tab.permissions")}><PermissionPresetChoice value={normalizeToolApprovalMode(draft.permission)} disabled={operation.busy} scopeKey={`team-member:${memberID}:${revision}`} projectConfirmationKey={fullAccessProjectConfirmationKey({workspacePath:draft.folder})} onPick={permission=>patch({permission})}/></SettingsField>
        <div className="team-settings__choices">
          <TeamCheck label={t("team.main")} checked={draft.main} disabled={operation.busy||requiredMain} onChange={main=>patch({main})}/>
          <TeamCheck label={t("team.pinned")} checked={draft.pinned} disabled={operation.busy} onChange={pinned=>patch({pinned})}/>
          <TeamCheck label={t("team.hidden")} checked={draft.hidden} disabled={operation.busy} onChange={hidden=>patch({hidden})}/>
        </div>
      </div>
      {requiredMain&&<p className="team-settings__hint">{t("team.requiredMain")}</p>}
    </SettingsSection>
    <TeamEditorActions name={name} busy={operation.busy} error={operation.error} invalid={invalid} dirty={dirty}
      cancel={()=>guard.leave(onCancel)} reload={onReload}/>
  </form>
  {memberID ? <SettingsSection title={bt.channelsSection} description={bt.memberHint}><button className="btn" type="button" disabled={dirty||operation.busy} onClick={()=>setChannelsOpen(true)}>{bt.channelsSection}</button>{dirty&&<SettingsFeedback kind="info">{bt.memberSavedFirst}</SettingsFeedback>}</SettingsSection> : null}
  </>;
}

function TeamGroupEditor({joining,records,writable,initial,groupID,revision,members,onSaved,onCancel,onReload}:{joining?:string;records:NamedTarget[];writable:boolean;initial:TeamGroupSettings;groupID:string;revision:number;members:Agent[];onSaved:(result:TeamMutationResult)=>Promise<boolean>;onCancel:()=>void;onReload:()=>void}) {
  const t=useT();
  const [draft,setDraft]=useState(()=>joining?{...initial,members:[...initial.members,joining]}:initial);
  const [limit,setLimit]=useState(String(initial.relayLimit));
  const badLimit=!limit.trim()||!Number.isInteger(draft.relayLimit)||draft.relayLimit<0||draft.relayLimit>200;
  const operation=useTeamSave(onSaved);
  const patch=(next:Partial<TeamGroupSettings>)=>setDraft(previous=>({...previous,...next}));
  const name=useRosterName("group",groupID,records,draft.name,value=>patch({name:value}),operation);
  const opening = draft.mode === "admin" ? [draft.admin].filter(Boolean)
    : [...new Set([draft.admin, ...draft.members].filter(Boolean))];
  const speakers = opening.map(id => members.find(m => m.id === id)?.name).filter(Boolean).join(" → ");
  const dirty=badLimit||JSON.stringify(draft)!==JSON.stringify(initial);
  const [stopping,setStopping]=useState(false);
  const [stopFeedback,setStopFeedback]=useState<{error:boolean;message:string}>();
  const stop=async()=>{
    if(stopping||!writable)return;
    setStopping(true);setStopFeedback(undefined);
    try{
      await app.StopTeamGroup(groupID);
      operation.clearError();notifyTeamChanged();
      setStopFeedback({error:false,message:t("team.stopRequested")});
    }catch(cause){setStopFeedback({error:true,message:String(cause)});}
    finally{setStopping(false);}
  };
  const invalid=!writable||!!name.error||stopping||operation.error==="conflict"||!draft.name.trim()||draft.members.length<2||draft.members.length>12||
    badLimit||
    (draft.mode==="admin"||!!draft.admin)&&!draft.members.includes(draft.admin);
  const submit=()=>{
    setStopFeedback(undefined);
    return operation.save(draft,requestId=>app.SaveTeamGroup({id:groupID,expectedRevision:revision,requestId,settings:{...draft,name:draft.name.trim()}}));
  };
  const guard=useSettingsDraft({label:t("team.groups"),dirty,busy:operation.busy,canSave:!invalid,save:submit,discard:()=>{setDraft(initial);setLimit(String(initial.relayLimit));}});
  return <form onSubmit={event=>{event.preventDefault();if(name.error)name.focus();else if(dirty&&!invalid&&!operation.busy)void submit();}}>
    <SettingsSubpageHeader title={groupID?draft.name:t("team.newGroup")} description={t("team.groupHint")} onBack={onCancel}/>
    {operation.error==="busy"&&groupID&&<InlineConfirmButton label={t("team.stop")} confirmLabel={t("team.confirmStop")} cancelLabel={t("common.cancel")} danger disabled={stopping||!writable} onConfirm={stop}/>}
    {stopFeedback&&<SettingsFeedback kind={stopFeedback.error?"error":"info"}>{stopFeedback.message}</SettingsFeedback>}
    <SettingsSection>
      {name.field}
      <SettingsField label={t("team.notice")} stacked><textarea className="mem-textarea" rows={4} maxLength={2000} value={draft.notice} disabled={operation.busy} onChange={e=>patch({notice:e.target.value})}/></SettingsField>
      <SettingsField label={t("team.members")} stacked hint={t(draft.members.length<2?"team.selectedMembers":"team.selectedCount",{count:draft.members.length})}><div className="team-settings__choices">{members.map(member=><TeamCheck key={member.id} label={member.name} checked={draft.members.includes(member.id)} disabled={operation.busy||draft.members.length>=12&&!draft.members.includes(member.id)} onChange={checked=>patch({
        members:checked?[...draft.members,member.id]:draft.members.filter(id=>id!==member.id),
        admin:!checked&&draft.admin===member.id?"":draft.admin,
      })}/>)}</div></SettingsField>
      <SettingsField label={t("team.admin")} hint={draft.mode==="admin"&&!draft.admin?t("team.adminRequired"):undefined}><SettingsSelect value={draft.admin} disabled={operation.busy} onValueChange={admin=>patch({admin})} options={[{value:"",label:t("common.none")},...members.filter(member=>draft.members.includes(member.id)).map(member=>({value:member.id,label:member.name}))]}/></SettingsField>
      <SettingsField label={t("team.mode")}><SettingsSelect value={draft.mode} disabled={operation.busy} onValueChange={mode=>patch({mode})} options={[{value:"everyone",label:t("team.modeEveryone")},{value:"admin",label:t("team.modeAdmin")} ]}/></SettingsField>
      {draft.members.length >= 2 && speakers && <div className="team-settings__preview" role="status">
        {draft.mode === "admin" ? t("team.groupModeAdmin", {name: speakers}) : <>
          <p>{t("team.groupOpening")}</p>
          <p>{speakers}</p>
        </>}
      </div>}
      <SettingsField label={t("team.relayLimit")} hint={<span>{t("team.relayHelp")}</span>}>
        <input className="mem-input" type="number" min={0} max={200} step={1} required
          value={limit} aria-invalid={badLimit} disabled={operation.busy} onChange={e=>{
            setLimit(e.target.value);
            patch({relayLimit:Number(e.target.value)});
          }}/>
        <span className={badLimit?"team-settings__invalid":"team-settings__hint"} role="status">
          {badLimit?t("team.relayInvalid"):draft.relayLimit===0
            ?t("team.relayAutomatic",{count:3*draft.members.length})
            :t("team.relayFixed",{count:draft.relayLimit})}
        </span>
      </SettingsField>
      <TeamDirectoryField group value={draft.folder} disabled={operation.busy||!writable} onChange={folder=>patch({folder})}/>
      <div className="team-settings__choices"><TeamCheck label={t("team.pinned")} checked={draft.pinned} disabled={operation.busy} onChange={pinned=>patch({pinned})}/>
      <TeamCheck label={t("team.hidden")} checked={draft.hidden} disabled={operation.busy} onChange={hidden=>patch({hidden})}/></div>
      {groupID&&<TeamCheck label={t("team.archived")} checked={draft.archived} disabled={operation.busy} onChange={archived=>patch({archived})}/>}
    </SettingsSection>
    <TeamEditorActions name={name} busy={operation.busy} error={operation.error} invalid={invalid} dirty={dirty}
      cancel={()=>guard.leave(onCancel)} reload={onReload}/>
  </form>;
}
