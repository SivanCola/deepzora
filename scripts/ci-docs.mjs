import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { posix, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const markdown = /\.md$/i;

// Only local, repository-backed links are deterministic on an offline runner.
// Ignore example code, external links and in-page fragments.
function* links(text) {
  let fence;
  for (const line of text.split(/\r?\n/)) {
    const marker = line.match(/^\s*(`{3,}|~{3,})/)?.[1];
    if (marker) {
      if (!fence) fence = marker;
      else if (marker.startsWith(fence)) fence = undefined;
      continue;
    }
    if (fence) continue;
    const prose = line.replace(/(`+).*?\1/g, "");
    for (const match of prose.matchAll(/(?:\]\(\s*|^\s*\[[^\]]+\]:\s*)(?:<([^>]+)>|((?:[^\s()]|\([^()]*\))+))/g)) {
      const href = (match[1] ?? match[2]).split(/[?#]/)[0];
      if (href && !/^(?:[a-z][a-z0-9+.-]*:|\/\/)/i.test(href)) yield decodeURIComponent(href);
    }
  }
}

export function checkDocs(cwd = process.cwd()) {
  const tracked = new Set(execFileSync("git", ["ls-files", "-z"], { cwd, encoding: "utf8", maxBuffer: 16 * 1024 ** 2 })
    .split("\0").filter(Boolean));
  const targets = new Set(tracked);
  for (const file of tracked) {
    for (let dir = posix.dirname(file); !targets.has(dir); dir = posix.dirname(dir)) targets.add(dir);
  }
  const errors = [];
  let count = 0;
  for (const file of tracked) {
    if (!markdown.test(file)) continue;
    const contents = readFileSync(resolve(cwd, file), "utf8");
    count++;
    if (!contents.trim() || contents.includes("\0")) errors.push(file + " is empty or contains binary data");
    for (const link of links(contents)) {
      const target = posix.normalize(link.startsWith("/") ? link.slice(1) : posix.join(posix.dirname(file), link)).replace(/\/$/, "");
      if (targets.has(target)) continue;
      errors.push(file + " points to missing file " + link);
    }
  }
  if (errors.length) throw new Error(errors.join("\n"));
  console.log("Checked " + count + " Markdown documents for content and local links");
}

if (process.argv[1] && fileURLToPath(import.meta.url) === resolve(process.argv[1])) checkDocs();
