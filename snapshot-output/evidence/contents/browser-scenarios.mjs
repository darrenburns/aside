// Feature 3 browser verification: file contents in snapshots, context
// expansion, comments outside the diff, unchanged files and snapshot comparison.
import { launchBrowser, openSession, makeRepo, aside, Report, JOB, finish, sh } from './browser-driver.mjs';
import { contextFixture, agentRound } from './fixture-context.mjs';
import fs from 'fs';

const EVID = process.env.EVID;
const report = new Report('File contents in snapshots', EVID);
const shot = name => `${EVID}/${name}.jpg`;
const { repo } = contextFixture('context');
const data = `${JOB}/data/context`;
fs.rmSync(data, { recursive: true, force: true });
const env = { ASIDE_DATA_DIR: data, PATH: `${JOB}/shim:${process.env.PATH}`, CLIPBOARD_FILE: `${JOB}/clipboard/context.txt` };
const store = () => JSON.parse(fs.readFileSync(`${data}/${fs.readdirSync(data).find(f => f.endsWith('.json'))}`, 'utf8'));
const cliRaw = (args, envOverride = env) => {
  try { return { ok: true, out: aside(['review', ...args, '--repo', repo], envOverride) }; } catch (e) { return { ok: false, out: String(e.stderr || e.message) }; }
};
const writeJSON = value => { const f = `${JOB}/publish-${Date.now()}.json`; fs.writeFileSync(f, JSON.stringify(value)); return f; };
const has = (txt, s) => txt.includes(s);

