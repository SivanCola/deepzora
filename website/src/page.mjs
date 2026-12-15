import { demo } from "./demo.mjs";
import { icon } from "./icons.mjs";

const github = "https://github.com/SivanCola/deepzora";
const r2 = "https://downloads.deepzora.app";
const site = "https://deepzora.app";
const newTab = 'target="_blank" rel="noopener noreferrer"';
const brand = '<img src="/assets/brand-symbol.svg" width="36" height="33" alt=""><span>Deepzora</span>';
const systems = {
  macos: { title: "macOS", icon: "apple", files: ["macOS-arm64.dmg", "macOS-x64.dmg", "macOS-universal.dmg"] },
  windows: { title: "Windows", icon: "windows", files: ["Windows-x64-Setup.exe", "Windows-arm64-Setup.exe"] },
  linux: { title: "Linux", icon: "linux", files: ["Linux-x64.deb", "Linux-x64.tar.gz"] },
};

function escape(value) {
  return String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
}

function head(t, release, stylesheetURL, scriptURL) {
  const app = {
    "@context": "https://schema.org", "@type": "SoftwareApplication",
    name: "Deepzora", applicationCategory: "DeveloperApplication", operatingSystem: "macOS, Windows, Linux",
    url: site + t.path, downloadUrl: site + t.path + "#download", softwareVersion: release.version,
    license: github + "/blob/main/LICENSE", description: t.description,
  };
  return `<head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <meta name="color-scheme" content="light">
    <meta name="theme-color" content="#ffffff">
    <title>${escape(t.title)}</title>
    <meta name="description" content="${escape(t.description)}">
    <link rel="canonical" href="${site}${t.path}">
    <link rel="alternate" hreflang="zh-CN" href="${site}/">
    <link rel="alternate" hreflang="en" href="${site}/en/">
    <link rel="alternate" hreflang="x-default" href="${site}/">
    <meta property="og:type" content="website">
    <meta property="og:site_name" content="Deepzora">
    <meta property="og:locale" content="${t.locale}">
    <meta property="og:title" content="${escape(t.title)}">
    <meta property="og:description" content="${escape(t.description)}">
    <meta property="og:url" content="${site}${t.path}">
    <meta property="og:image" content="${site}/assets/app-icon.png">
    <meta name="twitter:card" content="summary">
    <meta name="twitter:title" content="${escape(t.title)}">
    <meta name="twitter:description" content="${escape(t.description)}">
    <link rel="icon" href="/assets/favicon.png" type="image/png">
    <link rel="preload" href="/assets/manrope-latin.woff2" as="font" type="font/woff2" crossorigin>
    <link rel="stylesheet" href="${escape(stylesheetURL)}">
    <script type="application/ld+json">${JSON.stringify(app).replaceAll("<", "\\u003c")}</script>
    <script src="${escape(scriptURL)}" defer></script>
  </head>`;
}

function header(t, guide) {
  return `<a class="skip-link" href="#main">${t.skip}</a>
    <header class="site-header">
      <div class="header-inner section">
        <a class="brand" href="${t.path}">${brand}</a>
        <button class="menu-toggle" type="button" aria-label="${t.menu}" data-close="${t.closeMenu}" aria-expanded="false" aria-controls="navigation" hidden>${icon("menu")}${icon("close")}</button>
        <nav class="navigation" aria-label="${t.navigation}" id="navigation">
          ${Object.entries(t.nav).map(([id, label]) => `<a href="#${id}">${label}</a>`).join("")}
          <a href="${guide}" ${newTab}>${t.docs}</a>
        </nav>
        <div class="header-actions">
          <a class="language-switch" href="${t.otherPath}" lang="${t.otherLang}" hreflang="${t.otherLang}" data-language-switch>${icon("globe")}${t.switchLabel}</a>
          <a class="github-link" href="${github}" aria-label="GitHub" ${newTab}>${icon("github")}<span>GitHub</span></a>
        </div>
      </div>
    </header>`;
}

function hero(t, releaseLink, version, hasCLI) {
  return `<div class="hero">
    <div class="hero-copy">
      <h1>${t.hero}</h1>
      <p>${escape(t.intro)}</p>
      <div class="hero-actions">
        <a class="button hero-action" href="#download">${icon("download")}${t.primary}</a>
        <a class="button button-quiet" href="#demo" data-tour>${icon("circle-play")}${t.tour}</a>
      </div>
      <div class="platforms">
        ${Object.entries(systems).map(([key, os]) => `<a href="#download" data-platform="${key}">${icon(os.icon)}${os.title}</a>`).join("")}
        ${hasCLI ? `<a class="hero-cli" href="#cli">${t.installCLI}${icon("chevron")}</a>` : ""}
        <a class="release" href="${releaseLink}" ${newTab}><span class="sr-only">${t.release} </span>v${version}</a>
      </div>
    </div>
    ${demo(t.demo, brand)}
  </div>`;
}

