import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import test from 'node:test';
import { build, dist } from './build.mjs';
import { loadRelease, loadVerifiedRelease, sha256, validateRelease, versionAtLeast } from './release.mjs';

const snapshot = JSON.parse(await readFile(new URL('./src/release.json', import.meta.url), 'utf8'));
function fixture(version = '0.0.10') {
  const release = JSON.parse(JSON.stringify(snapshot).replaceAll(snapshot.version, version));
  if (version === '0.0.11' || version === '0.0.12') release.files = release.files.filter(file => file.tag.startsWith('desktop-'));
  const bytes = JSON.stringify(release);
  const pointer = { schema: 1, version, sourceSHA: release.sourceSHA, inventory: { url: `https://downloads.deepzora.app/desktop/desktop-v${version}/mirror.json`, size: Buffer.byteLength(bytes), sha256: sha256(bytes) } };
  const calls = [];
  const fetcher = async (url, options) => {
    calls.push([url, options]);
    return new Response(url.includes('/website/latest.json?') ? JSON.stringify(pointer) : bytes);
  };
  return { release, pointer, bytes, fetcher, calls };
}

for (const version of ['0.0.11', '0.0.12']) {
  test(`Desktop-only ${version} builds both languages and every download from the same inventory`, async () => {
    const f = fixture(version);
    const release = await build({ env: { CF_PAGES: '1', CF_PAGES_BRANCH: 'main', CF_PAGES_COMMIT_SHA: 'a'.repeat(40) }, fetcher: f.fetcher });
    assert.equal(release.version, version);
    assert.equal(release.files.length, 23);
    assert(release.files.every(file => file.tag === `desktop-v${version}`));
    assert.equal(f.calls.length, 2);
    for (const page of ['index.html', 'en/index.html']) {
      const html = await readFile(`${dist}/${page}`, 'utf8');
      assert(html.includes(`v${version}`));
      assert.doesNotMatch(html, /npm (?:i|install) -g|brew install|\/cli\/v|@sivancola\/deepzora|Portable\.zip/);
      assert.doesNotMatch(html, /desktop-v0\.0\.2/);
      assert.match(html, /id="desktop"/);
      assert.doesNotMatch(html, /id="method-|href="#cli"|<code>deepzora (web|acp|setup)/);
      for (const file of release.files.filter(file => /\.(dmg|exe|deb)$/.test(file.name))) assert(html.includes(file.url));
    }
    const metadata = JSON.parse(await readFile(`${dist}/release.json`, 'utf8'));
    assert.equal(metadata.version, release.version);
    assert.equal(metadata.commitSHA, 'a'.repeat(40));
    assert.deepEqual(metadata.files, release.files);
  });
}

test('combined releases include verified CLI downloads, checksums and both package managers', async () => {
  const f = fixture('0.0.13');
  const release = await build({ env: { WEBSITE_RELEASE_SOURCE: 'r2' }, fetcher: f.fetcher });
  const cli = release.files.filter(file => file.tag === 'v0.0.13');
  assert.equal(cli.length, 7);
  for (const page of ['index.html', 'en/index.html']) {
    const html = await readFile(`${dist}/${page}`, 'utf8');
    assert(html.includes('npm install -g @sivancola/deepzora'));
    assert(html.includes('brew install --cask SivanCola/deepzora/deepzora'));
    for (const file of cli) assert(html.includes(file.url));
    assert.match(html, /class="hero-cli" href="#cli"/);
    for (const mode of ['desktop', 'cli', 'web', 'editor']) {
      assert(html.includes(`id="method-${mode}" aria-controls="${mode}"`));
      assert(html.includes(`id="${mode}" aria-labelledby="method-${mode}"`));
    }
    assert.match(html, /<code>deepzora setup<\/code>/);
    assert.match(html, /<code>deepzora run &quot;.+&quot;<\/code>/);
    for (const [mode, command] of [['web', 'web'], ['editor', 'acp']]) {
      const panel = html.split(`class="method" id="${mode}"`)[1].split('</section>')[0].split('class="method"')[0];
      assert(panel.includes(`<code>deepzora ${command}</code>`));
      assert(panel.includes('href="#cli"'));
      assert(!panel.includes('downloads.deepzora.app/'));
    }
  }
  for (const file of cli) {
    assert.throws(() => validateRelease({ ...release, files: release.files.filter(item => item !== file) }), /Missing CLI download/);
  }
});

test('older inventories remain readable and a Desktop-only inventory must be complete', async () => {
  const old = fixture('0.0.10');
  assert.equal((await loadVerifiedRelease(old)).files.length, 30);
  const { release } = fixture('0.0.11');
  const archive = JSON.parse(JSON.stringify(old.release.files.at(-1)).replaceAll('0.0.10', release.version));
  assert.throws(() => validateRelease({ ...release, files: [...release.files, archive] }), /Invalid R2 URL/);
  for (const name of ['latest.json', 'Deepzora-0.0.11-macOS-x64.zip', 'Deepzora-0.0.11-Windows-arm64-Setup.exe.minisig']) {
    assert.throws(() => validateRelease({ ...release, files: release.files.filter(file => file.name !== name) }), /Missing download/);
  }
});

test('local and PR previews stay offline; production fails closed instead of falling back', async () => {
  const unavailable = async () => { throw new Error('network unavailable'); };
  assert.equal((await loadRelease({}, unavailable)).version, snapshot.version);
  assert.equal((await loadRelease({ CF_PAGES: '1', CF_PAGES_BRANCH: 'feature' }, unavailable)).version, snapshot.version);
  await assert.rejects(loadRelease({ CF_PAGES: '1', CF_PAGES_BRANCH: 'main' }, unavailable), /network unavailable/);
  await assert.rejects(loadRelease({ CF_PAGES: '1', CF_PAGES_BRANCH: 'main', WEBSITE_RELEASE_SOURCE: 'snapshot' }, unavailable), /Production must/);
  await assert.rejects(loadRelease({ WEBSITE_RELEASE_SOURCE: 'unknown' }, unavailable), /Unknown/);
});

test('production rejects missing, corrupted, redirected, mismatched and older inventories', async () => {
  await assert.rejects(loadVerifiedRelease({ fetcher: async () => new Response('', { status: 404 }) }), /HTTP 404/);
  for (const mutate of [
    p => { p.inventory.sha256 = 'a'.repeat(64); },
    p => { p.inventory.size += 1; },
    p => { p.sourceSHA = 'b'.repeat(40); },
    p => { p.inventory.url = 'https://example.com/mirror.json'; },
    p => { p.version = '0.0.10-rc.1'; },
  ]) {
    const f = fixture(); mutate(f.pointer);
    await assert.rejects(loadVerifiedRelease({ fetcher: f.fetcher }));
  }
  const older = fixture('0.0.1');
  await assert.rejects(loadVerifiedRelease({ fetcher: older.fetcher }), /downgrade/);
  const f = fixture();
  await loadVerifiedRelease({ fetcher: f.fetcher });
  assert(f.calls.every(([, options]) => options.redirect === 'error'));
  assert.equal(versionAtLeast('0.0.10', '0.0.2'), true);
  assert.equal(versionAtLeast('0.0.2', '0.0.10'), false);
});

test('installer identities must match the release version and canonical R2 and GitHub paths', () => {
  for (const mutate of [
    r => { r.files[0].url = 'https://example.com/installer'; },
    r => { r.files[0].key = 'desktop/desktop-v0.0.1/installer'; },
    r => { r.files[0].source = 'https://example.com/installer'; },
    r => { r.files[0].name = '../installer'; },
    r => { r.files[0].size = 0; },
    r => { r.files = r.files.slice(1); },
    r => { r.files.push(r.files[0]); },
  ]) {
    const copy = structuredClone(snapshot); mutate(copy);
    assert.throws(() => validateRelease(copy));
  }
});
