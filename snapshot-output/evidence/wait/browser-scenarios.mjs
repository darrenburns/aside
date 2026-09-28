// Feature 2 browser verification: `aside review wait` wakes an agent when the
// user acts in the Aside UI, and ignores the agent's own activity.
import { launchBrowser, openSession, makeRepo, aside, Report, JOB, BIN, finish } from './browser-driver.mjs';
import { spawn } from 'child_process';
import fs from 'fs';

const EVID = process.env.EVID;
const report = new Report('aside review wait', EVID);
const shot = name => `${EVID}/${name}.jpg`;
const repo = makeRepo(`${JOB}/fixtures/wait`, {
  'slug.go': 'package slug\n\nimport "strings"\n\n// Make turns a title into a URL slug.\nfunc Make(title string) string {\n\treturn strings.ToLower(title)\n}\n',
}, {
  'slug.go': 'package slug\n\nimport "strings"\n\n// Make turns a title into a URL slug.\nfunc Make(title string) string {\n\ttitle = strings.TrimSpace(title)\n\treturn strings.ReplaceAll(strings.ToLower(title), " ", "-")\n}\n',
});
const data = `${JOB}/data/wait`;
fs.rmSync(data, { recursive: true, force: true });
const env = { ASIDE_DATA_DIR: data, PATH: `${JOB}/shim:${process.env.PATH}`, CLIPBOARD_FILE: `${JOB}/clipboard/wait.txt` };
const cli = args => JSON.parse(aside(['review', ...args, '--repo', repo], env));

// Run `aside review wait` as a real child process and record how it ends.
function startWait(args) {
  const started = Date.now();
  const p = spawn(`${BIN}/aside`, ['review', 'wait', '--repo', repo, ...args], { env: { ...process.env, ...env } });
  const result = { out: '', err: '', code: null, ms: null, running: true };
  p.stdout.on('data', d => (result.out += d));
  p.stderr.on('data', d => (result.err += d));
  p.on('exit', code => Object.assign(result, { code, ms: Date.now() - started, running: false }));
  result.proc = p;
  result.done = (timeout = 5000) => new Promise(resolve => {
    const t0 = Date.now();
    const tick = () => (!result.running || Date.now() - t0 > timeout ? resolve(result) : setTimeout(tick, 50));
    tick();
  });
  return result;
}
const sleep = ms => new Promise(r => setTimeout(r, ms));

