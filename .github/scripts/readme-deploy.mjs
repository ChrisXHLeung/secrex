#!/usr/bin/env node
// Runs the commands with which README.md and README.zh-CN.md deploy the server, as they are written, and then sends and
// opens a secret with the real CLI. For GitHub Actions only: it uses ports 443 and 9999 and the Docker of the machine.
//
//   readme-deploy.mjs compare                 both READMEs must have the same commands, apart from comments
//   readme-deploy.mjs run README.md binary    or README.zh-CN.md, or container
//
// "run" needs these variables:
//   SERVER_BINARY  the server program of this commit       ARCH        amd64 or arm64, the machine that it is for
//   SECREX_CLI     the CLI of this commit                  TARGET_SHA  this commit, which is checked out in the current folder
// With RELEASED=1, "binary" downloads the program from the latest release, without a stand-in. It must be SERVER_BINARY, whose
// signature server-checks.sh has checked.
// /etc/hosts must have 127.0.0.1 for secrex.ci.test, and ports from 443 on must be open to normal users.
import { execFile, execFileSync, spawn, spawnSync } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { once } from 'node:events';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readlinkSync, writeFileSync } from 'node:fs';
import http from 'node:http';
import https from 'node:https';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { setTimeout as delay } from 'node:timers/promises';

// Where the commands are. This is the only place with these titles: three headings of the third level ("### ..."), and in
// the second section a paragraph for each method that starts with these bold words. One that is missing, or that is there
// twice, is a failure. The commands of the section about HTTPS after them do not run; a stand-in takes its place.
const TITLES = {
  'README.md': {
    configure: '1. Create the configuration', start: '2. Start the server', check: '3. Check it',
    binary: 'As a single file.', container: 'In a container.',
  },
  'README.zh-CN.md': {
    configure: '1. 生成配置', start: '2. 启动 Server', check: '3. 检查',
    binary: '用单个文件运行。', container: '用容器运行。',
  },
};
const READMES = Object.keys(TITLES);
const METHODS = ['binary', 'container'];
// The parts that a reader goes through, in this order.
const partsOf = method => ['configure', method, 'check'];

const SERVER_PORT = 9999;
const DOWNLOAD_PORT = 18080;
const DOWNLOADS = 'https://github.com/ChrisXHLeung/secrex/releases/latest/download/';
const EXAMPLE_DOMAIN = 'secrex.example.com';
const DOMAIN = 'secrex.ci.test';
const COMMAND_LIMIT_MS = 20 * 60_000;
const RELEASED = process.env.RELEASED === '1';

let failed = 0;
const show = value => (typeof value === 'string' ? value : JSON.stringify(value));
function report(name, expected, actual, ok = show(expected) === show(actual)) {
  if (!ok) failed++;
  console.log(`[${ok ? 'PASS' : 'FAIL'}] ${name} | expected: ${show(expected)} | actual: ${show(actual)}`);
  return ok;
}
const atLeastOne = (name, count) => report(name, 'at least 1', String(count), count >= 1);
const indent = text => text.replace(/^/gm, '    ');
// For output of programs: keys, passwords and links have such long words.
const redact = (text, length = 43) => text.replace(RegExp(`[A-Za-z0-9_-]{${length},}`, 'g'), '<removed>');

// --- Reading the READMEs