function copyBlock(t, label, body) {
  return `<div class="example">
    <div class="example-heading">${label}
      <button type="button" data-copy data-success="${t.copied}" data-error="${t.copyFailed}" hidden>${icon("copy")}<span>${t.copy}</span><span class="sr-only"> ${label}</span></button>
    </div>
    ${body}
    <span aria-live="polite" class="copy-status"></span>
  </div>`;
}

function example(t, task, id) {
  return copyBlock(t, t.taskLabel, `<p id="${id}">${escape(task)}</p>`);
}

function command(t, label, text) {
  return copyBlock(t, label, `<code>${escape(text)}</code>`);
}

function templates(t, doc) {
  const names = ["software", "review", "design", "research"];
  return `<section id="templates" class="templates section" aria-labelledby="templates-title">
    <div>
      <h2 id="templates-title">${t.templatesTitle}</h2>
      <p>${t.templatesIntro}</p>
      <a class="text-link" href="${doc("TEAM")}" ${newTab}>${t.teamGuide}${icon("northeast")}</a>
    </div>
    <div>
      <div class="tabs" role="tablist" aria-label="${t.templatesTitle}" hidden>
        ${names.map((name, i) => `<button type="button" role="tab" id="template-${name}" aria-controls="roles-${name}" aria-selected="false">${t.templates[i][0]}</button>`).join("")}
      </div>
      ${t.templates.map(([title, roles, task], i) => `<div class="roles" id="roles-${names[i]}" aria-labelledby="template-${names[i]}" tabindex="0">
        <h3>${title}</h3>
        <strong>${icon("team")}${roles}</strong>
        ${example(t, task, `prompt-${names[i]}`)}
      </div>`).join("")}
    </div>
  </section>`;
}

function features(t, doc) {
  const guides = ["MODEL_SETTINGS", "TOOL_APPROVAL_MODES", "TEAM"];
  return `<section class="features section" id="features" aria-label="${t.featuresTitle}">
    ${t.features.map((feature, i) => `<article>
      <h2>${icon(["model", "shield", "terminal"][i])}${feature.title}</h2>
      <p>${feature.text}</p>
      <a class="text-link" href="${doc(guides[i])}" ${newTab}>${feature.link}${icon("northeast")}</a>
    </article>`).join("")}
  </section>`;
}

function packages(t, release, os, system) {
  const { names, note } = t.packages[os];
  return `<div class="os-panel" id="packages-${os}" aria-labelledby="os-${os}">
    <h4>${system.title}</h4>
    <p class="os-note">${note}</p>
    ${system.files.map((suffix, index) => {
      const file = release.files.find(f => f.name === `Deepzora-${release.version}-${suffix}`);
      const format = suffix.slice(suffix.indexOf(".") + 1).toUpperCase();
      return `<div class="package">
        <div><strong>${names[index]}</strong><span>${format} · ${(file.size / 1024 ** 2).toFixed(1)} MB</span></div>
        <a class="button package-button" href="${file.url}" aria-label="${t.downloadAction} ${system.title} · ${names[index]} (${format})">${icon("download")}${t.downloadAction}</a>
      </div>`;
    }).join("")}
  </div>`;
}

function instructions(title, steps, extra = "") {
  return `<div class="workflow"${extra ? ' id="workflow"' : ""}>
    <h3>${title}</h3>
    <ol>${steps.map(([label, text]) => `<li><h4>${label}</h4><p>${text}</p></li>`).join("")}</ol>
    ${extra}
  </div>`;
}

function desktop(t, release, releaseLink) {
  return `<div class="download">
    <h3>${t.downloadTitle} <a href="${releaseLink}" ${newTab}>v${release.version}</a></h3>
    <div class="tabs" role="tablist" aria-label="${t.platforms}" hidden>
      ${Object.entries(systems).map(([os, system]) => `<button type="button" id="os-${os}" role="tab" aria-controls="packages-${os}" aria-selected="false" data-os="${os}">${icon(system.icon)}${system.title}</button>`).join("")}
    </div>
    ${Object.entries(systems).map(([os, system]) => packages(t, release, os, system)).join("")}
    <div class="download-foot">
      <a class="text-link" href="${r2}/" ${newTab}>${t.allDownloads}${icon("northeast")}</a>
      <a class="text-link" href="${releaseLink}" ${newTab}>${t.githubFallback}${icon("northeast")}</a>
    </div>
  </div>
  ${instructions(t.workflowTitle, t.steps, example(t, t.templates[1][2], "example-task-text"))}`;
}

