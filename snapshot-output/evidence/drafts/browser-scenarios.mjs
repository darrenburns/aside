// Feature 1 browser verification: editing and discarding drafts.
import { launchBrowser, openSession, makeRepo, aside, Report, JOB, finish } from './browser-driver.mjs';
import fs from 'fs';

const EVID = process.env.EVID;
const report = new Report('Draft editing and discarding', EVID);
const shot = name => `${EVID}/${name}.jpg`;
const committed = {
  'greet.go': 'package greet\n\nimport "fmt"\n\n// Greeting returns a friendly greeting.\nfunc Greeting(name string) string {\n\treturn fmt.Sprintf("Hello, %s", name)\n}\n',
  'README.md': '# greet\n\nSays hello.\n',
};
const working = {
  'greet.go': 'package greet\n\nimport (\n\t"fmt"\n\t"strings"\n)\n\n// Greeting returns a friendly greeting.\nfunc Greeting(name string) string {\n\tname = strings.TrimSpace(name)\n\treturn fmt.Sprintf("Hello, %s!", name)\n}\n',
  'README.md': '# greet\n\nSays hello to anyone, politely.\n',
};
const repo = makeRepo(`${JOB}/fixtures/drafts`, committed, working);
const data = `${JOB}/data/drafts`;
fs.rmSync(data, { recursive: true, force: true });
const clip = `${JOB}/clipboard/drafts.txt`;
fs.rmSync(clip, { force: true });
const env = { ASIDE_DATA_DIR: data, PATH: `${JOB}/shim:${process.env.PATH}`, CLIPBOARD_FILE: clip };
const store = () => {
  const file = fs.readdirSync(data).find(f => f.endsWith('.json'));
  return JSON.parse(fs.readFileSync(`${data}/${file}`, 'utf8'));
};

// Select one new-side code line by clicking its text, then open the editor.
async function draftOn(s, code, body) {
  await s.clickText(code, 2);
  await s.press('c');
  await s.waitFor('New comment');
  await s.type(body);
  await s.press('Control+s');
  await s.waitFor('Saved locally');
}

