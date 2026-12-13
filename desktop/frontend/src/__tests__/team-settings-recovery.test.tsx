import assert from "node:assert/strict";
import test from "node:test";
import React, { act } from "react";
import { createRoot } from "react-dom/client";
import type { SaveTeamScheduleRequest, SaveTeamSecretRequest, Schedule, TeamScheduleResult, TeamSecretResult } from "../generated/desktopContract.generated";
import { TeamScheduleSettings } from "../components/TeamScheduleSettings";
import { TeamActivitySettings } from "../components/TeamActivitySettings";
import { notifyTeamChanged } from "../lib/useTeam";
import { TeamSecretSettings } from "../components/TeamSecretSettings";
import { SettingsExperienceProvider } from "../components/SettingsExperience";
import { LocaleProvider } from "../lib/i18n";
import { memberSettings } from "../lib/teamAgentSettings";
import { makeMockTeamBindings } from "../lib/teamMock";
import { installDom, installBridgeApp } from "./composerInboxHarness";

const dom=installDom();
globalThis.HTMLInputElement=dom.window.HTMLInputElement;
const bindings=makeMockTeamBindings({presets:async()=>({current:"default",locked:false,presets:[],problems:[]}),createSession:async id=>({hostId:"local",sessionId:id})});
await bindings.SaveTeamAgent({id:"",expectedRevision:0,requestId:"recovery-create-agent",settings:{...memberSettings(),name:"Ada"}});
const team=await bindings.GetTeam(),agent=team.roster.agents[0];
const root=createRoot(document.getElementById("root")!);
const wrap=(child:React.ReactNode)=><LocaleProvider><SettingsExperienceProvider>{child}</SettingsExperienceProvider></LocaleProvider>;
const render=async(child:React.ReactNode)=>{await act(async()=>root.render(wrap(child)));};
async function settle(){await act(async()=>{await new Promise(resolve=>setTimeout(resolve,0));});}
function button(text:string){const found=[...document.querySelectorAll<HTMLButtonElement>("button")].find(item=>item.textContent===text);assert.ok(found,`missing ${text}`);return found;}
async function click(text:string){await act(async()=>button(text).click());}
async function change(element:HTMLInputElement|HTMLTextAreaElement,value:string){
  // Invoke React's input boundary so this suite isolates async draft ownership;
  // the browser acceptance suite exercises actual native input events.
  const key=Object.keys(element).find(key=>key.startsWith("__reactProps$"))!;
  const props=(element as unknown as Record<string,{onChange:(event:unknown)=>void}>)[key];
  await act(async()=>props.onChange({target:{value}}));
}
const submit=async()=>{await act(async()=>document.querySelector("form")!.dispatchEvent(new Event("submit",{bubbles:true,cancelable:true})));};