function cliDownloads(t, files, doc) {
  const links = files.map(file => {
    const label = file.name === "SHA256SUMS" ? t.checksums : file.name
      .replace(/^deepzora-/, "").replace(/\.(tar\.gz|zip)$/, "")
      .replace("darwin-", "macOS ").replace("windows-", "Windows ").replace("linux-", "Linux ")
      .replace("amd64", "x64").replace("arm64", "ARM64");
    return `<a class="text-link" href="${file.url}">${label}${icon("download")}</a>`;
  });
  return `<div>
    <h3>${t.cli.title}</h3>
    <p>${t.cli.intro}</p>
    ${command(t, "npm", "npm install -g @sivancola/deepzora")}
    ${command(t, "Homebrew · macOS", "brew install --cask SivanCola/deepzora/deepzora")}
    <h4>${t.cli.files}</h4>
    <p>${t.cli.unpack}</p>
    <div class="archive-links">${links.join("")}</div>
  </div>
  <div>
    <h3>${t.cli.start}</h3>
    ${command(t, t.cli.setup, "deepzora setup")}
    ${command(t, t.cli.interactive, "deepzora")}
    ${command(t, t.cli.once, `deepzora run "${t.cli.task}"`)}
    <a class="text-link" href="${doc("CLI")}" ${newTab}>${t.cliGuide}${icon("northeast")}</a>
  </div>`;
}

function integration(t, mode, doc) {
  const info = t[mode];
  const web = mode === "web";
  return `<div>
    <h3>${info.title}</h3>
    <p>${info.intro}</p>
    ${command(t, info.command, web ? "deepzora web" : "deepzora acp")}
    <div class="integration-links">
      <a class="text-link" href="#cli">${t.installCLI}${icon("chevron")}</a>
      <a class="text-link" href="${doc(web ? "CLI" : "ACP")}" ${newTab}>${info.guide}${icon("northeast")}</a>
    </div>
  </div>
  ${instructions(info.heading, info.steps)}`;
}

function download(t, release, releaseLink, cli, doc) {
  const panels = { desktop: desktop(t, release, releaseLink) };
  if (cli.length) {
    panels.cli = cliDownloads(t, cli, doc);
    panels.web = integration(t, "web", doc);
    panels.editor = integration(t, "editor", doc);
  }
  return `<section class="getting-started" id="download" aria-labelledby="ways-title">
    <div class="section" id="ways">
      <h2 id="ways-title">${t.waysTitle}</h2>
      ${cli.length ? `<div class="tabs methods" role="tablist" aria-label="${t.waysTitle}" hidden>
        ${Object.keys(panels).map(mode => `<button type="button" role="tab" id="method-${mode}" aria-controls="${mode}" aria-selected="false">${t.ways[mode]}</button>`).join("")}
      </div>` : ""}
      ${Object.entries(panels).map(([mode, body]) => `<div class="method" id="${mode}"${cli.length ? ` aria-labelledby="method-${mode}"` : ""}>${body}</div>`).join("")}
    </div>
  </section>`;
}

function faq(t, links) {
  return `<section class="faq section" id="faq" aria-labelledby="faq-title">
    <h2 id="faq-title">${t.faqTitle}</h2>
    <div>${t.faqs.map(([question, answer], i) => `<details>
      <summary>${question}${icon("chevron")}</summary>
      <p>${answer}</p>
      <a class="text-link" href="${links[i]}" ${newTab}>${t.more[i]}${icon("northeast")}</a>
    </details>`).join("")}</div>
  </section>`;
}

function footer(t, links) {
  return `<footer class="site-footer" id="docs">
    <div class="section">
      <div class="footer-row">
        <a class="brand" href="${t.path}">${brand}</a>
        <nav id="community" aria-label="${t.resources}">${links.map((url, i) => `<a href="${url}" ${newTab}>${t.footerLinks[i]}</a>`).join("")}</nav>
        <a class="to-top" href="#main" aria-label="${t.top}">${icon("up")}</a>
      </div>
      <p>${t.footerAbout}</p>
    </div>
  </footer>`;
}

export function renderPage(t, release, stylesheetURL = "/styles.css", scriptURL = "/app.js") {
  const repoFile = name => `${github}/blob/main/${name}${t.lang === "zh-CN" ? ".zh-CN" : ""}.md`;
  const doc = name => repoFile(`docs/${name}`);
  const privacy = repoFile("PRIVACY");
  const license = github + "/blob/main/LICENSE";
  const cli = release.files.filter(file => file.tag === `v${release.version}`);
  const releaseLink = `${github}/releases/tag/desktop-v${release.version}`;
  return `<!doctype html>
<html lang="${t.lang}">
${head(t, release, stylesheetURL, scriptURL)}
<body>
  ${header(t, doc("GUIDE"))}
  <main id="main">
    ${hero(t, releaseLink, release.version, cli.length > 0)}
    ${templates(t, doc)}
    ${features(t, doc)}
    ${download(t, release, releaseLink, cli, doc)}
    ${faq(t, [license, privacy, doc("TEAM"), doc("CHECKPOINTS"), doc("EXTENSIONS")])}
  </main>
  ${footer(t, [doc("GUIDE"), github + "/releases", github + "/issues", github + "/blob/main/CONTRIBUTING.md", privacy, license])}
</body>
</html>`;
}
