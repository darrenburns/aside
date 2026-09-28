// Headless Chrome driver for Terma's browser launcher. Each scenario launches the
// real native Aside process through terma-browser's PTY, drives it with real
// keyboard/mouse input, reads rows from xterm's accessibility tree, and records
// every step (expected vs observed) with screenshots.
import { chromium } from 'playwright-core';
import { spawn, execFileSync } from 'child_process';
import fs from 'fs';
import path from 'path';

export const JOB = '/Users/darrenburns/.claude/jobs/5af31301/tmp';
export const BIN = `${JOB}/bin`;
const CHROME = '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';

export function sh(cmd, opts = {}) {
  return execFileSync('/bin/sh', ['-c', cmd], { encoding: 'utf8', ...opts });
}

export class Report {
  constructor(feature, outDir) {
    this.feature = feature;
    this.outDir = outDir;
    fs.mkdirSync(outDir, { recursive: true });
    this.scenarios = [];
    this.failures = 0;
  }
  scenario(title, kind = 'happy') {
    const s = { title, kind, steps: [] };
    this.scenarios.push(s);
    this.current = s;
    console.log(`\n## ${title}`);
    return s;
  }
  step(action, expected, observed, pass, shot) {
    this.current.steps.push({ action, expected, observed, pass, shot });
    if (!pass) this.failures++;
    console.log(`${pass ? 'PASS' : 'FAIL'} ${action}\n     expected: ${expected}\n     observed: ${observed}${shot ? `\n     shot: ${shot}` : ''}`);
  }
  save() {
    fs.writeFileSync(path.join(this.outDir, 'browser-steps.json'), JSON.stringify({ feature: this.feature, failures: this.failures, scenarios: this.scenarios }, null, 2));
  }
}

export async function launchBrowser() {
  return chromium.launch({ executablePath: CHROME, headless: true, args: ['--disable-renderer-backgrounding', '--disable-background-timer-throttling', '--disable-backgrounding-occluded-windows'] });
}

const launched = new Set();
const sessions = new Set();
process.on('exit', () => { for (const p of launched) { try { p.kill('SIGKILL'); } catch {} } });