try {
 await test("Team schedule conflicts require review, retain drafts and preserve CAS",async()=>{
  let revision=1,rosterRevision=team.roster.revision,failReview=false;
  let schedule:Schedule={id:"s-0000000000000001",name:"Daily",agent:agent.id,prompt:"original task",repeat:"daily",timezone:"UTC",clock:"09:00",days:[],anchor:"2026-11-05T09:00:00Z",enabled:true,next:"2026-11-05T09:00:00Z",lastAt:"0001-01-01T00:00:00Z"};
  const requests:SaveTeamScheduleRequest[]=[];
  installBridgeApp({...bindings,GetTeam:async()=>({...structuredClone(team),roster:{...structuredClone(team.roster),revision:rosterRevision}}),GetTeamSchedules:async()=>{
    if(failReview)throw new Error("review temporarily unavailable");
    return {revision,schedules:[structuredClone(schedule)]};
  },SaveTeamSchedule:async(request:SaveTeamScheduleRequest):Promise<TeamScheduleResult>=>{
    requests.push(request);
    if(request.expectedRevision!==revision||request.expectedRosterRevision!==rosterRevision)return {outcome:"rejected",reason:"conflict",view:{revision,schedules:[schedule]}};
    schedule=request.schedule;revision++;
    return {outcome:"applied",view:{revision,schedules:[schedule]}};
  }});
  await render(<TeamScheduleSettings team={team}/>);await settle();await click("Edit");
  await change(document.querySelector<HTMLInputElement>("form input")!,"My retained name");
  await change(document.querySelector<HTMLTextAreaElement>("form textarea")!,"My retained task");
  revision=2;rosterRevision++;
  schedule={...schedule,name:"Changed elsewhere",prompt:"Saved task to review",clock:"10:00",lastOutcome:"delivered"};
  await submit();
  assert.equal(requests.length,1,"a conflict never automatically retries");
  assert.match(document.body.textContent!,/team changed while you were editing/);
  failReview=true;await click("Review latest saved version");
  assert.match(document.body.textContent!,/review temporarily unavailable/);
  assert.equal(document.querySelector<HTMLInputElement>("form input")!.value,"My retained name");
  failReview=false;await click("Review latest saved version");
  assert.ok(document.body.textContent!.includes("Saved task to review"),"show the saved values before allowing overwrite");
  assert.equal(button("Save").disabled,true,"review does not silently rebase or save");
  await submit();assert.equal(requests.length,1,"submit cannot bypass the review step");
  await click("Keep my draft for the next save");
  assert.equal(requests.length,1);
  assert.equal(document.querySelector<HTMLInputElement>("form input")!.value,"My retained name");
  assert.equal(document.querySelector<HTMLTextAreaElement>("form textarea")!.value,"My retained task");
  // A further scheduler update still wins CAS; reviewing is not a bypass.
  revision=3;await submit();assert.equal(requests.length,2);
  assert.equal(requests[1].expectedRevision,2);
  assert.equal(requests[1].expectedRosterRevision,rosterRevision);
  assert.notEqual(requests[1].requestId,requests[0].requestId);
  await click("Review latest saved version");await click("Keep my draft for the next save");
  await submit();
  assert.equal(requests.length,3);
  assert.equal(requests[2].expectedRevision,3);
  assert.equal(schedule.name,"My retained name");
  assert.equal(schedule.prompt,"My retained task");
  assert.equal(schedule.lastOutcome,"delivered","retain host runtime fields from the reviewed snapshot");
  assert.equal(document.querySelector("form"),null);
 });

 await test("Team secret saves freeze all inputs and retain failed drafts",async()=>{
  await render(<div/>);
  const secret={name:"SERVICE_KEY",purpose:"old purpose",agents:[agent.id],updatedAt:"2026-11-04T00:00:00Z"};
  const view={available:true,revision:1,rosterRevision:team.roster.revision,secrets:[secret],requests:[],retiredCount:0,pendingCleanup:0};
  let finishSave:((result:TeamSecretResult)=>void)|undefined;
  const secretRequests:SaveTeamSecretRequest[]=[];
  installBridgeApp({...bindings,CheckTeamSecretStorage:async()=>({status:"ready",backend:"keychain"}),GetTeamSecrets:async()=>structuredClone(view),SaveTeamSecret:(request:SaveTeamSecretRequest)=>{
    secretRequests.push(request);
    return new Promise<TeamSecretResult>(resolve=>{finishSave=resolve;});
  }});
  await render(<TeamSecretSettings team={team}/>);await settle();await click("Edit");
  let inputs=document.querySelectorAll<HTMLInputElement>("form input");
  await change(inputs[1],"retained purpose");await change(inputs[2],"disposable-secret-draft-8412");
  await submit();
  inputs=document.querySelectorAll<HTMLInputElement>("form input");
  assert.ok([...inputs].every(input=>input.disabled),"all value, description and grant controls are frozen during save");
  await click("Save");await submit();
  assert.equal(secretRequests.length,1,"pending saves cannot be duplicated");
  await act(async()=>finishSave!({outcome:"rejected",reason:"storage_failed",view}));
  inputs=document.querySelectorAll<HTMLInputElement>("form input");
  assert.equal(inputs[1].disabled,false);
  assert.equal(inputs[1].value,"retained purpose");
  assert.equal(inputs[2].value,"disposable-secret-draft-8412","failure preserves the password draft");
  assert.equal(inputs[3].checked,true,"failure preserves member grants");
  await change(inputs[1],"purpose after failed save");
  await submit();
  assert.equal(secretRequests.length,2);
  assert.equal(secretRequests[1].purpose,"purpose after failed save");
  assert.notEqual(secretRequests[1].requestId,secretRequests[0].requestId);
  await act(async()=>finishSave!({outcome:"applied",view}));await settle();
  assert.equal(document.querySelector("form"),null);
  assert.ok(!document.body.textContent!.includes("disposable-secret-draft-8412"));
 });
 await test("a retired group can open the delivered schedule but cannot run it again", async () => {
  await render(<div/>);
  const group = { id:"g-archived", name:"Old team", members:[agent.id,"other"], archived:true,
    mode:"everyone", createdAt:"2026-11-05T09:00:00Z", createdBy:"user" };
  const schedule: Schedule = { id:"s-one", name:"Review", group:group.id, prompt:"task", repeat:"daily",
    timezone:"UTC", clock:"09:00", days:[], anchor:group.createdAt, enabled:false, next:group.createdAt,
    lastAt:group.createdAt, lastOutcome:"delivered", lastOccurrence:"manual-run-1" };
  installBridgeApp({...bindings,GetTeamSchedules:async()=>({revision:1,schedules:[schedule]})});
  const opened: unknown[] = [];
  await render(<TeamScheduleSettings team={{...team,roster:{...team.roster,retiredGroups:[group]}}}
    onOpenChat={target=>opened.push(target)}/>);
  await settle();
  assert.ok(button("Run now").disabled);
  await click("View run in chat");
  assert.deepEqual(opened,[{kind:"group",id:group.id,delivery:{kind:"schedule",id:schedule.id,occurrence:"manual-run-1"}}]);
 });
 await test("Team links focus the matching record once, including asynchronously loaded entries",async()=>{
  await render(<div/>);
  const exchanges=["one","two"].map(id=>({id,from:agent.id,to:agent.id,state:"replied",replyTo:"me",returned:true,at:new Date().toISOString()}));
  const reload=async()=>{};
  await render(<TeamActivitySettings team={{...team,exchanges}} recordId="two" reload={reload}/>);
  assert.equal(document.activeElement?.getAttribute("data-team-id"),"two");
  const refresh=button("Refresh");
  refresh.focus();
  await render(<TeamActivitySettings team={{...team,exchanges:[...exchanges]}} recordId="two" reload={reload}/>);
  assert.equal(document.activeElement,refresh,"refreshing the list must not steal focus");
  await render(<TeamActivitySettings team={{...team,exchanges}} recordId="gone" reload={reload}/>);
  assert.match(document.body.textContent!,/no longer in the list/);
  const schedules:Schedule[]=["one","two"].map(id=>({id,name:id,agent:agent.id,prompt:"task",repeat:"daily",timezone:"UTC",clock:"09:00",days:[],anchor:"2026-11-05T09:00:00Z",enabled:true,next:"2026-11-05T09:00:00Z",lastAt:"0001-01-01T00:00:00Z"}));
  installBridgeApp({...bindings,GetTeamSchedules:async()=>({revision:1,schedules})});
  await render(<TeamScheduleSettings team={team} recordId="two"/>);await settle();
  assert.equal(document.activeElement?.querySelector("h3")?.textContent,"two");
 });

 await test("Reviewing changed secret grants retains the password and never restores a revoked member",async()=>{
  await render(<div/>);
  const secret={name:"SERVICE",purpose:"old",agents:[agent.id],updatedAt:"2026-11-04T00:00:00Z",storage:"system"};
  const view={available:true,revision:2,rosterRevision:team.roster.revision,secrets:[secret],requests:[],retiredCount:0,pendingCleanup:0};
  const submitted:SaveTeamSecretRequest[]=[];
  let unavailable=false;
  installBridgeApp({...bindings,CheckTeamSecretStorage:async()=>({status:"ready",backend:"keychain"}),
    GetTeamSecrets:async()=>{
      if(unavailable)throw new Error("offline");
      return structuredClone(view);
    },
    SaveTeamSecret:async(input:SaveTeamSecretRequest)=>{
      submitted.push(input);
      if(submitted.length===1){
        view.revision++;
        secret.agents=[];
        return {outcome:"rejected",reason:"conflict",view:structuredClone(view)};
      }
      return {outcome:"applied",view:structuredClone(view)};
    }});
  await render(<TeamSecretSettings team={team}/>);await settle();await click("Edit");
  const inputs=document.querySelectorAll<HTMLInputElement>("form input");
  await change(inputs[1],"edited description");
  await change(inputs[2],"private-retry-credential");
  await submit();await settle();
  assert.equal(button("Save").disabled,true);
  unavailable=true;
  await click("Review current grants");
  assert.equal(button("Save").disabled,true,"failed review leaves the conflict in place");
  assert.equal(inputs[2].value,"private-retry-credential");
  unavailable=false;
  await click("Review current grants");await settle();
  assert.equal(submitted.length,1,"review does not resubmit");
  assert.equal(inputs[1].value,"edited description");
  assert.equal(inputs[2].value,"private-retry-credential");
  assert.equal(inputs[3].checked,false,"a revoked member must not stay preselected");
  await submit();await settle();
  assert.equal(submitted[1].expectedRevision,3);
  assert.notEqual(submitted[1].requestId,submitted[0].requestId);
  assert.deepEqual(submitted[1].agents,[]);
  assert.equal(submitted[1].value,"private-retry-credential");
  assert.ok(!document.body.textContent!.includes("private-retry-credential"));
 });

 await test("A secret request link selects the requested card, and a temporary outage retains the editor",async()=>{
  await render(<div/>);
  const requests=["first","second"].map(id=>({id,name:id.toUpperCase(),purpose:"fixture",agent:agent.id,at:new Date().toISOString()}));
  const view={available:true,revision:1,rosterRevision:team.roster.revision,secrets:[],requests,retiredCount:0,pendingCleanup:0};
  installBridgeApp({...bindings,GetTeamSecrets:async()=>structuredClone(view)});
  await render(<TeamSecretSettings team={team} recordId="second"/>);await settle();
  const card=document.activeElement!;
  assert.equal(card.getAttribute("data-team-id"),"second");
  await act(async()=>card.querySelector("button")!.click());
  const input=document.querySelector<HTMLInputElement>('input[type="password"]')!;
  await change(input,"disposable-draft");
  assert.equal(button("Save").disabled,true,"unavailable protection never selects temporary storage automatically");
  await click("This session only");
  assert.equal(button("Save").disabled,false);
  view.available=false;
  await act(async()=>notifyTeamChanged());await settle();
  assert.equal(document.querySelector('input[type="password"]'),input);
  assert.equal(input.value,"disposable-draft");
  assert.equal(button("Save").disabled,true);
  assert.equal(button("Decline request").disabled,true);
  view.available=true;
  await click("Retry");await settle();
  assert.equal(input.disabled,false);
  assert.equal(input.value,"disposable-draft");
  assert.equal(button("Save").disabled,false);
  assert.equal(button("This session only").getAttribute("aria-pressed"),"true");
 });
 await test("system recovery retains a denied migration until consent and never submits secret values",async()=>{
  await render(<div/>);
  let locked=true;
  const saved:SaveTeamSecretRequest[]=[];
  const view={available:true,revision:5,rosterRevision:team.roster.revision,secrets:[],requests:[],retiredCount:1,pendingCleanup:0,legacyCount:1};
  installBridgeApp({...bindings,GetTeamSecrets:async()=>structuredClone(view),
    CheckTeamSecretStorage:async()=>({backend:"keychain",status:locked?"unavailable":"ready"}),
    SaveTeamSecret:async req=>{
      saved.push(req);view.revision++;view.legacyCount=0;
      return {outcome:"applied",view};
    }});
  await render(<TeamSecretSettings team={team}/>);await settle();
  assert.equal(button("Protect existing secrets").disabled,true);
  locked=false;
  await click("Retry");await settle();
  await click("Protect existing secrets");
  assert.equal(saved.length,0,"first click only arms the action");
  await click("Confirm migration");await settle();
  assert.equal(saved.length,1);
  assert.equal(saved[0].expectedRevision,5);
  assert.equal(saved[0].operation,"migrate");
  assert.equal(saved[0].confirmMigration,true);
  assert.equal(saved[0].value,"");
  assert.match(document.body.textContent!,/Secrets migrated and verified/);
 });
 await test("secret actions require fresh confirmation after a grant, roster or retained value change",async()=>{
  await render(<div/>);
  const secret={name:"SERVICE_KEY",purpose:"Testing",agents:[agent.id],updatedAt:"2026-11-04T00:00:00Z",storage:"legacy"};
  const view={available:true,revision:5,rosterRevision:team.roster.revision,secrets:[secret],requests:[],retiredCount:1,pendingCleanup:0,legacyCount:2};
  const saved:SaveTeamSecretRequest[]=[];
  installBridgeApp({...bindings,GetTeamSecrets:async()=>structuredClone(view),
    CheckTeamSecretStorage:async()=>({backend:"keychain",status:"ready"}),
    SaveTeamSecret:async req=>{saved.push(req);return {outcome:"applied",view};}});
  await render(<TeamSecretSettings team={team}/>);await settle();
  await click("Delete");
  view.revision++;
  view.secrets[0].agents=[];
  await act(async()=>notifyTeamChanged());await settle();
  await click("Delete");
  assert.equal(saved.length,0,"consent to delete the previous value cannot authorize its replacement");
  await click("Cancel");
  await click("Protect existing secrets");
  view.rosterRevision++;
  await act(async()=>notifyTeamChanged());await settle();
  assert.ok(!document.body.textContent!.includes("Confirm migration"));
  await click("Clear masking");
  view.revision++;
  view.retiredCount++;
  await act(async()=>notifyTeamChanged());await settle();
  assert.ok(!document.body.textContent!.includes("Confirm removal"));
  assert.match(document.body.textContent!,/Values retained for masking · 2/);
  assert.equal(saved.length,0);
  await click("Clear masking");await click("Confirm removal");await settle();
  assert.equal(saved.length,1);
  assert.equal(saved[0].operation,"forget_retired");
  assert.equal(saved[0].expectedRevision,view.revision);
  assert.equal(saved[0].expectedRosterRevision,view.rosterRevision);
 });
}finally{await act(async()=>root.unmount());dom.window.close();}
