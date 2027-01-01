#!/usr/bin/env node
// Checks the READMEs in all languages against README.md, without running anything from them:
//   - the line for changing the language names all of them, and links all but the one of the file
//   - headings have the same levels, and the code blocks between them are the same, character by character. Only the text in
//     the diagram (mermaid) is translated
//   - links lead to a file of this repository, and to a heading that exists there. Addresses on the web are not opened
// Run it in the folder of the repository.
import { existsSync, readFileSync } from 'node:fs';
import { posix } from 'node:path';

const LANGUAGES = {
  'README.md': 'English',
  'README.zh-CN.md': '中文',
  'README.ja.md': '日本語',
  'README.ko.md': '한국어',
  'README.fr.md': 'Français',
  'README.pt.md': 'Português',
  'README.es.md': 'Español',
  'README.de.md': 'Deutsch',
  'README.it.md': 'Italiano',
};
const READMES = Object.keys(LANGUAGES);
const LINK = /\[((?:[^[\]]|\[[^[\]]*\])*)\]\(\s*<?([^()\s>]+)>?(?:\s+"[^"]*")?\s*\)/g;

let failed = 0;
function report(name, expected, actual) {
  const ok = JSON.stringify(expected) === JSON.stringify(actual);
  if (!ok) failed++;
  console.log(`[${ok ? 'PASS' : 'FAIL'}] ${name} | expected: ${JSON.stringify(expected)} | actual: ${JSON.stringify(actual)}`);
}

// Splits a file into headings, code blocks and the lines of text between them.
function parse(path) {
  const file = { outline: [], text: [], anchors: new Set() };
  const used = new Map();
  let fence;
  for (const line of readFileSync(path, 'utf8').split(/\r?\n/)) {
    if (fence) {
      const end = line.match(/^\s*(`{3,}|~{3,})\s*$/);
      if (end?.[1].startsWith(fence.mark)) {
        // The name of the language is enough for a diagram.
        file.outline.push(fence.info === 'mermaid' ? '```mermaid' : ['```' + fence.info, ...fence.lines].join('\n'));
        fence = undefined;
      } else {
        fence.lines.push(line);
      }
      continue;
    }
    const start = line.match(/^\s*(`{3,}|~{3,})\s*([^`]*?)\s*$/);
    if (start) {
      fence = { mark: start[1], info: start[2], lines: [] };
      continue;
    }
    file.text.push(line);
    const heading = line.match(/^(#{1,6})\s+(.*?)(?:\s+#+)?\s*$/);
    if (!heading) continue;
    file.outline.push(heading[1]);
    // The same way in which GitHub makes the address of a heading.
    const slug = heading[2].replace(LINK, '$1').replace(/[`*]/g, '').toLowerCase()
      .replace(/[^\p{L}\p{M}\p{Nd}\p{Pc}\- ]/gu, '').replaceAll(' ', '-');
    const count = used.get(slug) ?? 0;
    used.set(slug, count + 1);
    file.anchors.add(count ? `${slug}-${count}` : slug);
  }
  if (fence) file.outline.push('a code block without an end');
  return file;
}

const files = new Map();
const load = path => files.get(path) ?? files.set(path, parse(path)).get(path);

function checkLanguages(readme, { text }) {
  // It is above the first section, and the only line there with links to other READMEs.
  const top = text.slice(0, text.findIndex(line => line.startsWith('## ')));
  const lines = top.filter(line => [...line.matchAll(LINK)].some(([, , target]) => READMES.includes(target)));
  report(`${readme}: lines for changing the language`, 1, lines.length);
  const line = (lines[0] ?? '').replaceAll('*', '');
  report(`${readme}: languages in this line`, Object.values(LANGUAGES), line.replace(LINK, '$1').split(/[·|]/).map(name => name.trim()));
  report(`${readme}: links in this line`,
    READMES.filter(name => name !== readme).map(name => `${LANGUAGES[name]}: ${name}`),
    [...line.matchAll(LINK)].map(([, name, target]) => `${name.trim()}: ${target}`));
}

function checkOutline(readme, { outline }, english) {
  const length = Math.max(outline.length, english.length);
  const at = Array.from({ length }, (_, i) => i).find(i => outline[i] !== english[i]);
  report(`${readme}: ${english.length} headings and code blocks as in README.md, first difference`, 'none',
    at === undefined ? 'none' : { number: at + 1, 'README.md': english[at] ?? 'nothing', [readme]: outline[at] ?? 'nothing' });
}

function checkLinks(readme, { text }) {
  // Code in a line is not a link, but it can be the text of one.
  const targets = text.flatMap(line => [...line.replace(/`[^`]*`/g, 'code').matchAll(LINK)].map(match => match[2]))
    .filter(target => !/^[a-z][a-z0-9+.-]*:/i.test(target));
  const broken = [];
  for (const target of new Set(targets)) {
    const [path, anchor] = target.split('#').map(decodeURIComponent);
    const file = path ? posix.normalize(path) : readme;
    if (file.startsWith('/') || file.startsWith('..') || !existsSync(file)) broken.push(`${target}: no such file`);
    else if (anchor !== undefined && !(file.endsWith('.md') && load(file).anchors.has(anchor))) broken.push(`${target}: no such heading`);
  }
  report(`${readme}: links were found`, true, targets.length > 0);
  report(`${readme}: broken links among ${targets.length}`, [], broken);
}

for (const readme of READMES) {
  const exists = existsSync(readme);
  report(`${readme} exists`, true, exists);
  if (!exists) continue;
  checkLanguages(readme, load(readme));
  if (readme !== 'README.md') checkOutline(readme, load(readme), load('README.md').outline);
  checkLinks(readme, load(readme));
}
process.exit(failed ? 1 : 0);