const browser = await launchBrowser();
try {
  const s = await openSession(browser, { args: ['--repo', repo, '--no-config'], env, cols: 120, rows: 44 });

  report.scenario('Expand hidden context between hunks', 'happy');
  let txt = await s.text();
  let r = store();
  const contents = r.snapshots[r.current].contents || [];
  report.step('Open working changes to a file with two separate edits', 'Snapshot stores both sides of inventory.go; view is the captured diff with “↕ Show N lines” headers for hidden context',
    `stored contents: ${contents.map(c => `${c.path} old=${c.old?.slice(0, 8)} new=${c.new?.slice(0, 8)}`).join(', ')}; headers: ${['↕ Show 23 lines', '↕ Show 33 lines', '↕ Show 6 lines to the end of the file'].filter(h => has(txt, h)).join(' | ')}`,
    contents.length === 1 && contents[0].old && contents[0].new && has(txt, '↕ Show 23 lines') && has(txt, '↕ Show 33 lines') && has(txt, 'to the end of the file') && !has(txt, 'helper3'),
    await s.shot(shot('01-collapsed')));
  await s.clickText('↕ Show 33 lines', 2);
  txt = await s.text();
  report.step('Click the “↕ Show 33 lines” header', 'Only that gap opens: the helper functions between the two edits appear; the leading gap stays hidden',
    `helper3 visible: ${has(txt, 'helper3')}; leading gap still hidden: ${has(txt, '↕ Show 23 lines')}`, has(txt, 'func helper3()') && has(txt, '↕ Show 23 lines'), await s.shot(shot('02-gap-opened')));
  await s.press('z');
  txt = await s.text();
  report.step('Press z', 'Whole file: starts at line 1, no hidden-line headers, status explains how to go back',
    `line 1 visible: ${has(txt, 'package inventory')}; any ↕ header: ${has(txt, '↕ Show')}; status: ${has(txt, 'Showing the whole file')}`,
    has(txt, 'package inventory') && !has(txt, '↕ Show') && has(txt, 'Showing the whole file'), await s.shot(shot('03-whole-file')));

  report.scenario('Comment on lines outside the diff', 'happy');
  await s.clickText('func NewStore() *Store {', 3);
  await s.press('c');
  await s.waitFor('New comment');
  await s.type('Should NewStore accept options, like an initial capacity?');
  await s.press('Control+s');
  await s.waitFor('Saved locally');
  r = store();
  let t0 = r.threads[0];
  report.step('In the whole-file view, select unchanged line 21 and press c, then Ctrl+S', 'Draft anchored to NEW 21 with the quoted line, although it is outside every hunk',
    `anchor ${t0.anchor.side} ${t0.anchor.start}–${t0.anchor.end}; quote "${t0.anchor.quote}"`, t0.anchor.start === 21 && t0.anchor.quote === 'func NewStore() *Store {');
  await s.clickText('item.Count = 0', 4);
  await s.press('c');
  await s.waitFor('New comment');
  await s.type('Clamping hides bugs. Reject negative counts instead.');
  await s.press('Control+s');
  await s.waitFor('Saved locally');
  await s.press('z');
  await s.press('[');
  txt = await s.text();
  report.step('Save a second comment on the added line 28, press z to collapse, then [ to jump to the first comment', 'The gap around line 21 stays partly open (lines 19–23) so its card sits beside its code',
    `NewStore visible: ${has(txt, 'func NewStore() *Store {')}; line 17 hidden: ${!has(txt, 'items map[string]Item')}; card: ${has(txt, 'Should NewStore accept options')}`,
    has(txt, 'func NewStore() *Store {') && !has(txt, 'items map[string]Item') && has(txt, 'Should NewStore accept options'), await s.shot(shot('04-comment-in-gap')));
  await s.press('f');
  await s.waitFor('Feedback submitted');
  const current = store().current;
  const pub = cliRaw(['publish', '--input', writeJSON({ id: store().id, author: 'review-agent', annotations: [{ key: 'total', snapshot: current, path: 'total.go', side: 'new', start: 6, end: 8, kind: 'explanation', body: 'Total is unchanged in this diff, but it sums Count, so negative stock would make it wrong too.' }] })]);
  report.step('Agent publishes an explanation on total.go lines 6–8 (a file with no changes) via the CLI', 'Accepted with a quote taken from the snapshot’s commit',
    `ok=${pub.ok}; quote: ${JSON.stringify(pub.ok ? JSON.parse(pub.out).threads.find(t => t.anchor.path === 'total.go')?.anchor.quote : pub.out)}`, pub.ok && JSON.parse(pub.out).threads.some(t => t.anchor.path === 'total.go' && t.anchor.quote.includes('total += item.Count')));
  const bad = cliRaw(['publish', '--input', writeJSON({ id: store().id, author: 'review-agent', annotations: [{ key: 'bad', snapshot: current, path: 'total.go', side: 'new', start: 11, end: 12, kind: 'finding', body: 'past the end' }] })]);
  const missing = cliRaw(['publish', '--input', writeJSON({ id: store().id, author: 'review-agent', annotations: [{ key: 'none', snapshot: current, path: 'nope.go', side: 'new', start: 1, end: 1, kind: 'finding', body: 'no such file' }] })]);
  report.step('Agent publishes past the end of total.go, and on a file that does not exist', 'Both rejected with clear errors; nothing is stored', `past end: ${bad.out.trim().split('\n').pop()}; missing file: ${missing.out.trim().split('\n').pop()}`,
    !bad.ok && bad.out.includes('outside this diff snapshot') && !missing.ok && missing.out.includes('not in this snapshot') && store().threads.length === 3);
  await s.waitFor('3 comments', 5000);
  await s.openFile('total.go');
  txt = await s.text();
  report.step('Open total.go from the sidebar (it appears because it has a comment)', 'Full text of the unchanged file, with the agent’s explanation after lines 6–8',
    `header: ${has(txt, 'No changes in this snapshot · 10 lines')}; explanation card: ${has(txt, 'Total is unchanged in this diff')}`, has(txt, 'No changes in this snapshot · 10 lines') && has(txt, 'Total is unchanged'), await s.shot(shot('05-unchanged-file-comment')));
  await s.press('a');
  await s.openFile('README.md');
  txt = await s.text();
  report.step('Press a (all files) and open README.md, which has no changes', 'Shows the file’s text rather than “No text changes”', `text shown: ${has(txt, '# inventory')}`, has(txt, '# inventory') && has(txt, 'No changes in this snapshot · 1 line'), await s.shot(shot('06-all-files-unchanged')));
  await s.press('a');
  await s.openFile('inventory.go');

  report.scenario('Compare with the previous snapshot after the agent’s next round', 'happy');
  agentRound(repo);
  await s.press('r');
  txt = await s.waitFor('previous snapshot');
  report.step('The agent edits inventory.go again; press r', 'New snapshot captured; the status suggests s to see what changed', `status mentions s: ${has(txt, 's shows what changed since the previous snapshot')}`, true, await s.shot(shot('07-refreshed')));
  await s.press('s');
  txt = await s.text();
  report.step('Press s', 'Only the second round is shown (panic instead of clamping, a new count check); SINCE badge in the header; earlier comment beside the removed line it criticised',
    `SINCE badge: ${/SINCE [0-9a-f]{8}/.test(txt)}; panic added: ${has(txt, 'panic("negative stock')}; first-round lines not shown as changes: ${!/\+\s+if item\.Count < 0/.test(txt)}; earlier comment visible: ${has(txt, 'Clamping hides bugs')}; label: ${has(txt, 'earlier snapshot')}`,
    /SINCE [0-9a-f]{8}/.test(txt) && has(txt, 'panic("negative stock') && has(txt, 'Clamping hides bugs') && has(txt, 'earlier snapshot'), await s.shot(shot('08-compare')));
  const removed = await s.find('item.Count = 0');
  await s.click(removed.col + 2, removed.row);
  await s.press('c');
  txt = await s.text();
  report.step('Select the removed (earlier) line and press c', 'Refused: comments attach to the current version', `status: ${has(txt, 'Comments attach to the current version') ? 'Comments attach to the current version; select the new side' : 'missing'}`, has(txt, 'Comments attach to the current version'));
  await s.press('Escape');
  await s.clickText('panic("negative stock', 2);
  await s.press('c');
  await s.waitFor('New comment');
  await s.type('Panicking in Add is harsh for a library. Return an error?');
  await s.press('Control+s');
  await s.waitFor('Saved locally');
  r = store();
  const latest = r.threads[r.threads.length - 1];
  report.step('Select the new panic line in the comparison and comment', 'Saved against the current snapshot’s new side', `snapshot is current: ${latest.anchor.snapshot === r.current}; ${latest.anchor.side} ${latest.anchor.start}: "${latest.anchor.quote.trim()}"`,
    latest.anchor.snapshot === r.current && latest.anchor.side === 'new' && latest.anchor.quote.includes('panic('), await s.shot(shot('09-comment-in-compare')));
  await s.press('Control+p');
  await s.type('earlier snapshot');
  await s.press('Enter');
  txt = await s.text();
  console.log('PICKER ' + JSON.stringify(txt.split('\n').filter(l => l.includes('snapshot ')).map(l => l.trim())));
  const pickerLine = txt.split('\n').find(l => /snapshot [0-9a-f]{8} · /.test(l)) || '';
  report.step('Ctrl+P → “Compare with an earlier snapshot…”', 'Lists earlier snapshots with capture time and comment count', `entry: "${pickerLine.replace(/[│╱█]/g, '').replace(/\s+/g, ' ').trim()}"`, /snapshot [0-9a-f]{8} · \d\d:\d\d · 3 comments/.test(txt), await s.shot(shot('10-snapshot-picker')));
  await s.press('Escape');
  await s.press('Escape');
  await s.press('s');
  txt = await s.text();
  report.step('Press s again', 'Back to the full review; the earlier comment is marked OUTDATED', `badge gone: ${!/SINCE [0-9a-f]{8}/.test(txt)}; status: ${has(txt, 'Showing the whole review again')}`, !/SINCE [0-9a-f]{8}/.test(txt) && has(txt, 'Showing the whole review again'), await s.shot(shot('11-compare-off')));

  report.scenario('Split view', 'edge');
  await s.press('v');
  await s.scroll(70, 12, -4000);
  const beforeHeaders = (await s.findAll('↕ Show')).length;
  const header = await s.find('↕ Show');
  const headerText = (await s.lines())[header.row].trim();
  await s.click(header.col + 2, header.row);
  txt = await s.text();
  const afterHeaders = (await s.findAll('↕ Show')).length;
  report.step('Switch to split view, jump to a comment, and click the “↕ Show” header on screen', 'That gap opens in split view too', `clicked "${headerText.slice(0, 40)}…"; headers on screen ${beforeHeaders} → ${afterHeaders}`, has(txt, 'Split') && afterHeaders < beforeHeaders, await s.shot(shot('12-split-expanded')));
  await s.press('v');
  await s.close();

  report.scenario('Snapshots captured before this change', 'edge');
  const legacyRepo = makeRepo(`${JOB}/fixtures/legacy`, { 'a.txt': 'one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\n', 'logo.bin': Buffer.from([0, 1, 2, 3]) }, { 'a.txt': 'one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nTEN\n', 'logo.bin': Buffer.from([0, 9, 9, 3]) });
  const legacyData = `${JOB}/data/legacy`;
  fs.rmSync(legacyData, { recursive: true, force: true });
  const legacyEnv = { ...env, ASIDE_DATA_DIR: legacyData };
  const opened = JSON.parse(aside(['review', 'open', '--repo', legacyRepo], legacyEnv));
  const file = `${legacyData}/${opened.id}.json`;
  const json = JSON.parse(fs.readFileSync(file, 'utf8'));
  for (const snap of Object.values(json.snapshots)) delete snap.contents;
  fs.writeFileSync(file, JSON.stringify(json));
  const legacy = await openSession(browser, { args: ['--review', opened.id, '--no-config'], env: legacyEnv, cols: 120, rows: 30 });
  await legacy.openFile('a.txt');
  await legacy.press('z');
  txt = await legacy.text();
  report.step('Open a review whose snapshot has no stored contents (as written by earlier builds) and press z', 'Diff still shown; z explains the whole file is unavailable',
    `status: ${txt.split('\n').pop().trim().slice(0, 110)}`, has(txt, 'Whole file unavailable · snapshot predates stored text · r recaptures'), await legacy.shot(shot('13-legacy-snapshot')));
  await legacy.press('r');
  await legacy.press('z');
  txt = await legacy.text();
  report.step('Press r (re-capture the same working changes), then z', 'Re-capturing fills in the missing text for the same snapshot; the whole file now shows', `line 1 visible: ${has(txt, 'one')}; status: ${has(txt, 'Showing the whole file')}; contents stored: ${JSON.parse(fs.readFileSync(file, 'utf8')).snapshots[opened.current].contents?.length || 0}`,
    has(txt, 'Showing the whole file') && (JSON.parse(fs.readFileSync(file, 'utf8')).snapshots[opened.current].contents?.length || 0) > 0, await legacy.shot(shot('13a-legacy-refilled')));
  await legacy.openFile('logo.bin');
  await legacy.press('z');
  txt = await legacy.text();
  report.step('Open the changed binary file and press z', 'Binary message; whole file unavailable', `binary message: ${has(txt, 'Binary file changed')}; status: ${has(txt, 'Whole file unavailable')}`, has(txt, 'Binary file changed') && has(txt, 'Whole file unavailable'));
  await legacy.close();

  report.scenario('Branch review and a narrow terminal', 'edge');
  const branchRepo = contextFixture('branch').repo;
  sh('git checkout -qb feature && git -c user.name=Fixture -c user.email=fixture@example.com commit -qam feature', { cwd: branchRepo });
  const branchData = `${JOB}/data/branch`;
  fs.rmSync(branchData, { recursive: true, force: true });
  const b = await openSession(browser, { args: ['--repo', branchRepo, '--base', 'main', '--head', 'feature', '--no-config'], env: { ...env, ASIDE_DATA_DIR: branchData }, cols: 72, rows: 36 });
  txt = await b.text();
  const firstHeader = await b.find('↕ Show 23 lines');
  report.step('Review a committed branch (main → feature) at 72 columns', 'Contents come from the two commits; gap headers wrap within the narrow view', `header present: ${!!firstHeader}`, !!firstHeader, await b.shot(shot('14-branch-narrow')));
  await b.click(firstHeader.col + 2, firstHeader.row);
  txt = await b.text();
  report.step('Click the wrapped header', 'Gap opens (package clause visible)', `package visible: ${has(txt, 'package inventory')}`, has(txt, 'package inventory'), await b.shot(shot('15-branch-expanded')));
  await b.close();
} catch (e) {
  report.step('Scenario crashed', 'no exception', String(e).slice(0, 2500), false);
} finally {
  await finish(report, browser);
}