const browser = await launchBrowser();
try {
  const opened = cli(['open']);
  const id = opened.id;
  const published = cli(['publish', '--input', writeJSON({ id, author: 'review-agent', annotations: [{ key: 'spaces', snapshot: opened.current, path: 'slug.go', side: 'new', start: 8, end: 8, kind: 'finding', body: 'Repeated spaces become repeated dashes. Collapse runs of whitespace first.' }] })]);
  const since = published.revision;

  report.scenario('The agent sleeps until you reply in Aside', 'happy');
  const ui = await openSession(browser, { args: ['--review', id, '--no-config'], env, cols: 118, rows: 34 });
  const term = await openSession(browser, {
    command: ['/bin/sh', '-c', `printf '\\033[1;36m$ aside review wait --id ${id.slice(0, 8)}… --since ${since} --format markdown\\033[0m\\n'; ${BIN}/aside review wait --repo ${repo} --id ${id} --since ${since} --format markdown; printf '\\n\\033[1;33m[wait exited with status %s]\\033[0m\\n' $?; sleep 600`],
    ready: /aside review wait/, env, cols: 96, rows: 30,
  });
  await sleep(2500);
  let t = await term.text();
  report.step('Agent publishes a finding, then runs `aside review wait --since <revision> --format markdown` in a terminal', 'The command blocks and prints nothing while the user has not responded',
    `after 2.5 s the terminal shows only the command line; exited: ${t.includes('wait exited')}`, !t.includes('wait exited'), await term.shot(shot('01-agent-waiting')));
  await ui.clickText('NEW 8 · Finding', 2);
  await ui.press('e');
  await ui.waitFor('Send reply');
  await ui.type('Good catch. Please use strings.Fields and add a test for tabs.');
  await ui.shot(shot('02-user-replying'));
  const t0 = Date.now();
  await ui.press('Control+s');
  await ui.waitFor('Reply saved');
  t = await term.waitFor('wait exited with status', 5000);
  const latency = Date.now() - t0;
  report.step('In Aside, reply to the finding and press Ctrl+S', 'The waiting command exits 0 within ~1 s and prints the new reply as Markdown with the review revision',
    `exited ${t.match(/status (\d+)/)?.[1]} after ${latency} ms; output has reply: ${t.includes('strings.Fields')}; has revision line: ${/Revision: \d+/.test(t)}`,
    t.includes('status 0') && t.includes('strings.Fields') && /Revision: \d+/.test(t) && latency < 3000, await term.shot(shot('03-agent-woken')));
  await ui.shot(shot('04-ui-after-reply'));
  await term.close();

  report.scenario("The agent's own activity never wakes it", 'edge');
  let r = cli(['read', '--id', id]);
  const thread = r.threads[0].id;
  const w = startWait(['--id', id, '--since', String(r.revision), '--timeout', '60s']);
  await sleep(300);
  cli(['reply', '--id', id, '--thread', thread, '--author', 'review-agent', '--body', 'Switched to strings.Fields and added a tab test; go test ./... passes.']);
  cli(['status', '--id', id, '--thread', thread, '--status', 'addressed', '--author', 'review-agent']);
  await sleep(2000);
  report.step(`Agent reads revision ${r.revision}, starts \`wait --since ${r.revision}\`, then replies and marks the thread addressed via the CLI`, 'Still waiting: both changes are the agent’s own',
    `running after 2 s: ${w.running}`, w.running);
  const idle = startWait(['--id', id, '--timeout', '1500ms']);
  await idle.done(4000);
  report.step('Run `wait` without --since now that the agent has answered everything', 'Nothing is pending, so it waits and times out (exit 2)', `exit ${idle.code} after ${idle.ms} ms`, idle.code === 2 && idle.ms >= 1400);
  await ui.waitFor('ADDRESSED', 4000);
  await ui.press('x');
  await ui.waitFor('RESOLVED');
  await sleep(1500);
  report.step('In Aside, resolve the addressed thread (x)', 'Still waiting: resolved threads are not feedback', `running: ${w.running}`, w.running, await ui.shot(shot('05-resolved-no-wake')));
  await ui.clickText('title = strings.TrimSpace(title)', 4);
  await ui.press('c');
  await ui.waitFor('New comment');
  await ui.type('Should an empty title return "untitled"?');
  await ui.press('Control+s');
  await ui.waitFor('Saved locally');
  await sleep(1500);
  report.step('Write a new comment and save it as a draft', 'Still waiting: drafts are private until submitted', `running: ${w.running}`, w.running, await ui.shot(shot('06-draft-no-wake')));
  const t1 = Date.now();
  await ui.press('f');
  await ui.waitFor('Feedback submitted');
  await w.done(5000);
  let payload = {};
  try { payload = JSON.parse(w.out); } catch {}
  report.step('Press f to submit the draft', 'wait exits 0 with JSON containing only the newly submitted thread (not the resolved one)',
    `exit ${w.code} after ${Date.now() - t1} ms; threads: ${(payload.threads || []).map(x => `"${x.messages[0].body}"`).join(', ')}; revision: ${payload.revision}`,
    w.code === 0 && payload.threads?.length === 1 && payload.threads[0].messages[0].body.includes('untitled') && typeof payload.revision === 'number');
  fs.writeFileSync(`${EVID}/wait-submit-output.json`, w.out);

  report.scenario('Feedback that is already waiting returns immediately', 'edge');
  const w2 = startWait(['--id', id]);
  await w2.done(3000);
  report.step('Run `wait` again without --since while that submitted question is unanswered', 'Returns at once (exit 0) with the unanswered thread, so an agent never sleeps on pending feedback',
    `exit ${w2.code} after ${w2.ms} ms`, w2.code === 0 && w2.ms < 1500 && w2.out.includes('untitled'));
  const w3 = startWait(['--id', id, '--since', String(payload.revision), '--timeout', '2s']);
  await w3.done(5000);
  report.step('Run `wait --since <revision from that output> --timeout 2s`', 'Waits for newer changes only; times out with exit 2 and a hint on stderr',
    `exit ${w3.code} after ${w3.ms} ms; stderr: ${w3.err.trim()}`, w3.code === 2 && w3.ms >= 1900 && w3.err.includes('no new feedback'));

  report.scenario('Timeouts, interrupts and errors in a real terminal', 'edge');
  const errScript = [
    `printf '\\033[1;36m$ aside review wait --id ${id.slice(0, 8)}… --since ${payload.revision} --timeout 3s\\033[0m\\n'`,
    `${BIN}/aside review wait --repo ${repo} --id ${id} --since ${payload.revision} --timeout 3s; echo "[status $?]"`,
    `printf '\\033[1;36m$ aside review wait --id 0000… (unknown review)\\033[0m\\n'`,
    `${BIN}/aside review wait --repo ${repo} --id 000000000000000000000000; echo "[status $?]"`,
    `printf '\\033[1;36m$ aside review wait --id not-an-id\\033[0m\\n'`,
    `${BIN}/aside review wait --repo ${repo} --id not-an-id; echo "[status $?]"`,
    `printf '\\033[1;36m$ aside review wait --since -1\\033[0m\\n'`,
    `${BIN}/aside review wait --repo ${repo} --id ${id} --since -1; echo "[status $?]"`,
    `printf '\\033[1;36m$ aside review wait --timeout soon\\033[0m\\n'`,
    `${BIN}/aside review wait --repo ${repo} --id ${id} --timeout soon >/dev/null 2>${JOB}/soon.txt; s=$?; head -1 ${JOB}/soon.txt; echo "[status $s]"`,
    `printf '\\033[1;36m$ aside review wait (from another repository)\\033[0m\\n'`,
    `${BIN}/aside review wait --repo ${JOB}/fixtures/drafts --id ${id}; echo "[status $?]"`,
    `printf '\\033[1;36m$ aside review wait --id ${id.slice(0, 8)}… --since ${payload.revision}   (then Ctrl+C)\\033[0m\\n'`,
    `${BIN}/aside review wait --repo ${repo} --id ${id} --since ${payload.revision}; echo "[status $?]"`,
    `echo "[done]"; sleep 600`,
  ].join('; ');
  const errs = await openSession(browser, { command: ['/bin/sh', '-c', errScript], ready: /aside review wait/, env, cols: 100, rows: 30 });
  t = await errs.waitFor('then Ctrl+C', 15000);
  await sleep(1000);
  await errs.press('Control+c');
  t = await errs.waitFor('[done]', 5000);
  const statuses = [...t.matchAll(/\[status (\d+)\]/g)].map(m => Number(m[1]));
  report.step('Run timeout, unknown ID, malformed ID, negative --since, bad --timeout, wrong repository, then Ctrl+C', 'Exit 2 for the timeout, 1 for each error with a clear message, 130 for Ctrl+C',
    `statuses: ${statuses.join(', ')}; messages: timeout=${t.includes('no new feedback')}, missing=${t.includes('review not found')}, invalid=${t.includes('invalid review ID')}, since=${t.includes('since must be nonnegative')}, duration=${t.includes('invalid value "soon"')}, repo=${t.includes('different repository')}, interrupted=${t.includes('interrupted')}`,
    JSON.stringify(statuses) === JSON.stringify([2, 1, 1, 1, 1, 1, 130]) && t.includes('no new feedback') && t.includes('review not found') && t.includes('different repository') && t.includes('interrupted'),
    await errs.shot(shot('07-errors-and-interrupt')));
  await errs.close();
  await ui.close();
} catch (e) {
  report.step('Scenario crashed', 'no exception', String(e).slice(0, 2000), false);
} finally {
  await finish(report, browser);
}

function writeJSON(value) {
  const file = `${JOB}/publish-${Date.now()}.json`;
  fs.writeFileSync(file, JSON.stringify(value));
  return file;
}
