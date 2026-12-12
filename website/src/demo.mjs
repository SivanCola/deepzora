import { icon } from "./icons.mjs";

const views = ["code", "team", "terminal"];
const symbol = '<img src="/assets/brand-symbol.svg" alt="" width="24" height="22">';

function sidebar(t, team) {
  return `<div class="sidebar" aria-hidden="true">
    <div class="mini-brand">${symbol}Deepzora</div>
    <div class="side-title">${t.team}</div>
    ${t.members.map((member, i) => `<div class="member ${team && !i ? "selected" : ""}"><i class="avatar avatar-${i}">${icon("bot")}</i>${member}</div>`).join("")}
    <div class="side-title">${t.projects}</div>
    <div class="project">${icon("folder")}orbit-web</div>
    ${t.sessions.map((name, i) => `<div class="topic ${!team && !i ? "selected" : ""}">${name}</div>`).join("")}
    <div class="branch">${icon("branch")}main</div>
  </div>`;
}

function conversation(t, step) {
  return `<div class="conversation">
    <div class="chat-title">${step.reply ? t.members[0] : t.sessions[0]}</div>
    <div class="chat-body">
      <p class="request">${step.user}</p>
      <div class="answer">
        <strong>${symbol} ${step.reply ? t.members[0] : "Deepzora"}</strong>
        <p>${step.answer}</p>
        ${step.reply ? `<strong class="reply">${icon("bot")}${t.members[1]}</strong><p>${step.reply}</p>` :
          `<ul class="activity">${step.actions.map((action, i) => `<li>${icon(i ? "file" : step.tests ? "terminal" : "search")}${action}${icon("check")}</li>`).join("")}</ul>`}
        <div class="outcome">${icon("check")}${step.result}</div>
      </div>
    </div>
    <div class="composer" aria-hidden="true">${t.composer}<div>${icon("shield")}${t.permission}<span>${icon("up")}</span></div></div>
  </div>`;
}

// The same change is reviewed, handed off and tested in all three views.
function diff() {
  const lines = [
    ['  <b>useEffect</b>(() =&gt; {'],
    ['    search(query)', '-'],
    ['    <em>if</em> (!query) {', '+'],
    ['      reset()', '+'],
    ['      <em>return</em>', '+'],
    ['    }', '+'],
    ['    <em>const</em> id = <b>setTimeout</b>(() =&gt; {', '+'],
    ['      search(query)', '+'],
    ['    }, <i>300</i>)', '+'],
    ['    <em>return</em> () =&gt; clearTimeout(id)', '+'],
    ['  }, [query])'],
  ];
  return `<div class="inspector">
    <div class="inspector-title"><span class="ts">TS</span>Search.tsx <span class="count">+8 <span>−1</span></span></div>
    <pre class="diff"><code>${lines.map(([line, op], i) => `<span class="line ${op === "+" ? "addition" : op ? "deletion" : ""}"><span class="number" aria-hidden="true">${18 + i - (i > 1 ? 1 : 0)}</span><span class="op">${op || " "}</span><span>${line}</span></span>`).join("")}</code></pre>
  </div>`;
}

function handoff(t, step) {
  return `<div class="inspector">
    <div class="inspector-title">${icon("team")}${step.record}</div>
    <div class="handoff">
      <span>#024</span><strong>${step.task}</strong>
      <ol>${t.members.map((name, i) => `<li><i class="avatar avatar-${i}">${icon("bot")}</i><div>${name}<small>${i ? step.returned : step.handoff}</small></div></li>`).join("")}</ol>
      <p>${icon("file")}Search.test.tsx</p>
    </div>
  </div>`;
}

function results(step) {
  return `<div class="inspector">
    <div class="inspector-title">${icon("terminal")}${step.terminal}</div>
    <div class="test-log"><code>$ vitest run Search.test.tsx</code><p><strong>PASS</strong> Search.test.tsx</p>
      ${step.tests.map(name => `<div>${icon("check")}${name}</div>`).join("")}
      <p>Tests&nbsp; <b>3 passed</b> (3)</p>
    </div>
  </div>`;
}

export function demo(t) {
  const inspectors = [diff(), handoff(t, t.steps[1]), results(t.steps[2])];
  return `<section id="demo" aria-label="Deepzora · ${t.label}" class="demo">
    <div class="window-bar">
      <div class="lights" aria-hidden="true"><i></i><i></i><i></i></div>
      <div class="tabs" role="tablist" aria-label="${t.label}" hidden>
        ${views.map((name, i) => `<button type="button" role="tab" id="tab-${name}" aria-controls="view-${name}" aria-selected="${!i}">${icon(name)}${t.tabs[i]}</button>`).join("")}
      </div>
      <span class="demo-label">${t.label}</span>
    </div>
    ${t.steps.map((step, i) => `<div class="workspace" id="view-${views[i]}" role="tabpanel" aria-labelledby="tab-${views[i]}" tabindex="0"${i ? " inert" : ""}>
      ${sidebar(t, i === 1)}
      ${conversation(t, step)}
      ${inspectors[i]}
    </div>`).join("")}
  </section>`;
}
