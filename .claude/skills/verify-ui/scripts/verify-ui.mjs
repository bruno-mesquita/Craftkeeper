// Drives the real panel binary in a headless browser, away from production: temporary data
// directory, its own port, and a fake Docker socket with a few made-up servers.
//
//   node verify-ui.mjs --out <dir> [--steps <file.mjs>] [--only <text>]
//
// --steps  module whose default export is async ({ page, goto, tab, shot, check, servers }) => {}
// --only   visit only the screens whose name contains <text>
// Exit status: 0 clean, 1 problems found, 2 could not run.
import { spawn } from 'node:child_process';
import { existsSync, globSync, mkdirSync, mkdtempSync, readdirSync, rmSync, statSync, writeFileSync } from 'node:fs';
import http from 'node:http';
import { createRequire } from 'node:module';
import net from 'node:net';
import { homedir, tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { DatabaseSync } from 'node:sqlite';
import { pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';

const { values: opt } = parseArgs({ options: { out: { type: 'string' }, steps: { type: 'string' }, only: { type: 'string' } } });
const ADMIN = { username: 'verify', password: 'verify-ui-password' };
const SIZES = { desktop: { width: 1280, height: 800 }, mobile: { width: 390, height: 844 } };
// Never the production range (25601-25700): the panel pings the port of a running server.
const GAME_PORTS = '39601-39700';
const servers = {
  stopped: { id: 'A'.repeat(26), cid: 'a'.repeat(64), name: 'Vanilla stopped', loader: 'vanilla', loaderVersion: '', port: 39601, state: 'exited' },
  pumpkin: { id: 'C'.repeat(26), cid: 'c'.repeat(64), name: 'Pumpkin stopped', loader: 'pumpkin', version: '26.4', loaderVersion: '0.3.0', port: 39603, state: 'exited' },
  running: { id: 'B'.repeat(26), cid: 'b'.repeat(64), name: 'Fabric running', loader: 'fabric', loaderVersion: '0.17.2', port: 39602, state: 'running' },
};

class CannotRun extends Error {}
const problems = [];
const cleanups = [];

function loadPlaywright() {
  const found = process.env.PLAYWRIGHT_CORE ??
    globSync(join(homedir(), 'repos/*/{.,*}/node_modules/.pnpm/playwright-core@*/node_modules/playwright-core')).sort().at(-1);
  if (!found) throw new CannotRun('playwright-core not found; set PLAYWRIGHT_CORE to its directory (ask before installing anything)');
  return createRequire(import.meta.url)(found);
}

// The frontend is embedded in the binary, so an old binary would show the old UI.
function checkBinary() {
  if (!existsSync('go.mod')) throw new CannotRun('run from the repository root');
  if (!existsSync('bin/craftkeeper')) throw new CannotRun('bin/craftkeeper is missing: run make check first');
  const built = statSync('bin/craftkeeper').mtimeMs;
  for (const dir of ['web', 'internal', 'cmd', 'migrations']) {
    for (const f of readdirSync(dir, { recursive: true })) {
      if (f.endsWith('_test.go')) continue;
      const s = statSync(join(dir, f));
      if (s.isFile() && s.mtimeMs > built) throw new CannotRun(`${join(dir, f)} is newer than bin/craftkeeper: run make check first`);
    }
  }
}

const freePort = () => new Promise((done, fail) => {
  const s = net.createServer().once('error', fail).listen(0, '127.0.0.1', () => {
    const { port } = s.address();
    s.close(() => done(port));
  });
});

// fakeDocker answers only what the panel needs to show the servers and move them between
// running and exited. Everything else is 501.
function fakeDocker(socket) {
  const events = new Set();
  const labels = (s) => ({ 'craftkeeper.managed': 'true', 'craftkeeper.server_id': s.id, 'craftkeeper.game': 'minecraft' });
  const server = http.createServer((req, res) => {
    const json = (status, body) => res.writeHead(status, { 'Content-Type': 'application/json' }).end(JSON.stringify(body));
    const { pathname: raw } = new URL(req.url, 'http://docker');
    const path = raw.replace(/^\/v[\d.]+/, '');
    if (path === '/_ping') return res.end('OK');
    if (path === '/events') {
      res.writeHead(200).flushHeaders();
      events.add(res);
      return res.on('close', () => events.delete(res));
    }
    if (path === '/containers/json') {
      return json(200, Object.values(servers).map((s) => ({
        Id: s.cid, Names: [`/craftkeeper-${s.id.toLowerCase()}`], State: s.state,
        Status: s.state === 'running' ? 'Up 5 minutes (healthy)' : 'Exited (0) 5 minutes ago', Labels: labels(s),
      })));
    }
    const [, cid, op] = path.match(/^\/containers\/([a-z0-9]+)\/(\w+)$/) ?? [];
    const s = Object.values(servers).find((x) => x.cid === cid);
    if (!s) return json(path.startsWith('/containers/') ? 404 : 501, { message: `fake docker: ${req.method} ${path}` });
    switch (op) {
      case 'json':
        return json(200, {
          Id: s.cid, Name: `/craftkeeper-${s.id.toLowerCase()}`, RestartCount: 0, Config: { Labels: labels(s) },
          State: { Status: s.state, ...(s.state === 'running' && { Health: { Status: 'healthy' } }) },
        });
      case 'stats':
        return json(200, {
          cpu_stats: { cpu_usage: { total_usage: Date.now() * 4e5 }, system_cpu_usage: Date.now() * 4e6, online_cpus: 4 },
          memory_stats: { usage: 1.5 * 2 ** 30, limit: 4 * 2 ** 30, stats: {} },
          networks: { eth0: { rx_bytes: 1e6, tx_bytes: 2e6 } }, blkio_stats: {},
        });
      case 'logs':
        res.writeHead(200);
        for (const text of ['Starting minecraft server version 1.21.1', 'Done (5.123s)! For help, type "help"', `A very long line ${'x'.repeat(400)}`]) {
          const line = Buffer.from(`${new Date().toISOString()} [12:00:00] [Server thread/INFO]: ${text}\n`);
          const head = Buffer.alloc(8);
          head[0] = 1;
          head.writeUInt32BE(line.length, 4);
          res.write(Buffer.concat([head, line]));
        }
        return s.state === 'running' ? undefined : res.end(); // a running container keeps the stream open
      case 'start': case 'restart': case 'stop': case 'kill': {
        s.state = op === 'start' || op === 'restart' ? 'running' : 'exited';
        const Action = s.state === 'running' ? 'start' : 'die';
        for (const e of events) e.write(`${JSON.stringify({ Type: 'container', Action, Actor: { ID: s.cid, Attributes: labels(s) } })}\n`);
        return res.writeHead(204).end();
      }
      case 'update':
        return json(200, {});
      default:
        return json(501, { message: `fake docker: ${req.method} ${path}` });
    }
  });
  server.on('upgrade', (req, sock) => { // console input (attach): accept and discard
    sock.on('error', () => {});
    sock.write('HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n');
    sock.resume();
  });
  cleanups.push(() => { server.closeAllConnections(); server.close(); });
  return new Promise((done) => server.listen(socket, done));
}

async function startPanel(data, socket) {
  const port = await freePort();
  // A clean environment: nothing inherited can point the panel at production.
  const child = spawn('./bin/craftkeeper', { env: { DATA_DIR: data, DOCKER_SOCKET: socket, LISTEN: `127.0.0.1:${port}`, GAME_PORTS } });
  let log = '';
  for (const s of [child.stdout, child.stderr]) s.on('data', (d) => { log += d; });
  const exited = new Promise((done) => child.on('exit', done));
  cleanups.push(async () => { child.kill(); await exited; });
  const base = `http://127.0.0.1:${port}`;
  for (let i = 0; i < 50 && child.exitCode === null; i++) {
    const ok = await fetch(`${base}/api/v1/health`).then((r) => r.ok, () => false);
    const token = log.match(/setup_token=(\S+)/)?.[1];
    if (ok && token) return { base, token, log: () => log };
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new CannotRun(`the panel did not start:\n${log}`);
}

function seed(data) {
  const db = new DatabaseSync(join(data, 'database.sqlite'));
  const now = Math.floor(Date.now() / 1000);
  for (const s of Object.values(servers)) {
    db.prepare(`INSERT INTO servers (id, name, game, loader, version, loader_version, memory_mb, cpu_millicores, port, container_id, created_at, updated_at)
      VALUES (?, ?, 'minecraft', ?, ?, ?, 4096, 2000, ?, ?, ?, ?)`).run(s.id, s.name, s.loader, s.version ?? '1.21.1', s.loaderVersion, s.port, s.cid, now, now);
    const dir = join(data, 'servers', s.id);
    mkdirSync(join(dir, 'logs'), { recursive: true });
    mkdirSync(join(dir, 'world'));
    if (s.loader === 'pumpkin') {
      writeFileSync(join(dir, 'pumpkin.toml'), 'seed = "42"\nwhite_list = true\n\n[networking.java]\nmotd = "A test server"\nmax_players = 20\n');
      continue;
    }
    writeFileSync(join(dir, 'server.properties'), `motd=A test server\nonline-mode=false\nserver-port=25565\nwhite-list=true\n`);
    writeFileSync(join(dir, 'logs/latest.log'), '[12:00:00] [Server thread/INFO]: Done (5.123s)!\n');
    writeFileSync(join(dir, 'whitelist.json'), JSON.stringify([{ uuid: 'b50ad385-829d-3141-a216-7e7d7539ba7f', name: 'Notch' }]));
  }
  db.close();
}

async function main() {
  const out = resolve(opt.out ?? mkdtempSync(join(tmpdir(), 'verify-ui-')));
  mkdirSync(out, { recursive: true });
  const { chromium } = loadPlaywright();
  checkBinary();
  const data = mkdtempSync(join(tmpdir(), 'craftkeeper-ui-'));
  cleanups.push(() => rmSync(data, { recursive: true, force: true }));
  const socket = join(data, 'docker.sock');
  await fakeDocker(socket);
  const panel = await startPanel(data, socket);

  const browser = await chromium.launch();
  cleanups.push(() => browser.close());
  const page = await browser.newPage({ viewport: SIZES.desktop });
  page.setDefaultTimeout(10_000);

  let where = 'setup';
  const problem = (text) => {
    const p = `[${where}] ${text}`;
    if (!problems.includes(p)) problems.push(p);
  };
  const check = (ok, text) => { if (!ok) problem(text); };
  page.on('pageerror', (e) => problem(`uncaught ${e.stack ?? e}`));
  page.on('console', (m) => {
    // Failed requests are reported below, with their method and path.
    if (m.type() === 'error' && !m.text().startsWith('Failed to load resource')) problem(`console: ${m.text()}`);
  });
  page.on('request', (r) => {
    if (/^(https?|wss?):/.test(r.url()) && new URL(r.url()).host !== new URL(panel.base).host) problem(`external request: ${r.url()}`);
  });
  page.on('response', (r) => {
    if (r.status() < 400) return;
    const path = new URL(r.url()).pathname;
    if (r.status() === 401 && path === '/api/v1/auth/me') return; // how the app finds out it is signed out
    if (path.endsWith('/players/online')) return; // no real game behind the running server
    if (r.status() === 404 && r.url().includes('server-icon.png')) return; // no icon set
    if (r.status() === 404 && path.endsWith('/avatar')) return; // the seeded player has an offline UUID
    problem(`${r.status()} ${r.request().method()} ${path}`);
  });

  const settle = async () => { // the server page polls, so "networkidle" may never come
    await page.waitForLoadState('networkidle', { timeout: 1500 }).catch(() => {});
    await page.waitForTimeout(200);
  };
  const shot = async (name) => {
    where = name;
    for (const [size, viewport] of Object.entries(SIZES)) {
      await page.setViewportSize(viewport);
      await page.waitForTimeout(150);
      const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      if (wide > 0) problem(`${size}: page is ${wide}px wider than the screen`);
      await page.screenshot({ path: join(out, `${name}-${size}.png`), fullPage: true });
    }
    await page.setViewportSize(SIZES.desktop);
  };
  const goto = async (route) => {
    where = route;
    await page.goto(`${panel.base}/#/${route}`);
    await settle();
  };
  const tab = async (name) => {
    where = `tab ${name}`;
    await page.getByRole('tab', { name, exact: true }).click();
    await settle();
  };
  const wanted = (name) => !opt.only || name.includes(opt.only);

  // First run through the real forms: setup, then sign in.
  await page.goto(panel.base);
  await page.getByLabel('Setup token').fill(panel.token);
  await page.getByLabel('Username').fill(ADMIN.username);
  await page.getByLabel('Password', { exact: true }).fill(ADMIN.password);
  await page.getByLabel('Confirm password').fill(ADMIN.password);
  if (wanted('setup')) await shot('setup');
  await page.getByRole('button', { name: 'Create administrator' }).click();
  await page.getByRole('button', { name: 'Sign in' }).waitFor();
  if (wanted('login')) await shot('login');
  await page.getByLabel('Username').fill(ADMIN.username);
  await page.getByLabel('Password').fill(ADMIN.password);
  await page.getByRole('button', { name: 'Sign in' }).click();
  await page.getByRole('heading', { level: 1 }).waitFor();
  seed(data);

  for (const route of ['overview', 'servers', 'activity', 'settings']) {
    if (!wanted(route)) continue;
    await goto(route);
    await shot(route);
  }
  for (const [key, s] of Object.entries(servers)) {
    if (opt.only && !`server-${key}`.includes(opt.only) && !opt.only.startsWith(`server-${key}`)) continue;
    await goto(`servers/${s.id}`);
    await page.getByRole('heading', { name: s.name }).waitFor();
    for (const name of await page.getByRole('tab').allTextContents()) {
      const screen = `server-${key}-${name.toLowerCase()}`;
      if (!wanted(screen)) continue;
      await tab(name);
      await shot(screen);
    }
  }

  if (opt.steps) {
    where = 'steps';
    const steps = (await import(pathToFileURL(resolve(opt.steps)))).default;
    await steps({ page, goto, tab, shot, check, servers });
  }

  const serverErrors = panel.log().split('\n').filter((l) => /level=ERROR|panic/.test(l));
  for (const l of serverErrors) problems.push(`[panel log] ${l}`);
  console.log(`screenshots: ${out}`);
}

let status = 0;
try {
  await main();
  status = problems.length ? 1 : 0;
} catch (e) {
  status = e instanceof CannotRun ? 2 : 1;
  console.error(e instanceof CannotRun ? `cannot run: ${e.message}` : e);
} finally {
  for (const c of cleanups.reverse()) await c();
}
for (const p of problems) console.log(`PROBLEM ${p}`);
if (status === 0) console.log('no problems detected; now look at the screenshots');
process.exit(status);
