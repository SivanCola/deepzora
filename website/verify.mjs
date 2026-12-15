import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFile, stat } from 'node:fs/promises';
import { resolve } from 'node:path';
import { build, root, dist } from './build.mjs';

const release = await build();
const stylesheet = await readFile(resolve(dist, 'styles.css'));
const stylesheetURL = `/styles.css?v=${createHash('sha256').update(stylesheet).digest('hex').slice(0, 12)}`;
for (const [, asset] of stylesheet.toString().matchAll(/url\(['"]?\/(assets\/[\w.-]+)['"]?\)/g)) {
  assert((await stat(resolve(dist, asset))).isFile(), `Missing stylesheet asset ${asset}`);
}
const installers = release.files.filter(file => /\.(dmg|exe|deb)$|-Linux-x64\.tar\.gz$/.test(file.name)).map(file => file.url);
assert.equal(installers.length, 7);
for (const [page, lang] of [['index.html', 'zh-CN'], ['en/index.html', 'en']]) {
  const html = await readFile(resolve(dist, page), 'utf8');
  assert(html.includes(`<html lang="${lang}">`));
  assert(html.includes(`rel="stylesheet" href="${stylesheetURL}"`), 'Stylesheet URL must identify the deployed CSS contents');
  assert.equal([...html.matchAll(/<h1>/g)].length, 1);
  assert(!/undefined|TODO|Lorem ipsum/.test(html));
  const ids = [...html.matchAll(/\bid="([^"]+)"/g)].map(match => match[1]);
  assert.equal(ids.length, new Set(ids).size, 'Duplicate IDs');
  for (const [, id] of html.matchAll(/aria-(?:controls|labelledby)="([^"]+)"/g)) {
    assert(ids.includes(id), `Missing control or label target ${id}`);
  }
  for (const os of ['macos', 'windows', 'linux']) {
    assert(html.includes(`data-platform="${os}"`) && ids.includes(`os-${os}`) && ids.includes(`packages-${os}`), `Missing platform choice ${os}`);
  }
  for (const name of ['code', 'team', 'terminal']) {
    assert(ids.includes(`tab-${name}`) && ids.includes(`view-${name}`), `Missing interactive view ${name}`);
  }
  assert(html.includes('href="#demo" data-tour'), 'Missing guided team demo');
  assert.match(html, /id="tab-code" aria-controls="view-code" aria-selected="true"/);
  for (const name of ['software', 'review', 'design', 'research']) {
    assert(ids.includes(`template-${name}`) && ids.includes(`roles-${name}`) && ids.includes(`prompt-${name}`), `Missing team template ${name}`);
  }
  const cli = release.files.filter(file => file.tag === `v${release.version}`);
  const hasCLI = cli.length > 0;
  assert.equal([...html.matchAll(/data-copy /g)].length, hasCLI ? 12 : 5, 'Each prompt and command must have a copy button');
  assert.equal(html.includes('class="hero-cli" href="#cli"'), hasCLI);
  for (const mode of ['desktop', 'cli', 'web', 'editor']) {
    assert.equal(ids.includes(mode), mode === 'desktop' || hasCLI);
    assert.equal(html.includes(`id="method-${mode}" aria-controls="${mode}"`), hasCLI);
  }
  for (const guide of ['TEAM', 'MODEL_SETTINGS', ...(hasCLI ? ['CLI', 'ACP'] : [])]) {
    assert(html.includes(`/docs/${guide}${lang === 'zh-CN' ? '.zh-CN' : ''}.md`), `Missing localized ${guide} guide`);
  }
  for (const command of ['deepzora setup', 'deepzora', 'deepzora web', 'deepzora acp']) {
    assert.equal(html.includes(`<code>${command}</code>`), hasCLI, `Unexpected availability for ${command}`);
  }
  for (const match of html.matchAll(/(?:href|src)="([^"]+)"/g)) {
    const value = match[1];
    if (value.startsWith('#') && value.length > 1) assert(ids.includes(value.slice(1)), `Missing anchor ${value}`);
    if (value.startsWith('/')) {
      const pathname = new URL(value, 'https://deepzora.app').pathname;
      const path = resolve(dist, `.${pathname}`, pathname.endsWith('/') ? 'index.html' : '');
      assert((await stat(path)).isFile(), `Missing local asset ${value}`);
    }
    if (value.startsWith('https://downloads.deepzora.app/') && value !== 'https://downloads.deepzora.app/') assert(release.files.some(file => file.url === value), `Unknown R2 asset ${value}`);
    const repoFile = value.match(/^https:\/\/github.com\/SivanCola\/deepzora\/blob\/main\/(.+)$/);
    if (repoFile) assert((await stat(resolve(root, '..', repoFile[1]))).isFile(), `Broken documentation link ${value}`);
  }
  const downloads = [...html.matchAll(/class="button package-button" href="([^"]+)"/g)].map(match => match[1]);
  assert.deepEqual(downloads.sort(), [...installers].sort(), 'Offer every desktop package exactly once');
  assert(!/href="[^"]*Windows-[^"]*-Portable\.zip/.test(html), 'Windows downloads must offer installers only');
  assert(html.includes('aria-live="polite"'));
  assert.equal(html.includes('npm install -g @sivancola/deepzora'), cli.length > 0);
  assert.equal(html.includes('brew install --cask SivanCola/deepzora/deepzora'), cli.length > 0);
  for (const file of cli) assert(html.includes(file.url), `Missing CLI download ${file.name}`);
  assert(html.includes('id="example-task-text"') && html.includes('data-copy'), 'Desktop example task must be copyable');
  assert(/src="\/app\.js\?v=[a-f0-9]{12}" defer/.test(html), 'Version the interactive script with the page');
  console.log(`Verified ${page}: localized content, navigation, assets, docs, seven R2 downloads, Windows installers only`);
}
