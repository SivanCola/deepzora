import { icon } from "./icons.mjs";

const views = ["team", "code", "terminal"];
const models = ["", "DeepSeek", "Claude"];
const times = [["10:20", "10:21", "10:22"], ["10:24", "10:25", "10:27"], ["10:35", "10:36", "10:37"]];

function avatar(i) {
  return `<span class="avatar avatar-${i}">${icon(["user-round", "code", "box"][i])}</span>`;
}

function sidebar(t, brand) {
  return `<div class="sidebar" aria-hidden="true">
    <div class="mini-brand">${brand}</div>
    <div class="side-title">${t.team}</div>
    ${[1, 2].map(i => `<div class="member">${avatar(i)}<div><strong>${t.people[i]}</strong><small>${models[i]}</small></div></div>`).join("")}
  </div>`;
}

function conversation(t, step) {
  return `<div class="conversation">
    ${t.steps[step].map((message, i) => `<div class="message">
      ${avatar(i)}
      <div><div class="byline"><strong>${t.people[i]}</strong> ${models[i]} <span>${t.today} ${times[step][i]}</span></div>
        <p>${message}</p></div>
    </div>`).join("")}
  </div>`;
}

function diff(t) {
  const lines = [
    ['<b>useEffect</b>(() =&gt; {'],
    ['  <em>const</em> timer = setTimeout(() =&gt; {'],
    ['    search(query)', '-'],
    ['    <em>if</em> (query) {', '+'],
    ['      search(query)', '+'],
    ['    }', '+'],
    ['  }, <i>300</i>)'],
    ['  return () =&gt; clearTimeout(timer)'],
    ['}, [query])'],
  ];
  return `<div class="inspector">
    <div class="inspector-title"><span class="ts">TS</span>Search.tsx</div>
    <pre class="diff"><code>${lines.map(([line, op], i) => `<span class="line ${op === "+" ? "addition" : op ? "deletion" : ""}"><span class="number" aria-hidden="true">${16 + i - (i > 2 ? 1 : 0)}</span><span class="op">${op || " "}</span><span>${line}</span></span>`).join("")}</code></pre>
    <div class="review-note" aria-hidden="true"><strong>${avatar(2)}${t.people[2]} <small>${t.today} ${times[1][2]}</small></strong>${t.steps[1][2]}</div>
  </div>`;
}

function assignment(t) {
  return `<div class="inspector">
    <div class="inspector-title">${icon("team")}${t.assignment}</div>
    <div class="assignment">
      ${t.roles.map((role, i) => `<div>${avatar(i + 1)}<strong>${t.people[i + 1]}</strong>${role}</div>`).join("")}
      <p>${t.access}</p>
    </div>
  </div>`;
}

function results(t) {
  return `<div class="inspector">
    <div class="inspector-title">${icon("terminal")}${t.terminal}</div>
    <div class="test-log"><code>$ vitest run Search.test.tsx</code><p><strong>PASS</strong> Search.test.tsx</p>
      ${t.tests.map(name => `<div>${icon("check")}${name}</div>`).join("")}
      <p>Tests&nbsp; <b>3 passed</b> (3)</p>
    </div>
  </div>`;
}

export function demo(t, brand) {
  const inspectors = [assignment(t), diff(t), results(t)];
  return `<section id="demo" aria-label="Deepzora · ${t.label}" class="demo">
    <div class="window-bar">
      <div class="lights" aria-hidden="true"><i></i><i></i><i></i></div>
      <div class="demo-title" aria-hidden="true">${icon("code")}${t.tabs[1]}</div>
      <span class="demo-label">${t.label}</span>
    </div>
    <div class="tabs" role="tablist" aria-label="${t.label}" hidden>
      ${views.map((name, i) => `<button type="button" role="tab" id="tab-${name}" aria-controls="view-${name}" aria-selected="${name === "code"}">${icon(name)}${t.tabs[i]}</button>`).join("")}
    </div>
    ${views.map((name, i) => `<div class="workspace" id="view-${name}" role="tabpanel" aria-labelledby="tab-${name}" tabindex="0"${name === "code" ? "" : " inert"}>
      ${sidebar(t, brand)}
      ${conversation(t, i)}
      ${inspectors[i]}
    </div>`).join("")}
  </section>`;
}