// Start terma-browser for a command and open it at a fixed terminal size.
export async function openSession(browser, { args, command, ready = /ASIDE/, env = {}, cols = 120, rows = 36, cwd }) {
  const argv = command || [`${BIN}/aside`, ...args];
  const proc = spawn(`${BIN}/terma-browser`, ['--', ...argv], { env: { ...process.env, ...env }, cwd, stdio: ['ignore', 'pipe', 'pipe'] });
  launched.add(proc);
  proc.on('exit', () => launched.delete(proc));
  const url = await new Promise((resolve, reject) => {
    let buf = '';
    const onData = d => {
      buf += d.toString();
      const m = buf.match(/http:\/\/127\.0\.0\.1:\d+\/[^\s]*#[^\s]+/);
      if (m) resolve(m[0]);
    };
    proc.stdout.on('data', onData);
    proc.stderr.on('data', onData);
    proc.on('exit', code => reject(new Error(`terma-browser exited ${code}: ${buf}`)));
    setTimeout(() => reject(new Error(`no URL from terma-browser: ${buf}`)), 15000);
  });
  const [base, hash] = url.split('#');
  // Each session gets its own Chrome, so it is always the foreground page and
  // xterm never throttles rendering behind another tab.
  const own = await launchBrowser();
  const page = await own.newPage({ viewport: { width: Math.ceil(cols * 8.5) + 80, height: Math.ceil(rows * 17.5) + 120 }, deviceScaleFactor: 1.5 });
  await page.goto(`${base}?cols=${cols}&rows=${rows}#${hash}`);
  await page.waitForSelector('.xterm-screen');
  const s = new Session(page, proc, cols, rows);
  s.browser = own;
  sessions.add(s);
  await s.waitFor(ready, 15000);
  await page.focus('.xterm-helper-textarea');
  await s.stable(400);
  return s;
}

export class Session {
  constructor(page, proc, cols, rows) {
    Object.assign(this, { page, proc, cols, rows });
  }
  // Only the front tab renders reliably in headless Chrome.
  async front() {
    if (Session.fronted !== this) { await this.page.bringToFront(); Session.fronted = this; await this.page.waitForTimeout(150); }
  }
  async lines() {
    await this.front();
    // Read xterm's own buffer (the page script's global `terminal`); the
    // accessibility tree can lag behind it.
    return this.page.evaluate(() => {
      const b = terminal.buffer.active;
      const out = [];
      for (let i = 0; i < terminal.rows; i++) out.push(b.getLine(b.viewportY + i)?.translateToString(true) ?? '');
      return out;
    });
  }
  async text() {
    return (await this.lines()).join('\n');
  }
  async waitFor(re, timeout = 5000) {
    const start = Date.now();
    let last = '';
    while (Date.now() - start < timeout) {
      last = await this.text();
      if (typeof re === 'string' ? last.includes(re) : re.test(last)) return last;
      await this.page.waitForTimeout(100);
    }
    throw new Error(`timed out waiting for ${re}\n--- screen ---\n${last}`);
  }
  async has(re, timeout = 2500) {
    try { await this.waitFor(re, timeout); return true; } catch { return false; }
  }
  async lacks(re, settle = 700) {
    await this.page.waitForTimeout(settle);
    const txt = await this.text();
    return !(typeof re === 'string' ? txt.includes(re) : re.test(txt));
  }
  async settle(ms = 400) { await this.page.waitForTimeout(ms); }
  // Wait until the rendered rows stop changing, so reads never see a stale frame.
  async stable(quiet = 250, max = 3000) {
    const start = Date.now();
    let last = await this.text(), since = Date.now();
    while (Date.now() - start < max) {
      await this.page.waitForTimeout(60);
      const now = await this.text();
      if (now !== last) { last = now; since = Date.now(); } else if (Date.now() - since >= quiet) return last;
    }
    return last;
  }
  async press(key, times = 1) {
    await this.front();
    for (let i = 0; i < times; i++) {
      await this.page.keyboard.press(key);
      await this.page.waitForTimeout(60);
    }
    await this.page.waitForTimeout(key === 'Escape' ? 250 : 100);
    await this.stable();
  }
  async type(str) {
    await this.front();
    await this.page.keyboard.type(str, { delay: 15 });
    await this.page.waitForTimeout(100);
    await this.stable();
  }
  async cellSize() {
    return this.page.$eval('.xterm-screen', (el, dims) => {
      const r = el.getBoundingClientRect();
      return { left: r.left, top: r.top, w: r.width / dims.cols, h: r.height / dims.rows };
    }, { cols: this.cols, rows: this.rows });
  }
  async point(col, row) {
    const c = await this.cellSize();
    return { x: c.left + (col + 0.5) * c.w, y: c.top + (row + 0.5) * c.h };
  }
  // Find the first occurrence of text on screen: {row, col}.
  async find(str, { after = -1 } = {}) {
    const lines = await this.lines();
    for (let row = after + 1; row < lines.length; row++) {
      const col = lines[row].indexOf(str);
      if (col >= 0) return { row, col };
    }
    return null;
  }
  async findAll(str) {
    const lines = await this.lines();
    const out = [];
    lines.forEach((line, row) => { let col = line.indexOf(str); while (col >= 0) { out.push({ row, col }); col = line.indexOf(str, col + 1); } });
    return out;
  }
  async click(col, row) {
    await this.front();
    const p = await this.point(col, row);
    await this.page.mouse.click(p.x, p.y);
    await this.page.waitForTimeout(100);
    await this.stable();
  }
  async clickText(str, offset = 0) {
    const at = await this.find(str);
    if (!at) throw new Error(`text not on screen: ${str}\n${await this.text()}`);
    await this.click(at.col + offset, at.row);
    return at;
  }
  // Select a file in the sidebar. An unfocused Terma tree takes the first
  // click as focus, so click until the viewer header names the file.
  async openFile(name) {
    for (let i = 0; i < 3; i++) {
      if ((await this.lines())[1]?.includes(`│ ${name} `)) return;
      const hits = await this.findAll(name);
      const inSidebar = hits.find(h => h.row > 1);
      if (!inSidebar) throw new Error(`file not in sidebar: ${name}`);
      await this.click(inSidebar.col + 1, inSidebar.row);
    }
    if (!(await this.lines())[1]?.includes(`│ ${name} `)) throw new Error(`could not open ${name}`);
  }
  async drag(c1, r1, c2, r2) {
    await this.front();
    const a = await this.point(c1, r1), b = await this.point(c2, r2);
    await this.page.mouse.move(a.x, a.y);
    await this.page.mouse.down();
    await this.page.mouse.move((a.x + b.x) / 2, (a.y + b.y) / 2, { steps: 4 });
    await this.page.mouse.move(b.x, b.y, { steps: 4 });
    await this.page.mouse.up();
    await this.page.waitForTimeout(100);
    await this.stable();
  }
  async scroll(col, row, dy) {
    const p = await this.point(col, row);
    await this.page.mouse.move(p.x, p.y);
    await this.page.mouse.wheel(0, dy);
    await this.page.waitForTimeout(300);
  }
  async shot(file) {
    await this.front();
    await this.page.waitForTimeout(200);
    const el = await this.page.$('.xterm-screen');
    await el.screenshot({ path: file, type: 'jpeg', quality: 88 });
    return file;
  }
  async close() {
    sessions.delete(this);
    try { await this.browser.close(); } catch {}
    this.proc.kill('SIGINT');
    await new Promise(r => setTimeout(r, 300));
  }
}

// A disposable Git repository built from a map of path -> contents, with
// optional working-tree changes applied after the first commit.
export function makeRepo(dir, committed, working = {}, { remove = [] } = {}) {
  fs.rmSync(dir, { recursive: true, force: true });
  fs.mkdirSync(dir, { recursive: true });
  const write = files => {
    for (const [p, c] of Object.entries(files)) {
      fs.mkdirSync(path.dirname(path.join(dir, p)), { recursive: true });
      fs.writeFileSync(path.join(dir, p), c);
    }
  };
  write(committed);
  sh('git init -q -b main && git -c user.name=Fixture -c user.email=fixture@example.com add -A && git -c user.name=Fixture -c user.email=fixture@example.com commit -qm initial', { cwd: dir });
  write(working);
  for (const p of remove) fs.rmSync(path.join(dir, p));
  return dir;
}

export function aside(args, env = {}) {
  return execFileSync(`${BIN}/aside`, args, { encoding: 'utf8', env: { ...process.env, ...env } });
}

export function assertTrue(report, action, expected, observed, cond, shot) {
  report.step(action, expected, observed, !!cond, shot);
  return !!cond;
}

// Save the step log, close Chrome, stop every launcher, and exit.
export async function finish(report, browser) {
  report.save();
  for (const x of sessions) { try { await x.browser.close(); } catch {} }
  try { await browser.close(); } catch {}
  for (const p of launched) { try { p.kill('SIGKILL'); } catch {} }
  console.log(`\nfailures: ${report.failures}`);
  process.exit(report.failures ? 1 : 0);
}
