(() => {
  const menu = document.querySelector(".menu-toggle");
  const nav = document.querySelector("#navigation");
  const openLabel = menu.getAttribute("aria-label");
  const setMenu = open => {
    menu.setAttribute("aria-expanded", String(open));
    menu.setAttribute("aria-label", open ? menu.dataset.close : openLabel);
    nav.classList.toggle("open", open);
  };
  menu.hidden = false;
  menu.addEventListener("click", () => setMenu(!nav.classList.contains("open")));
  nav.addEventListener("click", () => setMenu(false));
  function closeOutside(event) {
    if (nav.classList.contains("open") && !menu.contains(event.target) && !nav.contains(event.target)) {
      setMenu(false);
    }
  }
  document.addEventListener("pointerdown", closeOutside);
  document.addEventListener("focusin", closeOutside);
  document.addEventListener("keydown", event => {
    if (event.key === "Escape" && nav.classList.contains("open")) {
      setMenu(false);
      menu.focus();
    }
  });
  matchMedia("(min-width: 861px)").addEventListener("change", () => setMenu(false));

  const language = document.querySelector("[data-language-switch]");
  const methods = document.querySelector(".methods");
  const download = document.getElementById("download");
  const downloadHash = () => {
    const mode = methods?.querySelector('[aria-selected="true"]')?.getAttribute("aria-controls");
    return mode && mode !== "desktop" ? mode : download.querySelector('[data-os][aria-selected="true"]').id;
  };
  const syncAnchor = () => {
    const hash = location.hash;
    const section = ["#demo", "#templates"].includes(hash) ? document.querySelector(hash) : null;
    if (hash === "#download" || hash === "#ways") {
      language.hash = downloadHash();
      return;
    }
    language.hash = section?.querySelector('[role="tab"][aria-selected="true"]')?.id || hash;
  };

  function setupTabs(group, preferred, onChange) {
    const list = group.querySelector('[role="tablist"]');
    const buttons = [...list.querySelectorAll('[role="tab"]')];
    const panel = tab => document.getElementById(tab.getAttribute("aria-controls"));
    function select(tab, remember = true) {
      for (const button of buttons) {
        const selected = tab === button;
        button.setAttribute("aria-selected", String(selected));
        button.tabIndex = selected ? 0 : -1;
        panel(button).toggleAttribute("inert", !selected);
      }
      if (group.id === "demo") {
        group.querySelector(".demo-title").replaceChildren(...[...tab.childNodes].map(node => node.cloneNode(true)));
      }
      if (remember) {
        if (onChange) onChange();
        else language.hash = tab.id;
      }
    }
    for (const button of buttons) {
      panel(button).setAttribute("role", "tabpanel");
      button.addEventListener("click", () => select(button));
      button.addEventListener("keydown", event => {
        const offset = buttons.indexOf(button);
        const next = {
          ArrowLeft: (offset + buttons.length - 1) % buttons.length,
          ArrowRight: (offset + 1) % buttons.length,
          Home: 0, End: buttons.length - 1,
        }[event.key];
        if (next === undefined) return;
        event.preventDefault();
        select(buttons[next]);
        buttons[next].focus();
      });
    }
    const linked = () => buttons.find(tab => tab.id === location.hash.slice(1));
    select(linked() || buttons.find(tab => tab.id === preferred) || buttons[0], false);
    window.addEventListener("hashchange", () => {
      const target = linked();
      if (target) select(target, false);
    });
    list.hidden = false;
    return select;
  }

  // Detection stays on the device. The visitor always chooses the architecture.
  const platform = navigator.userAgentData?.platform || navigator.platform || "";
  const os = /Win/i.test(platform) ? "windows" :
    /Linux/i.test(platform) && !/Android/i.test(navigator.userAgent) ? "linux" : "macos";
  // Keep the active install method shareable without adding a history entry for every tab.
  function rememberDownload() {
    const hash = downloadHash();
    language.hash = hash;
    history.replaceState(history.state, "", "#" + hash);
  }
  const selectOS = setupTabs(download.querySelector(".download"), "os-" + os, rememberDownload);
  const selectMethod = methods && setupTabs(download, "method-desktop", rememberDownload);
  function routeDownload() {
    const id = location.hash.slice(1);
    const method = document.getElementById("method-" + id);
    if (method && methods?.contains(method)) {
      selectMethod(method, false);
    } else if (["download", "ways", "workflow"].includes(id) || document.getElementById(id)?.hasAttribute("data-os")) {
      selectMethod?.(document.getElementById("method-desktop"), false);
    } else {
      return;
    }
    // A fragment inside an inactive panel cannot be scrolled to until it is visible.
    if (id !== "workflow") download.scrollIntoView({ block: "start" });
  }
  const selectDemo = setupTabs(document.querySelector("#demo"), "tab-code");
  setupTabs(document.querySelector("#templates"), "template-review");
  document.querySelector("[data-tour]").addEventListener("click", () => {
    const start = document.getElementById("tab-team");
    selectDemo(start);
    start.focus({ preventScroll: true });
  });
  for (const link of document.querySelectorAll("[data-platform]")) {
    link.addEventListener("click", () => {
      selectOS(document.getElementById("os-" + link.dataset.platform), false);
      // A second platform chosen from the hero may keep the same #download fragment.
      if (location.hash === "#download") syncAnchor();
    });
  }

  window.addEventListener("hashchange", () => {
    routeDownload();
    syncAnchor();
  });
  routeDownload();
  syncAnchor();

  for (const copy of document.querySelectorAll("[data-copy]")) {
    const group = copy.closest(".example");
    const example = group.querySelector("p, code");
    const status = group.querySelector(".copy-status");
    const label = copy.querySelector("span");
    const copyText = label.textContent;
    let timer;
    copy.hidden = false;
    copy.addEventListener("click", async () => {
      clearTimeout(timer);
      status.textContent = "";
      label.textContent = copyText;
      try {
        await navigator.clipboard.writeText(example.textContent);
        label.textContent = copy.dataset.success;
        status.classList.add("sr-only");
        status.textContent = copy.dataset.success;
        timer = setTimeout(() => { label.textContent = copyText; }, 2200);
      } catch {
        window.getSelection()?.selectAllChildren(example);
        status.classList.remove("sr-only");
        status.textContent = copy.dataset.error;
      }
    });
  }
})();
