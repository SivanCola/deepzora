const github = "https://github.com/SivanCola/deepzora";
const r2 = "https://downloads.deepzora.app";
const paths = {
  arrow: '<path d="M5 12h14m-5-5 5 5-5 5"/>',
  northeast: '<path d="M7 17 17 7M7 7h10v10"/>',
  download: '<path d="M12 3v12m-4-4 4 4 4-4M5 16v4h14v-4"/>',
  github: '<path d="M9 19c-4 1-4-2-6-2m12 5v-4a3.5 3.5 0 0 0-1-2.5c3.3-.4 6.8-1.6 6.8-7.3A5.6 5.6 0 0 0 19.3 4 5.2 5.2 0 0 0 19.2.2S18 .0 15 1.8a14.3 14.3 0 0 0-7 0C5 .0 3.8.2 3.8.2A5.2 5.2 0 0 0 3.7 4a5.6 5.6 0 0 0-1.5 4.2c0 5.7 3.5 6.9 6.8 7.3A3.5 3.5 0 0 0 8 18v4" transform="translate(1 1) scale(.9)"/>',
  code: '<path d="m8 6-6 6 6 6m8-12 6 6-6 6m-3-15-2 18"/>',
  sliders: '<path d="M4 6h6m4 0h6M4 18h10m4 0h2M4 12h2m4 0h10"/><circle cx="12" cy="6" r="2"/><circle cx="8" cy="12" r="2"/><circle cx="16" cy="18" r="2"/>',
  shield: '<path d="M12 3 4 6v6c0 4 8 9 8 9s8-5 8-9V6l-8-3Z"/><path d="m8.5 11.5 2.5 2.5 5-5"/>',
  check: '<path d="m5 12 4 4L19 6"/>',
  copy: '<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V4a1 1 0 0 0-1-1H4a1 1 0 0 0-1 1v11a1 1 0 0 0 1 1h4"/>',
  folder: '<path d="M3 6a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v11H3V6Z"/>',
  file: '<path d="M6 3h8l4 4v14H6V3Zm8 0v5h4M9 12h6m-6 4h6"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  globe: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c5 5 5 13 0 18-5-5-5-13 0-18Z"/>',
  apple: '<path d="M15.8 4c.8-1 1-2 .9-3-1 .1-2.2.7-2.9 1.5-.6.7-1.2 1.8-1 2.9 1 .1 2.2-.5 3-1.4Zm3 8c0-2 1.6-3 1.7-3.1-1-1.5-2.6-1.8-3.2-1.8-1.4-.2-2.7.8-3.4.8-.7 0-1.8-.8-3-.8C8.5 7.2 6 9 6 12.5c0 2 1 4.2 2 5.7.9 1.3 1.8 2.7 3.2 2.6 1.3 0 1.7-.9 3.2-.9 1.5 0 1.9.9 3.2.9 1.4 0 2.2-1.3 3-2.6.8-1.1 1.2-2.3 1.3-2.4-.1 0-3.1-1.2-3.1-3.8Z" fill="currentColor" stroke="none" transform="translate(-2 0)"/>',
  windows: '<path d="m3 5 8-1v8H3V5Zm10-1 9-1v9h-9V4ZM3 14h8v8l-8-1v-7Zm10 0h9v9l-9-1v-8Z" fill="currentColor" stroke="none" transform="translate(0 -1) scale(.93)"/>',
  linux: '<path d="M9 10V6a3 3 0 0 1 6 0v4l3 6-2 3H8l-2-3 3-6Z"/><path d="m9 19-3 2H3l3-5m9 3 3 2h3l-3-5m-8-7 2 1 2-1"/><circle cx="11" cy="7" r=".6"/><circle cx="14" cy="7" r=".6"/>',
};
export function icon(name, className = "") { return `<svg class="icon ${className}" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${paths[name] || paths.arrow}</svg>`; }
export function escape(value) { return String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;"); }
const newTab = 'target="_blank" rel="noopener noreferrer"';
const brand = '<img src="/assets/brand-symbol.svg" width="36" height="33" alt=""><span>Deepzora</span>';

function demo(t) {
  return `<div class="demo-wrap" id="demo">
    <div class="product-window" role="region" aria-label="${t.demoAria}">
      <div class="window-bar"><div class="traffic-lights" aria-hidden="true"><i></i><i></i><i></i></div><span>Deepzora<span class="window-separator">/</span><span class="window-project">deepzora-workspace</span></span><span class="window-bar-end" aria-hidden="true">⌘ K</span></div>
      <div class="workspace">
        <aside class="workspace-sidebar" aria-label="${t.demoProject}">
          <div class="mini-brand">${brand}</div><div class="demo-new">${icon("plus")} ${t.demoNew}</div>
          <div class="sidebar-label">${t.demoProject}</div><div class="project-item">${icon("folder")} deepzora-workspace <span class="status-dot"></span></div>
          <div class="sidebar-label recent-label">${t.demoChats}</div><div class="session-item selected">${t.demoActive}</div><div class="session-item">${t.demoOther}</div><div class="session-item">${t.demoOther2}</div>
          <div class="sidebar-bottom"><div>${icon("sliders")} ${t.demoTools}</div><div>${icon("globe")} ${t.demoSettings}</div></div>
        </aside>
        <div class="workspace-chat"><div class="chat-heading"><span data-demo-heading>${t.demoActive}</span><span aria-hidden="true">···</span></div>
          <div class="chat-body" id="demo-panel" role="tabpanel" aria-labelledby="step-0"><div class="user-message" data-demo-user>${t.steps[0].user}</div><div class="assistant-response"><img src="/assets/brand-symbol.svg" width="25" height="23" alt="Deepzora"><div><h3 data-demo-title>${t.steps[0].title}</h3><p data-demo-body>${t.steps[0].body}</p><div class="tool-example"><div class="tool-title">${icon("code")}<span data-demo-tool>${t.steps[0].tool}</span><span class="tool-chevron" aria-hidden="true">⌄</span></div><div class="tool-files" data-demo-files>${t.steps[0].files.map(f => `<span>${icon("file")}${escape(f)}</span>`).join("")}</div></div><div class="demo-check">${icon("check")}<span data-demo-status>${t.steps[0].status}</span></div></div></div></div>
          <div class="composer"><span>${t.demoComposer}</span><div class="composer-bottom"><span class="composer-model">${icon("sliders")} ${t.demoModel} <span aria-hidden="true">⌄</span></span><span class="permission-dot"></span><span>${t.demoPermission}</span><span class="send-icon" aria-hidden="true">↑</span></div></div>
          <div class="chat-status"><span class="status-dot"></span>${t.demoLocal}<span>main</span></div>
        </div>
        <div class="workspace-code"><div class="code-panel-label">${t.demoFileLabel}<span aria-hidden="true">↗</span></div><div class="code-tab">${icon("file")}<span data-demo-file>${t.steps[0].file}</span><span class="code-file-dot"></span></div><pre class="demo-code" data-demo-code></pre><div class="code-panel-foot"><span>TypeScript</span><span>UTF-8</span></div></div>
      </div>
    </div>
    <div class="demo-navigation"><div class="demo-caption"><span class="small-dot"></span>${t.demoLabel}</div><div class="demo-tabs" role="tablist" aria-label="${t.demoStepsLabel}">${t.steps.map((step, i) => `<button type="button" id="step-${i}" class="demo-tab${i === 0 ? " active" : ""}" role="tab" aria-selected="${i === 0}" aria-controls="demo-panel" tabindex="${i === 0 ? 0 : -1}" data-step="${i}"><span>0${i + 1}</span>${step.label}</button>`).join("")}</div></div>
  </div>`;
}

function download(t, release) {
  const groups = { macos: ["macOS-arm64.dmg", "macOS-x64.dmg", "macOS-universal.dmg"], windows: ["Windows-x64-Setup.exe", "Windows-arm64-Setup.exe"], linux: ["Linux-x64.deb", "Linux-x64.tar.gz"] };
  return `<section class="download-section section" id="download" aria-labelledby="download-title"><div class="section-head centered"><p class="eyebrow">${t.downloadKicker}</p><h2 id="download-title">${t.downloadTitle}</h2><p>${t.downloadText}</p></div><div class="download-box"><div class="download-toolbar"><div class="os-tabs" role="tablist" aria-label="${t.nav[3]}">${Object.keys(groups).map((key, i) => `<button type="button" id="os-${key}" role="tab" aria-selected="${i === 0}" aria-controls="packages-${key}" tabindex="${i === 0 ? 0 : -1}" class="os-tab${i === 0 ? " active" : ""}" data-os="${key}">${icon(key === "macos" ? "apple" : key === "windows" ? "windows" : "linux")}${key === "macos" ? "macOS" : key === "windows" ? "Windows" : "Linux"}</button>`).join("")}</div><span class="version-label">${t.releaseVersion} <strong>v${release.version}</strong></span></div>
    ${Object.entries(groups).map(([os, suffixes], i) => `<div class="os-panel" id="packages-${os}" role="tabpanel" aria-labelledby="os-${os}"${i ? " hidden" : ""}><p class="os-note">${t[os === "macos" ? "downloadMac" : os === "windows" ? "downloadWindows" : "downloadLinux"]}</p><div class="package-grid${suffixes.length === 2 ? " two-packages" : ""}">${suffixes.map((suffix, index) => {
      const file = release.files.find(f => f.name === `Deepzora-${release.version}-${suffix}`);
      return `<article class="package"><div class="package-name">${t.downloadNames[suffix]}${index === 0 ? `<span class="recommended">${t.recommended}</span>` : ""}</div><p>${suffix.endsWith(".dmg") ? "macOS · DMG" : suffix.endsWith(".exe") ? "Windows · EXE" : suffix.endsWith(".deb") ? "Linux x64 · DEB" : "Linux x64 · TAR.GZ"}<span>${(file.size / 1024 ** 2).toFixed(1)} MB</span></p><a class="button package-button" href="${file.url}">${icon("download")}${t.downloadAction}</a></article>`;
    }).join("")}</div></div>`).join("")}
    <div class="download-foot"><a href="${r2}/" ${newTab}>${t.allDownloads} ${icon("northeast")}</a><a href="${github}/releases/tag/desktop-v${release.version}" ${newTab}>${t.githubFallback} ${icon("northeast")}</a></div></div><p class="install-note">${t.installNote}</p></section>`;
}

export function renderPage(t, release, stylesheetURL = '/styles.css', scriptURL = '/app.js') {
  const zh = t.lang === "zh-CN";
  const doc = name => `${github}/blob/main/docs/${name}${zh ? ".zh-CN" : ""}.md`;
  const privacy = `${github}/blob/main/PRIVACY${zh ? ".zh-CN" : ""}.md`;
  const contribute = `${github}/blob/main/CONTRIBUTING.md`;
  const githubNav = `<a class="github-nav" href="${github}" ${newTab}>GitHub${icon("northeast")}</a>`;
  const serialized = JSON.stringify({ steps: t.steps, copy: t.copy, copied: t.copied, copyFailed: t.copyFailed, menu: t.menu, closeMenu: t.closeMenu }).replaceAll("<", "\\u003c");
  return `<!doctype html>
<html lang="${t.lang}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light"><meta name="theme-color" content="#ffffff"><title>${t.title}</title><meta name="description" content="${t.description}"><link rel="canonical" href="https://deepzora.app${t.path}"><link rel="alternate" hreflang="zh-CN" href="https://deepzora.app/"><link rel="alternate" hreflang="en" href="https://deepzora.app/en/"><link rel="alternate" hreflang="x-default" href="https://deepzora.app/"><meta property="og:type" content="website"><meta property="og:site_name" content="Deepzora"><meta property="og:locale" content="${t.locale}"><meta property="og:title" content="${t.title}"><meta property="og:description" content="${t.description}"><meta property="og:url" content="https://deepzora.app${t.path}"><meta property="og:image" content="https://deepzora.app/assets/app-icon.png"><meta name="twitter:card" content="summary"><meta name="twitter:title" content="${t.title}"><meta name="twitter:description" content="${t.description}"><link rel="icon" href="/assets/favicon.png" type="image/png"><link rel="preload" href="/assets/manrope-latin.woff2" as="font" type="font/woff2" crossorigin><link rel="stylesheet" href="${escape(stylesheetURL)}"><script type="application/ld+json">${JSON.stringify({ "@context": "https://schema.org", "@type": "SoftwareApplication", name: "Deepzora", applicationCategory: "DeveloperApplication", operatingSystem: "macOS, Windows, Linux", url: "https://deepzora.app/", downloadUrl: `${r2}/`, softwareVersion: release.version, license: `${github}/blob/main/LICENSE`, description: t.description })}</script><script id="page-content" type="application/json">${serialized}</script><script src="${scriptURL}" defer></script></head>
<body><a class="skip-link" href="#main">${t.skip}</a><header class="site-header"><div class="header-inner"><a class="brand" href="${t.path}" aria-label="Deepzora">${brand}</a><nav class="desktop-nav" aria-label="${zh ? "主要导航" : "Main navigation"}"><a href="#features">${t.nav[0]}</a><a href="#workflow">${t.nav[1]}</a><a href="#docs">${t.nav[2]}</a><a href="#download">${t.nav[3]}</a>${githubNav}</nav><div class="header-actions"><a class="language-switch" href="${t.otherPath}" lang="${t.otherLang}" hreflang="${t.otherLang}" data-language-switch>${icon("globe")}<span>${t.switchLabel}</span></a><a class="button button-small header-cta" href="#download">${t.headerDownload}${icon("arrow")}</a><button class="menu-toggle" type="button" aria-label="${t.menu}" aria-expanded="false" aria-controls="mobile-nav"><span></span><span></span></button></div></div><nav class="mobile-nav" id="mobile-nav" aria-label="${zh ? "移动端导航" : "Mobile navigation"}" hidden><a href="#features">${t.nav[0]}</a><a href="#workflow">${t.nav[1]}</a><a href="#docs">${t.nav[2]}</a><a href="#download">${t.nav[3]}</a>${githubNav}</nav></header>
<main id="main"><section class="hero section"><a class="release-pill" href="${github}/releases/tag/desktop-v${release.version}" ${newTab}><span class="release-dot"></span><span>${t.release}</span><span class="pill-version">v${release.version}</span>${icon("arrow")}</a><p class="eyebrow hero-eyebrow">${t.openSource}</p><h1>${t.hero[0]}<br><span>${t.hero[1]}</span></h1><p class="hero-intro">${t.intro.replace("\n", "<br>")}</p><div class="hero-actions"><a class="button" href="#download">${icon("download")}${t.primary}</a><a class="button button-quiet" href="${github}" ${newTab}>${icon("github")}${t.secondary}</a></div><p class="platform-line">${icon("apple")}${icon("windows")}${icon("linux")}<span>${t.platformLine}</span></p></section>
${demo(t)}
<section class="features-section section" id="features" aria-labelledby="features-title"><div class="section-head"><p class="eyebrow">${t.benefitsKicker}</p><h2 id="features-title">${t.benefitsTitle[0]}<br><span>${t.benefitsTitle[1]}</span></h2><p>${t.benefitsText}</p></div><div class="feature-grid">${t.features.map((feature, i) => `<article class="feature"><div class="feature-top">${icon(feature.icon)}</div><h3>${feature.title}</h3><p>${feature.text}</p><span class="feature-tag">${feature.tag}</span></article>`).join("")}</div></section>
<section class="workflow-section section" id="workflow" aria-labelledby="workflow-title"><div class="section-head"><p class="eyebrow">${t.workflowKicker}</p><h2 id="workflow-title">${t.workflowTitle}</h2><p>${t.workflowText}</p></div><div class="workflow-grid">
  <article>
    <h3>${t.taskTitle}</h3>
    <p>${t.taskText}</p>
    <div class="example-task">
      <div class="example-task-bar">
        <span>${icon("folder")}${t.taskLabel}</span>
        <button type="button" data-copy>${icon("copy")}<span>${t.copy}</span></button>
      </div>
      <p id="example-task-text">${escape(t.exampleTask)}</p>
      <span class="copy-status" aria-live="polite" id="copy-status"></span>
    </div>
    <a class="text-link" href="${doc("GUIDE")}" ${newTab}>${t.taskLink}${icon("arrow")}</a>
  </article>
</div>
<div class="extensions"><div><p class="eyebrow">${t.extensionKicker}</p><h3>${t.extensionTitle}</h3><p>${t.extensionText}</p><a class="text-link" href="${doc("EXTENSIONS")}" ${newTab}>${t.extensionLink}${icon("arrow")}</a></div><div class="extension-tokens"><div><span class="extension-symbol">⌘</span><strong>MCP</strong><small>${t.extensionLabels[0]}</small></div><span class="connector" aria-hidden="true">+</span><div><span class="extension-symbol skills-symbol">✳</span><strong>Skills</strong><small>${t.extensionLabels[1]}</small></div><span class="connector" aria-hidden="true">+</span><div><span class="extension-symbol">${icon("code")}</span><strong>ACP</strong><small>${t.extensionLabels[2]}</small></div></div></div></section>
${download(t, release)}
<section class="faq-section section" aria-labelledby="faq-title"><div class="section-head"><p class="eyebrow">${t.faqKicker}</p><h2 id="faq-title">${t.faqTitle}</h2></div><div class="faq-list">${t.faqs.map(([question, answer]) => `<details><summary>${question}<span class="faq-plus" aria-hidden="true">+</span></summary><p>${answer}</p></details>`).join("")}</div></section>
<section class="docs-section section" id="docs" aria-labelledby="docs-title"><div><p class="eyebrow">${zh ? "文档与资源" : "DOCS & RESOURCES"}</p><h2 id="docs-title">${t.docsTitle}</h2><p>${t.docsText}</p></div><div class="docs-links">${[doc("GUIDE"), doc("MODEL_SETTINGS"), doc("TOOL_APPROVAL_MODES"), `${github}/releases`].map((url, i) => `<a href="${url}" ${newTab}>${t.docsLinks[i]}${icon("northeast")}</a>`).join("")}</div></section>
<section class="community-section section" id="community" aria-labelledby="community-title"><div><p class="eyebrow">${t.communityKicker}</p><h2 id="community-title">${t.communityTitle}</h2><p>${t.communityText}</p></div><div class="community-actions"><a class="button button-quiet" href="${github}" ${newTab}>${icon("github")}${t.communityRepository}${icon("northeast")}</a><div class="community-links"><a href="${github}/issues" ${newTab}>${t.communityIssue}${icon("northeast")}</a><a href="${contribute}" ${newTab}>${t.communityContribute}${icon("northeast")}</a></div></div></section>
</main>
<footer class="site-footer section"><div class="footer-main"><div><a class="brand" href="${t.path}" aria-label="Deepzora">${brand}</a><p>${t.footerTagline}</p></div><nav aria-label="${zh ? "页脚导航" : "Footer navigation"}"><a href="${github}" ${newTab}>${t.footerRepository}</a><a href="${contribute}" ${newTab}>${t.footerContribute}</a>${[doc("GUIDE"), `${github}/releases`, `${github}/issues`, privacy, `${github}/blob/main/LICENSE`].map((url, i) => `<a href="${url}" ${newTab}>${t.footerLinks[i]}</a>`).join("")}</nav></div><div class="footer-bottom"><p>${t.footerAbout}</p><span>${t.footerLicense}</span><a href="#" aria-label="${t.top}">↑</a></div></footer></body></html>`;
}