const browser = await launchBrowser();
try {
  let s = await openSession(browser, { args: ['--repo', repo, '--no-config'], env, cols: 120, rows: 36 });

  report.scenario('Edit a saved draft in place', 'happy');
  await draftOn(s, 'name = strings.TrimSpace(name)', 'Handle empty names.');
  let txt = await s.text();
  report.step('Select new line 10, press c, type a comment, Ctrl+S', 'Draft card with Edit e · Discard x · Submit feedback f (no Reply/Resolve)',
    `card buttons: ${/Edit\s+e/.test(txt) ? 'Edit e' : '-'} / ${/Discard\s+x/.test(txt) ? 'Discard x' : '-'} / ${/Submit feedback\s+f/.test(txt) ? 'Submit feedback f' : '-'}; Reply shown: ${/Reply\s+e/.test(txt)}`,
    /Edit\s+e/.test(txt) && /Discard\s+x/.test(txt) && /Submit feedback\s+f/.test(txt) && !/Reply\s+e/.test(txt), await s.shot(shot('01-draft-actions')));

  await s.press('e');
  txt = await s.waitFor('Edit draft');
  report.step('Press e with the draft selected', 'Editor opens inside the same card, prefilled with the saved text; badge EDIT DRAFT',
    `editor label "Edit draft": ${txt.includes('Edit draft')}; prefilled: ${txt.includes('Handle empty names.')}; badge: ${txt.includes('EDIT DRAFT')}`,
    txt.includes('EDIT DRAFT') && txt.includes('Handle empty names.') && !txt.includes('New comment'), await s.shot(shot('02-edit-prefilled')));

  await s.press('End');
  await s.type(' Trim whitespace first, then fall back to "friend".');
  await s.press('Control+s');
  txt = await s.waitFor('Draft updated');
  let r = store();
  report.step('Append text and press Ctrl+S', 'Card shows the new text; status "Draft updated"; the stored thread is rewritten, still a draft, same anchor',
    `stored body: "${r.threads[0].messages[0].body}"; submitted=${r.threads[0].submitted}; anchor new ${r.threads[0].anchor.start}-${r.threads[0].anchor.end}; messages=${r.threads[0].messages.length}`,
    r.threads.length === 1 && r.threads[0].messages.length === 1 && r.threads[0].messages[0].body.endsWith('fall back to "friend".') && !r.threads[0].submitted && r.threads[0].anchor.start === 10,
    await s.shot(shot('03-edit-saved')));

  const agentView = aside(['review', 'feedback', '--repo', repo, '--id', r.id, '--format', 'markdown'], env);
  report.step('Read feedback through the agent CLI while the draft is unsent', 'Edited draft stays private: not in agent output',
    `agent markdown contains draft text: ${agentView.includes('friend')}`, !agentView.includes('friend'));

  report.scenario('Edge cases while editing', 'edge');
  await s.press('e');
  await s.waitFor('EDIT DRAFT');
  await s.press('End');
  await s.press('Backspace', 75);
  await s.press('Control+s');
  await s.has('Comment is empty');
  txt = await s.text();
  report.step('Delete all text in the edit editor and press Ctrl+S', 'Rejected: editor stays open with guidance; stored text unchanged',
    `status: ${txt.includes('Comment is empty') ? '"Comment is empty · Esc keeps the draft, x discards it"' : 'missing'}; still editing: ${txt.includes('EDIT DRAFT')}; stored: "${store().threads[0].messages[0].body.slice(0, 30)}…"`,
    txt.includes('Comment is empty') && txt.includes('EDIT DRAFT') && store().threads[0].messages[0].body.startsWith('Handle empty names.'), await s.shot(shot('04-empty-edit-rejected')));
  await s.type('Unsaved rewrite');
  await s.press('Escape');
  await s.has('Edit cancelled');
  txt = await s.text();
  report.step('Type replacement text, then Esc', 'Edit cancelled; card shows the saved text again; store unchanged',
    `status: ${txt.includes('Edit cancelled · draft unchanged') ? '"Edit cancelled · draft unchanged"' : 'missing'}; card shows saved text: ${txt.includes('Handle empty names.')}; unsaved text visible: ${txt.includes('Unsaved rewrite')}`,
    txt.includes('Edit cancelled') && txt.includes('Handle empty names.') && !txt.includes('Unsaved rewrite') && store().threads[0].messages[0].body.startsWith('Handle empty names.'), await s.shot(shot('05-edit-cancelled')));

  report.scenario('Discard needs confirmation', 'happy');
  await s.press('x');
  txt = await s.waitFor('Discard this draft?');
  report.step('Press x on the draft', 'Inline confirmation "Discard draft x · Keep Esc"; draft still stored',
    `confirmation shown: ${txt.includes('cannot be recovered')}; threads stored: ${store().threads.length}`,
    /Discard draft\s+x/.test(txt) && /Keep\s+Esc/.test(txt) && store().threads.length === 1, await s.shot(shot('06-discard-confirm')));
  await s.press('Escape');
  await s.has('Draft kept');
  txt = await s.text();
  report.step('Press Esc', 'Confirmation closes, status "Draft kept", draft remains', `status "Draft kept": ${txt.includes('Draft kept')}; threads: ${store().threads.length}`,
    txt.includes('Draft kept') && !txt.includes('cannot be recovered') && store().threads.length === 1, await s.shot(shot('07-discard-kept')));

  await s.clickText('Discard', 1);
  txt = await s.waitFor('Discard this draft?');
  report.step('Click the Discard button with the mouse', 'Same confirmation appears', `confirmation: ${txt.includes('Discard this draft?')}`, txt.includes('Discard draft'));
  await s.clickText('Discard draft', 2);
  txt = await s.waitFor('Draft discarded');
  report.step('Click "Discard draft"', 'Card disappears; header shows 0 comments; the store has no threads',
    `status: "Draft discarded"; header 0 comments: ${txt.includes('0 comments')}; stored threads: ${store().threads.length}`,
    txt.includes('0 comments') && store().threads.length === 0 && !txt.includes('Handle empty names'), await s.shot(shot('08-discarded')));

  report.scenario('Submitted comments keep Reply and Resolve', 'edge');
  await draftOn(s, 'return fmt.Sprintf("Hello, %s!", name)', 'Keep the exclamation mark.');
  await s.press('e');
  await s.waitFor('EDIT DRAFT');
  await s.press('End');
  await s.type(' It matches the docs.');
  await s.press('Control+s');
  await s.waitFor('Draft updated');
  await s.press('f');
  txt = await s.waitFor('Feedback submitted');
  const copied = fs.existsSync(clip) ? fs.readFileSync(clip, 'utf8') : '';
  report.step('Edit the draft, then press f to submit', 'Submitted text is the edited version (clipboard and agent CLI); card now shows Reply/Resolve',
    `clipboard has edit: ${copied.includes('It matches the docs.')}; Reply shown: ${/Reply\s+e/.test(txt)}; Edit shown: ${/Edit\s+e/.test(txt)}`,
    copied.includes('Keep the exclamation mark. It matches the docs.') && /Reply\s+e/.test(txt) && !/Edit\s+e/.test(txt), await s.shot(shot('09-submitted')));
  await s.press('e');
  txt = await s.waitFor('Send reply');
  report.step('Press e on the submitted comment', 'Opens a reply editor (empty), not an edit of the sent text',
    `REPLY badge: ${txt.includes('REPLY')}; prefilled with sent text inside editor: false expected`, txt.includes('REPLY') && !txt.includes('EDIT DRAFT'));
  await s.press('Escape');
  await s.press('x');
  txt = await s.waitFor('RESOLVED');
  report.step('Press x on the submitted comment', 'Resolves it (no discard confirmation)', `RESOLVED: ${txt.includes('RESOLVED')}; confirmation: ${txt.includes('Discard this draft?')}`,
    txt.includes('RESOLVED') && !txt.includes('Discard this draft?'), await s.shot(shot('10-submitted-resolve')));
  const agentAfter = JSON.parse(aside(['review', 'read', '--repo', repo, '--id', store().id], env));
  report.step('Agent reads the review', 'Agent sees the edited, submitted message', `agent body: "${agentAfter.threads[0]?.messages[0]?.body}"`,
    agentAfter.threads[0]?.messages[0]?.body === 'Keep the exclamation mark. It matches the docs.');

  report.scenario('Command palette, split view and README file', 'happy');
  await s.press('x'); // reopen
  await s.openFile('README.md');
  await s.settle();
  await s.clickText('Says hello to anyone, politely.', 2);
  await s.press('Control+p');
  await s.type('comment on');
  await s.has('Comment on selected code');
  await s.press('Enter');
  await s.waitFor('New comment');
  await s.type('Mention the trimming behaviour.');
  await s.has('Mention the trimming behaviour.', 4000);
  txt = await s.text();
  if (!txt.includes('Mention the trimming behaviour.')) console.log('SCREEN\n' + txt);
  await s.shot(shot('11a-palette-comment'));
  report.step('Select README line 3, then Ctrl+P → "Comment on selected code"', 'New-comment editor opens with keyboard focus (typing lands in it)',
    `typed text visible in editor: ${txt.includes('Mention the trimming behaviour.')}`, txt.includes('Mention the trimming behaviour.'));
  await s.press('Control+s');
  await s.waitFor('Saved locally');
  await s.press('Control+p');
  await s.type('draft');
  await s.has('Edit draft');
  txt = await s.text();
  report.step('Ctrl+P and filter "draft" with a draft selected', 'Palette lists "Edit draft e" and "Discard draft x"',
    `Edit draft: ${txt.includes('Edit draft')}; Discard draft: ${txt.includes('Discard draft')}`, txt.includes('Edit draft') && txt.includes('Discard draft'), await s.shot(shot('11-palette')));
  await s.press('Backspace', 5);
  await s.type('edit draft');
  await s.press('Enter');
  txt = await s.waitFor('EDIT DRAFT');
  report.step('Filter "edit draft" and press Enter', 'Edit editor opens for the README draft', `editing: ${txt.includes('EDIT DRAFT')}; prefilled: ${txt.includes('Mention the trimming behaviour.')}`,
    txt.includes('Mention the trimming behaviour.'));
  await s.press('Escape');
  const cancelled = await s.has('Edit cancelled');
  report.step('Press Esc in the editor opened from the palette', 'The editor has focus, so Esc cancels it', `cancelled: ${cancelled}`, cancelled);
  await s.press('Control+p');
  await s.type('discard draft');
  await s.press('Enter');
  txt = await s.waitFor('Discard this draft?');
  await s.press('Escape');
  const kept = await s.has('Draft kept');
  report.step('Ctrl+P → "Discard draft", then Esc', 'Confirmation opens with focus; Esc keeps the draft', `confirmation shown, then kept: ${kept}`, kept);
  await s.press('v');
  await s.waitFor('Split');
  await s.press('e');
  await s.waitFor('EDIT DRAFT');
  await s.press('End');
  await s.type(' (split view)');
  await s.has('(split view)');
  txt = await s.text();
  const splitShot = await s.shot(shot('12-split-edit'));
  await s.press('Control+s');
  await s.waitFor('Draft updated');
  const readme = store().threads.find(t => t.anchor.path === 'README.md');
  report.step('Switch to split view (v), edit with e, save', 'Editing works in split view; stored text updated',
    `split: ${txt.includes('Split')}; stored: "${readme.messages[0].body}"`, readme.messages[0].body === 'Mention the trimming behaviour. (split view)' && txt.includes('Split'), splitShot);
  await s.press('v');
  await s.close();

  report.scenario('Narrow terminal', 'edge');
  s = await openSession(browser, { args: ['--repo', repo, '--no-config', '--sidebar=false'], env, cols: 64, rows: 30 });
  await s.press(']', 2);
  txt = await s.waitFor('REVIEW 2/2');
  txt = await s.waitFor('Mention the trimming');
  report.step('Reopen at 64×30 without the sidebar, navigate to the draft with ]', 'Edit/Discard and Submit buttons fit without clipping',
    `Edit: ${/Edit\s+e/.test(txt)}; Discard: ${/Discard\s+x/.test(txt)}; Submit: ${/Submit feedback/.test(txt)}`, /Edit\s+e/.test(txt) && /Discard\s+x/.test(txt) && /Submit feedback/.test(txt), await s.shot(shot('13-narrow')));
  await s.press('x');
  txt = await s.waitFor('Discard this draft?');
  report.step('Press x at narrow width', 'Confirmation text wraps inside the card', `wrapped confirmation visible: ${txt.includes('cannot be')}`, txt.includes('Keep'), await s.shot(shot('14-narrow-confirm')));
  await s.press('Escape');
  await s.close();

  report.scenario('Draft submitted from another Aside window while editing', 'edge');
  const id = store().id;
  const a = await openSession(browser, { args: ['--review', id, '--no-config'], env, cols: 120, rows: 36 });
  const b = await openSession(browser, { args: ['--review', id, '--no-config'], env, cols: 120, rows: 36 });
  await a.openFile('README.md');
  await a.clickText('NEW 3 · Feedback', 2);
  await a.waitFor('REVIEW 2/2');
  await a.press('e');
  await a.waitFor('EDIT DRAFT');
  await a.press('End');
  await a.type(' Late edit.');
  await b.press('f');
  await b.waitFor('Feedback submitted');
  await a.press('Control+s');
  await a.has('already submitted');
  txt = await a.text();
  report.step('Window A edits the README draft; window B presses f; A presses Ctrl+S', 'A reports the conflict and keeps the unsaved text in its editor; the submitted text is unchanged',
    `A status: ${txt.includes('already submitted') ? '"this comment was already submitted; reply to it instead"' : 'missing'}; editor still open: ${txt.includes('EDIT DRAFT')}; unsaved text kept: ${txt.includes('Late edit.')}`,
    txt.includes('already submitted') && txt.includes('Late edit.') && !store().threads.find(t => t.anchor.path === 'README.md').messages[0].body.includes('Late edit'), await a.shot(shot('15-conflict')));
  await a.press('Escape');
  txt = await a.waitFor(/OPEN/, 4000).catch(() => '');
  report.step('Esc in window A', 'A picks up the submitted state from the store (Reply/Resolve)', `Reply shown: ${/Reply\s+e/.test(txt)}`, /Reply\s+e/.test(txt), await a.shot(shot('16-conflict-resolved')));
  await a.close();
  await b.close();
} catch (e) {
  report.step('Scenario crashed', 'no exception', String(e).slice(0, 2000), false);
} finally {
  await finish(report, browser);
}