// Returns the ```sh blocks of every part: configure, binary, container and check.
function readParts(readme) {
  const titles = TITLES[readme];
  const parts = { configure: [], binary: [], container: [], check: [] };
  const found = Object.fromEntries(Object.keys(titles).map(key => [key, 0]));
  const problems = [];
  let section; // configure, start, check, or undefined in the rest of the file
  let part; // where the next block belongs
  let fence;
  for (const line of readFileSync(readme, 'utf8').split(/\r?\n/)) {
    if (fence) {
      const end = line.match(/^\s*(`{3,}|~{3,})\s*$/);
      if (!end || !end[1].startsWith(fence.mark)) {
        // In a list, the whole block is indented like its first line.
        fence.lines.push(line.startsWith(fence.indent) ? line.slice(fence.indent.length) : line.trimStart());
        continue;
      }
      // Anything else would be left out of this check without anybody noticing.
      if (section && fence.language !== 'sh') problems.push(`block marked as "${fence.language}" in "${titles[section]}"`);
      else if (section && !part) problems.push(`block before the first method in "${titles[section]}"`);
      else if (section) parts[part].push(fence.lines.join('\n'));
      fence = undefined;
      continue;
    }
    const start = line.match(/^(\s*)(`{3,}|~{3,})\s*([^\s`]*)/);
    if (start) {
      fence = { indent: start[1], mark: start[2], language: start[3].toLowerCase(), lines: [] };
      continue;
    }
    const heading = line.match(/^(#{1,6})\s+(.*?)\s*#*\s*$/);
    if (heading && heading[1].length <= 3) {
      section = heading[1].length === 3 ? ['configure', 'start', 'check'].find(key => titles[key] === heading[2]) : undefined;
      part = section === 'start' ? undefined : section;
      if (section) found[section]++;
      continue;
    }
    const bold = section === 'start' && line.match(/^\s*\*\*(.+?)\*\*/);
    if (!bold) continue;
    const method = METHODS.find(key => titles[key] === bold[1]);
    if (method) {
      found[method]++;
      part = method;
    } else {
      problems.push(`paragraph that starts with the bold words "${bold[1]}" in "${titles[section]}"`);
    }
  }
  for (const [key, count] of Object.entries(found)) report(`${readme}: places with the title "${titles[key]}"`, 1, count);
  for (const [key, blocks] of Object.entries(parts)) atLeastOne(`${readme}: sh blocks below "${titles[key]}"`, blocks.length);
  report(`${readme}: what this check does not understand`, [], problems);
  return parts;
}

// A command is complete once bash can parse it and would not wait for another line.
function isComplete(text) {
  if (/(^|[^\\])(\\\\)*\\$/.test(text)) return false;
  const { status, stderr } = spawnSync('bash', ['-n'], { input: `${text}\n`, encoding: 'utf8', env: { PATH: process.env.PATH, LC_ALL: 'C' } });
  return status === 0 && stderr === ''; // an unfinished here-document is only a warning
}

function splitCommands(block) {
  const commands = [];
  let pending = [];
  for (const line of block.split('\n')) {
    if (pending.length === 0 && /^\s*(#|$)/.test(line)) continue;
    pending.push(line);
    if (isComplete(pending.join('\n'))) {
      commands.push(pending.join('\n'));
      pending = [];
    }
  }
  if (pending.length) {
    report('bash can parse the command', 'complete', `incomplete: ${pending.join(' / ')}`);
    commands.push(pending.join('\n'));
  }
  return commands;
}

// Only for the comparison. What runs still has its comments.
function withoutComments(block) {
  let quote = '';
  const lines = [];
  for (const line of block.split('\n')) {
    let end = line.length;
    for (let i = 0; i < line.length; i++) {
      const char = line[i];
      if (char === '\\' && quote !== "'") i++;
      else if (quote) quote = char === quote ? '' : quote;
      else if (char === '"' || char === "'") quote = char;
      else if (char === '#' && (i === 0 || /\s/.test(line[i - 1]))) {
        end = i;
        break;
      }
    }
    const kept = line.slice(0, end).trimEnd();
    if (kept) lines.push(kept);
  }
  return lines.join('\n');
}

function compare() {
  const [english, chinese] = READMES.map(readParts);
  for (const part of Object.keys(english)) {
    const [one, other] = [english, chinese].map(parts => parts[part].map(withoutComments).filter(Boolean));
    report(`${part}: number of blocks in both languages`, one.length, other.length);
    for (let i = 0; i < Math.max(one.length, other.length); i++) {
      const same = one[i] === other[i];
      report(`${part}: block ${i + 1} is the same in both languages`, 'identical=true', `identical=${same}`);
      console.log(same ? indent(one[i]) : `  ${READMES[0]}:\n${indent(one[i] ?? '(none)')}\n  ${READMES[1]}:\n${indent(other[i] ?? '(none)')}`);
    }
  }
}

// --- Stand-ins for what a real server has: the release, the repository, and the domain with HTTPS

const sha256 = data => createHash('sha256').update(data).digest('hex');

// Replaces the address of a download, the address of the repository, and the domain. Nothing else is changed.
function substitute(command, repository) {
  const steps = [
    // For the release, only what the README tells a reader with ARM64 to change.
    RELEASED ? ['architecture', text => text.replaceAll('secrex-server-linux-amd64', `secrex-server-linux-${process.env.ARCH}`)]
      : ['download address', text => text.replaceAll(DOWNLOADS, `http://127.0.0.1:${DOWNLOAD_PORT}/`)],
    ['repository', text => text.replace(/(\bgit clone\b[^\n]*?)https:\/\/github\.com\/ChrisXHLeung\/secrex(?:\.git)?(?=[\s"';)]|$)/g,
      (_, before) => `${before}file://${repository}`)],
    ['domain', text => text.replaceAll(EXAMPLE_DOMAIN, DOMAIN)],
  ];
  const done = [];
  let text = command;
  for (const [name, change] of steps) {
    const next = change(text);
    if (next !== text) done.push(name);
    text = next;
  }
  return { text, done };
}

// A clone of this repository whose branch main is the commit under test.
function makeRepository(folder) {
  const repository = join(folder, 'secrex.git');
  const git = (...args) => execFileSync('git', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'inherit'] }).trim();
  git('clone', '--quiet', '--bare', process.cwd(), repository);
  git('-C', repository, 'update-ref', 'refs/heads/main', process.env.TARGET_SHA);
  git('-C', repository, 'symbolic-ref', 'HEAD', 'refs/heads/main');
  report('stand-in for the repository has this commit', process.env.TARGET_SHA, git('-C', repository, 'rev-parse', 'HEAD'));
  return repository;
}

async function serveDownloads(commands) {
  const { ARCH, SERVER_BINARY } = process.env;
  const program = readFileSync(SERVER_BINARY);
  const own = `secrex-server-linux-${ARCH}`;
  const text = commands.join('\n');
  const seen = { served: 0, refused: [] };
  const server = http.createServer((req, res) => {
    const name = req.url.slice(1);
    // A README that names only the program for the other architecture gets the one for this machine under that name.
    const other = /^secrex-server-linux-(amd64|arm64)$/.test(name) && text.includes(name) && !text.includes(own);
    if (name !== own && !other) {
      seen.refused.push(name);
      res.writeHead(404).end();
      return;
    }
    seen.served++;
    console.log(`stand-in download: ${name} is the file built here for linux/${ARCH}, sha256=${sha256(program)}`);
    res.writeHead(200, { 'content-type': 'application/octet-stream', 'content-length': program.length });
    res.end(req.method === 'HEAD' ? undefined : program);
  });
  server.listen(DOWNLOAD_PORT, '127.0.0.1');
  await once(server, 'listening');
  return seen;
}

// HTTPS for DOMAIN in front of the server, as a reverse proxy does it. Returns the certificate that the CLI must trust.
async function serveHttps(folder) {
  const ssl = (...args) => execFileSync('openssl', args, { cwd: folder, stdio: 'ignore' });
  ssl('req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1', '-subj', '/CN=CI CA',
    '-addext', 'basicConstraints=critical,CA:TRUE', '-keyout', 'ca.key', '-out', 'ca.pem');
  ssl('req', '-new', '-newkey', 'rsa:2048', '-nodes', '-subj', `/CN=${DOMAIN}`, '-keyout', 'site.key', '-out', 'site.csr');
  writeFileSync(join(folder, 'ext'), `subjectAltName=DNS:${DOMAIN}\nextendedKeyUsage=serverAuth\n`);
  ssl('x509', '-req', '-in', 'site.csr', '-CA', 'ca.pem', '-CAkey', 'ca.key', '-CAcreateserial',
    '-days', '1', '-extfile', 'ext', '-out', 'site.pem');
  const proxy = https.createServer({
    key: readFileSync(join(folder, 'site.key')), cert: readFileSync(join(folder, 'site.pem')),
    minVersion: 'TLSv1.3', ecdhCurve: 'X25519MLKEM768:X25519',
  }, (req, res) => {
    const upstream = http.request({
      hostname: '127.0.0.1', port: SERVER_PORT, path: req.url, method: req.method, headers: req.headers, agent: false,
    }, reply => {
      res.writeHead(reply.statusCode, reply.headers);
      reply.pipe(res);
    });
    upstream.on('error', () => res.destroy());
    req.pipe(upstream);
  });
  proxy.listen(443, '127.0.0.1');
  await once(proxy, 'listening');
  return join(folder, 'ca.pem');
}

// --- Running the commands

const readyStatus = () => new Promise(resolve => {
  const request = http.get({ hostname: '127.0.0.1', port: SERVER_PORT, path: '/readyz', agent: false }, response => {
    response.resume();
    resolve(`http_status=${response.statusCode}`);
  });
  request.setTimeout(3000, () => request.destroy(Error('timeout')));
  request.on('error', error => resolve(error.code ?? error.message));
});
const READY = 'http_status=200';

// One bash for all commands, so that "cd" and variables stay, like in the terminal of a user. The commands come from files
// and cannot read from the terminal. The shell has its own process group, which gets the Ctrl+C.
const SHELL = `while IFS= read -r file <&3; do
  source "$file" 3<&- 4>&-
  printf '%s\\n' "$?" >&4
done`;

function openShell(cwd) {
  const { PATH, HOME, USER } = process.env;
  const child = spawn('bash', ['--noprofile', '--norc', '-c', SHELL], {
    cwd, detached: true, stdio: ['ignore', 'pipe', 'pipe', 'pipe', 'pipe'], env: { PATH, HOME, USER, LANG: 'C.UTF-8', TERM: 'dumb' },
  });
  for (const stream of [child.stdout, child.stderr]) {
    createInterface({ input: stream }).on('line', line => console.log(`    ${redact(line)}`));
  }
  child.stdio[3].on('error', () => {}); // the shell has ended, which the code below notices
  const results = [];
  createInterface({ input: child.stdio[4] }).on('line', code => results.push(`exit_code=${code}`));
  return {
    child,
    start: file => child.stdio[3].write(`${file}\n`),
    // Returns the result of the current command, or undefined while it is running.
    result() {
      if (results.length) return results.shift();
      if (child.exitCode !== null || child.signalCode !== null) return `the shell ended: ${child.exitCode ?? child.signalCode}`;
      return undefined;
    },
    folder: () => readlinkSync(`/proc/${child.pid}/cwd`),
  };
}

async function waitFor(get, limit) {
  const end = Date.now() + limit;
  for (;;) {
    const value = await get();
    if (value !== undefined || Date.now() > end) return value;
    await delay(250);
  }
}

// Returns the shell whose command is still running in the foreground as the server, if there is one.
async function runCommands(commands, folder, files) {
  let shell = openShell(folder);
  let foreground;
  for (const [i, { part, original, text, done }] of commands.entries()) {
    // A reader needs a moment before the next step. "docker run -d" ends before the server in the container listens.
    if (part === 'check' && commands[i - 1]?.part !== 'check') {
      const before = Date.now();
      const ready = await waitFor(async () => (await readyStatus() === READY ? READY : undefined), 30_000);
      report('the server is ready within 30 seconds, before the commands that check it', READY, ready ?? await readyStatus());
      console.log(`  waited ${Date.now() - before} ms`);
    }
    const name = `command ${i + 1} of ${commands.length}`;
    console.log(`\n${name}, as in the README:\n${indent(original)}`);
    console.log(done.length ? `  substituted (${done.join(', ')}), now:\n${indent(text)}` : '  substituted: nothing');
    const file = join(files, `command-${i + 1}.sh`);
    writeFileSync(file, `${text}\n`);

    const wasReady = await readyStatus() === READY;
    let readySince;
    shell.start(file);
    const result = await waitFor(async () => {
      const ended = shell.result();
      if (ended !== undefined || wasReady) return ended;
      // A command that goes on while the server answers is the server itself. "docker run -d" ends much sooner.
      if (await readyStatus() !== READY) readySince = undefined;
      else if (Date.now() - (readySince ??= Date.now()) > 5000) return shell.result() ?? 'foreground';
      return undefined;
    }, COMMAND_LIMIT_MS);
    await delay(300); // the rest of its output

    if (result === 'foreground') {
      foreground = shell;
      report(name, 'the server runs in the foreground', 'the server runs in the foreground');
      if (i + 1 < commands.length) {
        console.log('  The next commands run in a second shell in the same folder.');
        shell = openShell(shell.folder());
      }
      continue;
    }
    if (!report(name, 'exit_code=0', result ?? 'still running at the time limit') && !/^exit_code/.test(result ?? '')) break;
  }
  if (shell !== foreground) shell.child.stdio[3].end();
  return foreground;
}

// --- Using the server

function runCli(args, folder, trust) {
  return new Promise(resolve => {
    execFile(process.env.SECREX_CLI, args, {
      cwd: folder, timeout: 140_000, env: { PATH: process.env.PATH, HOME: folder, SSL_CERT_FILE: trust, NO_PROXY: '*' },
    }, (error, _stdout, stderr) => {
      if (error) console.log(`    ${args[0]}: ${redact(stderr.trim(), 20).replaceAll('\n', '\n    ')}`);
      resolve(`exit_code=${error ? error.code ?? error.signal : 0}`);
    }).stdin.end();
  });
}

async function sendAndReceive(folder, trust) {
  const read = name => {
    try {
      return readFileSync(join(folder, name));
    } catch {
      return undefined;
    }
  };
  const same = name => (sent, received) => report(name, { bytes: sent.length, identical: true },
    { bytes: received?.length ?? null, identical: received !== undefined && sent.equals(received) });
  const message = Buffer.from(`密信 ${randomBytes(24).toString('hex')}\n`);
  const attachment = randomBytes(3 * 1024 * 1024);
  writeFileSync(join(folder, 'message'), message);
  writeFileSync(join(folder, 'sample.bin'), attachment);
  report('CLI: send a secret with an attachment', 'exit_code=0', await runCli(['send', '--host', DOMAIN, '--message-file', 'message',
    '--attach', 'sample.bin', '--expires', '15m', '--url-out', 'url', '--password-out', 'password', '--revoke-out', 'revoke'], folder, trust));
  report('CLI: receive it', 'exit_code=0', await runCli(['receive', '--host', DOMAIN, '--url-file', 'url', '--password-file', 'password',
    '--out', 'received', '--attachments-dir', 'files'], folder, trust));
  same('received text')(message, read('received'));
  same('received attachment')(attachment, read('files/sample.bin'));
}

// --- Stopping

const output = (command, ...args) => {
  const { stdout, stderr, error } = spawnSync(command, args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
  return error ? String(error.code) : `${stdout}${stderr}`.trim();
};
const containers = () => output('docker', 'ps', '--all', '--quiet').split('\n').filter(Boolean);
const volumes = () => output('docker', 'volume', 'ls', '--quiet').split('\n').filter(Boolean);

// The health check of the image, and a stop that does not have to wait for "docker stop" to kill the server after 10 seconds.
async function checkContainer(ids) {
  if (!report('containers that the commands started', 1, ids.length)) return;
  const inspect = format => output('docker', 'inspect', '--format', format, ids[0]);
  const health = await waitFor(() => (inspect('{{.State.Health.Status}}') === 'healthy' ? 'healthy' : undefined), 60_000);
  report('health of the container within 60 seconds', 'healthy', health ?? inspect('{{json .State.Health}}'));
  const before = Date.now();
  output('docker', 'stop', ids[0]);
  console.log(`docker stop took ${Date.now() - before} ms`);
  report('the container after docker stop', 'exited exit_code=0 OOMKilled=false',
    inspect('{{.State.Status}} exit_code={{.State.ExitCode}} OOMKilled={{.State.OOMKilled}}'));
}

async function stopForeground({ child, result }) {
  process.kill(-child.pid, 'SIGINT'); // Ctrl+C
  let ended = await waitFor(result, 20_000);
  report('Ctrl+C stops the server', 'exit_code=0', ended ?? 'still running');
  if (ended !== undefined) return;
  // For example a server that was started with sudo, which ignores this signal from a normal user.
  const pid = output('sudo', 'ss', '-Hltnp', `sport = :${SERVER_PORT}`).match(/pid=(\d+)/)?.[1];
  if (pid) output('sudo', 'kill', pid);
  ended = await waitFor(result, 15_000);
  console.log(`after SIGTERM to the server: ${ended ?? 'still running'}`);
}

// Never prints the environment of a container, which has the database key.
function diagnose(ids) {
  console.log(`--- listening ports\n${output('ss', '-ltn')}`);
  for (const id of ids) {
    console.log(`--- container\n${output('docker', 'inspect', '--format',
      '{{.Name}} status={{.State.Status}} exit_code={{.State.ExitCode}} OOMKilled={{.State.OOMKilled}} restarts={{.RestartCount}} error={{.State.Error}}', id)}`);
    console.log(`--- its last 200 log lines\n${redact(output('docker', 'logs', '--tail', '200', id))}`);
  }
  console.log('---');
}

async function run(readme, method) {
  const parts = readParts(readme);
  const steps = partsOf(method).flatMap(part => parts[part].flatMap(splitCommands).map(original => ({ part, original })));
  if (!atLeastOne(`${readme}: commands for "${method}"`, steps.length)) return;
  const base = mkdtempSync(join(process.env.RUNNER_TEMP ?? tmpdir(), 'readme-'));
  const folder = name => {
    mkdirSync(join(base, name));
    return join(base, name);
  };
  const repository = makeRepository(folder('repository'));
  const commands = steps.map(step => ({ ...step, ...substitute(step.original, repository) }));
  const downloads = await serveDownloads(steps.map(({ original }) => original));
  const trust = await serveHttps(folder('tls'));
  const before = { containers: containers(), volumes: volumes() };
  report(`port ${SERVER_PORT} before the first command`, 'ECONNREFUSED', await readyStatus());

  let foreground;
  try {
    foreground = await runCommands(commands, folder('server'), folder('commands'));
    console.log('');
    // Otherwise something else than this commit was tested.
    if (RELEASED) {
      const program = join(base, 'server', 'secrex-server');
      report('SHA-256 of the program from the latest release, compared with the one that has a valid signature',
        sha256(readFileSync(process.env.SERVER_BINARY)), existsSync(program) ? sha256(readFileSync(program)) : 'no file');
    } else if (method === 'binary') atLeastOne('downloads of the program built here', downloads.served);
    else atLeastOne('git clone of this commit', commands.filter(({ done }) => done.includes('repository')).length);
    report('downloads without a stand-in', [], downloads.refused);
    const ready = await waitFor(async () => (await readyStatus() === READY ? READY : undefined), 60_000);
    report('/readyz after the commands', READY, ready ?? await readyStatus());
    await sendAndReceive(folder('client'), trust);
    if (method === 'container') await checkContainer(containers().filter(id => !before.containers.includes(id)));
  } finally {
    const created = containers().filter(id => !before.containers.includes(id));
    if (failed) diagnose(created);
    if (foreground) await stopForeground(foreground);
    if (created.length) output('docker', 'rm', '--force', '--volumes', ...created);
    const newVolumes = volumes().filter(name => !before.volumes.includes(name));
    if (newVolumes.length) output('docker', 'volume', 'rm', ...newVolumes);
    report('containers and volumes left at the end', { containers: 0, volumes: 0 },
      { containers: containers().filter(id => !before.containers.includes(id)).length,
        volumes: volumes().filter(name => !before.volumes.includes(name)).length });
    console.log(`port ${SERVER_PORT} at the end: ${await readyStatus()}`);
  }
}

const [command, readme, method] = process.argv.slice(2);
try {
  if (command === 'compare') {
    compare();
  } else if (command === 'run' && READMES.includes(readme) && METHODS.includes(method)) {
    for (const name of ['SERVER_BINARY', 'SECREX_CLI', 'TARGET_SHA', 'ARCH']) if (!process.env[name]) throw Error(`${name} is not set`);
    if (RELEASED && method !== 'binary') throw Error('RELEASED is only for binary');
    await run(readme, method);
  } else {
    throw Error('Usage: readme-deploy.mjs compare | run README.md|README.zh-CN.md binary|container');
  }
} catch (error) {
  report('the check ran to its end', 'yes', redact(String(error?.stack ?? error)));
}
// The stand-ins and shells would otherwise keep this process alive.
process.exit(failed ? 1 : 0);
