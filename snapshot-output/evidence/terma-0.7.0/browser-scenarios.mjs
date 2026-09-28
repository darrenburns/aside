// Smoke test after moving to the published Terma v0.7.0: one pass through
// every feature in the stack, using binaries built without the local checkout.
import { launchBrowser, openSession, aside, Report, JOB, BIN, finish } from './lib.mjs';
import { contextFixture, agentRound } from './fixture-context.mjs';
import { spawn } from 'child_process';
import fs from 'fs';

const EVID = process.env.EVID;
const report = new Report('Terma v0.7.0 smoke test', EVID);
const shot = name => `${EVID}/${name}.jpg`;
const { repo } = contextFixture('smoke070');
const data = `${JOB}/data/smoke070`;
fs.rmSync(data, { recursive: true, force: true });
const env = { ASIDE_DATA_DIR: data, PATH: `${JOB}/shim:${process.env.PATH}`, CLIPBOARD_FILE: `${JOB}/clipboard/smoke070.txt` };
const has = (txt, s) => txt.includes(s);

const browser = await launchBrowser();
try {
  const s = await openSession(browser, { args: ['--repo', repo, '--no-config'], env, cols: 120, rows: 44 });
  report.scenario('Every feature once, on Terma v0.7.0', 'happy');
  let txt = await s.text();
  report.step('Launch with binaries built from the published modules', 'Aside renders with gap headers (feature 3)', `gap header: ${has(txt, '↕ Show 23 lines')}`, has(txt, '↕ Show 23 lines'), await s.shot(shot('01-launch')));

  await s.clickText('item.Count = 0', 4);
  await s.press('c');
  await s.waitFor('New comment');
  await s.type('Clamping hides **bugs**.');
  await s.press('Control+s');
  await s.waitFor('Saved locally');
  await s.press('e');
  await s.press('End');
  await s.type(' Reject negative counts.');
  await s.press('Control+s');
  txt = await s.waitFor('Draft updated');
  report.step('Save a Markdown draft, then edit it (features 1 and 4)', 'Draft updated; card renders bold text without asterisks', `updated: ${has(txt, 'Draft updated')}; rendered: ${has(txt, 'Clamping hides bugs. Reject negative counts.')}`, has(txt, 'Clamping hides bugs. Reject negative counts.'), await s.shot(shot('02-draft-markdown')));

  const id = JSON.parse(fs.readFileSync(`${data}/${fs.readdirSync(data).find(f => f.endsWith('.json'))}`, 'utf8')).id;
  const wait = spawn(`${BIN}/aside`, ['review', 'wait', '--repo', repo, '--id', id, '--timeout', '60s'], { env: { ...process.env, ...env } });
  let out = '';
  let code = null;
  wait.stdout.on('data', d => (out += d));
  wait.on('exit', c => (code = c));
  await new Promise(r => setTimeout(r, 1500));
  const waitingBefore = code === null;
  await s.press('f');
  await s.waitFor('Feedback submitted');
  for (let i = 0; i < 40 && code === null; i++) await new Promise(r => setTimeout(r, 100));
  report.step('An agent runs aside review wait; press f (feature 2)', 'Waiting before, exits 0 with the feedback after', `waiting before f: ${waitingBefore}; exit ${code}; payload has comment: ${out.includes('Clamping hides **bugs**')}`, waitingBefore && code === 0 && out.includes('Clamping hides **bugs**'));

  agentRound(repo);
  await s.press('r');
  await s.press('s');
  txt = await s.text();
  report.step('Agent edits again; r then s (feature 3)', 'Comparison shows the second round with the earlier comment beside its code', `SINCE: ${/SINCE [0-9a-f]{8}/.test(txt)}; comment: ${has(txt, 'Clamping hides bugs')}; panic line: ${has(txt, 'panic(')}`, /SINCE [0-9a-f]{8}/.test(txt) && has(txt, 'Clamping hides bugs') && has(txt, 'panic('), await s.shot(shot('03-compare')));
  await s.press('s');
  await s.press('z');
  txt = await s.text();
  report.step('z shows the whole file', 'Line 1 visible', `package line: ${has(txt, 'package inventory')}`, has(txt, 'package inventory'));
  await s.close();
} catch (e) {
  report.step('Scenario crashed', 'no exception', String(e).slice(0, 2000), false);
} finally {
  await finish(report, browser);
}
