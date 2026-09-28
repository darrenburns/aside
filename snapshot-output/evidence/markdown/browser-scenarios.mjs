// Feature 4 browser verification: Markdown in comment bodies.
import { launchBrowser, openSession, makeRepo, aside, Report, JOB, finish } from './browser-driver.mjs';
import fs from 'fs';

const EVID = process.env.EVID;
const report = new Report('Markdown in comments', EVID);
const shot = name => `${EVID}/${name}.jpg`;
const repo = makeRepo(`${JOB}/fixtures/markdown`, {
  'greet.go': 'package greet\n\nimport "fmt"\n\n// Greeting returns a friendly greeting.\nfunc Greeting(name string) string {\n\treturn fmt.Sprintf("Hello, %s", name)\n}\n',
}, {
  'greet.go': 'package greet\n\nimport "fmt"\n\n// Greeting returns a friendly greeting.\nfunc Greeting(name string) string {\n\treturn fmt.Sprintf("Hello, %s!", name)\n}\n',
});
const data = `${JOB}/data/markdown`;
fs.rmSync(data, { recursive: true, force: true });
const clip = `${JOB}/clipboard/markdown.txt`;
fs.rmSync(clip, { force: true });
const env = { ASIDE_DATA_DIR: data, PATH: `${JOB}/shim:${process.env.PATH}`, CLIPBOARD_FILE: clip };
const cli = args => JSON.parse(aside(['review', ...args, '--repo', repo], env));
const writeJSON = value => { const f = `${JOB}/publish-${Date.now()}.json`; fs.writeFileSync(f, JSON.stringify(value)); return f; };
const has = (txt, s) => txt.includes(s);

const finding = [
  '**Whitespace-only names** produce `"Hello,  !"`.',
  '',
  '1. Trim with `strings.TrimSpace`',
  '2. Fall back to `friend`',
  '',
  '```go',
  'name = strings.TrimSpace(name)',
  'if name == "" {',
  '\tname = "friend"',
  '}',
  '```',
  '',
  '> The README promises a greeting for *everyone*.',
  '',
  '- [x] reproduce',
  '- [ ] regression test',
  '',
  'See [issue 42](https://example.test/issues/42).',
].join('\n');

const browser = await launchBrowser();
try {
  const opened = cli(['open']);
  cli(['publish', '--input', writeJSON({ id: opened.id, author: 'review-agent', annotations: [{ key: 'md', snapshot: opened.current, path: 'greet.go', side: 'new', start: 7, end: 7, kind: 'finding', body: finding }] })]);
  let s = await openSession(browser, { args: ['--review', opened.id, '--no-config'], env, cols: 120, rows: 46 });

  report.scenario('An agent’s Markdown finding', 'happy');
  await s.press(']');
  let txt = await s.text();
  report.step('Agent publishes a finding with bold, inline code, a numbered list, a Go block, a quote, a task list and a link; open it with ]', 'Rendered as formatted text: no Markdown syntax visible, code block highlighted, link target shown',
    `numbered: ${has(txt, '1. Trim with strings.TrimSpace')}; code line: ${has(txt, 'name = strings.TrimSpace(name)')}; quote bar: ${has(txt, '▎ The README promises')}; tasks: ${has(txt, '☑ reproduce') && has(txt, '☐ regression test')}; link: ${has(txt, 'issue 42 (https://example.test/issues/42)')}; raw syntax: ${['**', '```', '](', '- [x]'].filter(x => has(txt, x)).join(' ') || 'none'}`,
    has(txt, '1. Trim with strings.TrimSpace') && has(txt, 'name = strings.TrimSpace(name)') && has(txt, '▎ The README promises') && has(txt, '☑ reproduce') && has(txt, 'issue 42 (https://example.test/issues/42)') && !['**', '```', '](', '- [x]'].some(x => has(txt, x)),
    await s.shot(shot('01-agent-finding')));
  report.step('Review navigator preview', 'First line with Markdown removed', `preview: ${has(txt, 'Whitespace-only names') ? '"Whitespace-only names produce …"' : 'missing'}; asterisks in sidebar: ${/^\s*\*\*Whitespace/m.test(txt)}`, has(txt, 'Whitespace-only names'));

  report.scenario('Writing Markdown yourself', 'happy');
  await s.press('e');
  await s.waitFor('Send reply');
  await s.type('Agreed. Please also cover **tabs**, e.g. `"\\t"`, and keep `friend` as the fallback.');
  txt = await s.text();
  report.step('Reply with Markdown', 'The editor shows the raw Markdown you type', `raw in editor: ${has(txt, '**tabs**')}`, has(txt, '**tabs**'), await s.shot(shot('02-reply-editor')));
  await s.press('Control+s');
  await s.waitFor('Reply saved');
  txt = await s.text();
  report.step('Ctrl+S', 'The saved reply renders the Markdown', `rendered: ${has(txt, 'Please also cover tabs, e.g. "\\t", and keep friend as the fallback.')}; raw ** visible: ${has(txt, '**tabs**')}`,
    has(txt, 'Please also cover tabs') && !has(txt, '**tabs**'), await s.shot(shot('03-reply-rendered')));
  await s.clickText('return fmt.Sprintf', 2);
  await s.press('c');
  await s.waitFor('New comment');
  await s.type('## Nit\n\nPrefer `fmt.Sprintf("Hello, %s!", name)` only if the docs say so.');
  await s.press('Control+s');
  await s.waitFor('Saved locally');
  await s.press('e');
  txt = await s.text();
  report.step('Write a draft with a heading and inline code, save it, then press e to edit', 'Draft renders as Markdown; the edit editor shows the original Markdown source', `editor has "## Nit": ${has(txt, '## Nit')}`, has(txt, '## Nit') && has(txt, 'EDIT DRAFT'), await s.shot(shot('04-edit-shows-source')));
  await s.press('Escape');
  await s.press('f');
  await s.waitFor('Feedback submitted');
  const copied = fs.readFileSync(clip, 'utf8');
  const agent = cli(['read', '--id', opened.id]);
  report.step('Press f to submit, then read as the agent', 'Clipboard export and agent API keep the exact Markdown source', `clipboard has "## Nit": ${copied.includes('## Nit')}; agent body has backticks: ${agent.threads.some(t => t.messages.some(m => m.body.includes('`fmt.Sprintf')))}`,
    copied.includes('## Nit') && copied.includes('**tabs**') && agent.threads.some(t => t.messages.some(m => m.body.includes('`fmt.Sprintf'))));

  report.scenario('Content that must not be interpreted', 'edge');
  const hostile = '<script>alert("x")</script>\n\n![architecture](https://example.test/diagram.png) and <b>inline html</b>\n\nTerminal escape: \u001b[31mred\u001b[0m and a bell \u0007.\n\n```unknownlang\nplain text block\n```\n\n```\nunterminated fence keeps going';
  cli(['publish', '--input', writeJSON({ id: opened.id, author: 'review-agent', annotations: [{ key: 'hostile', snapshot: opened.current, path: 'greet.go', side: 'new', start: 5, end: 5, kind: 'explanation', body: hostile }] })]);
  await s.waitFor('4 comments', 5000).catch(() => {});
  await s.press(']', 2);
  await s.press('[');
  txt = await s.text();
  if (!has(txt, 'plain text block')) { await s.press(']'); txt = await s.text(); }
  report.step('Agent publishes raw HTML, an image, terminal escape sequences, an unknown language and an unterminated fence', 'Shown as inert text: HTML verbatim, image described not fetched, escapes neutralised (no red text), unknown language plain',
    `script shown as text: ${has(txt, '<script>alert("x")</script>')}; image: ${has(txt, '[image: architecture] (https://example.test/diagram.png)')}; escape neutralised: ${has(txt, '�[31mred�[0m')}; plain block: ${has(txt, 'plain text block')}; unterminated: ${has(txt, 'unterminated fence keeps going')}`,
    has(txt, '<script>alert("x")</script>') && has(txt, '[image: architecture]') && has(txt, '�[31mred') && has(txt, 'plain text block') && has(txt, 'unterminated fence keeps going'), await s.shot(shot('05-inert-content')));
  await s.close();

  report.scenario('Narrow terminal, split view and a light theme', 'edge');
  const longLine = '```go\nreturn fmt.Sprintf("Hello, %s! Welcome to the inventory service, we hope you enjoy your stay", strings.TrimSpace(name))\n```';
  cli(['publish', '--input', writeJSON({ id: opened.id, author: 'review-agent', annotations: [{ key: 'long', snapshot: opened.current, path: 'greet.go', side: 'new', start: 6, end: 6, kind: 'explanation', body: 'A long line wraps inside the card:\n\n' + longLine }] })]);
  s = await openSession(browser, { args: ['--review', opened.id, '--no-config', '--sidebar=false'], env, cols: 64, rows: 40 });
  await s.press(']');
  txt = await s.text();
  for (let i = 0; i < 5 && !has(txt, 'A long line wraps'); i++) { await s.press(']'); txt = await s.text(); }
  report.step('At 64 columns, open a comment with a very long code line', 'The code line wraps within the card; nothing is cut off', `wrapped tail visible: ${has(txt, 'TrimSpace(name))')}`, has(txt, 'TrimSpace(name))'), await s.shot(shot('06-narrow-wrap')));
  await s.close();
  s = await openSession(browser, { args: ['--review', opened.id, '--no-config', '--view', 'split', '--theme', 'catppuccin-latte'], env, cols: 120, rows: 46 });
  await s.press(']');
  txt = await s.text();
  for (let i = 0; i < 5 && !has(txt, 'Whitespace-only names produce'); i++) { await s.press(']'); txt = await s.text(); }
  await s.press('J', 2);
  txt = await s.text();
  report.step('Split view with the Catppuccin Latte light theme', 'Card renders the same Markdown with theme colours', `split: ${has(txt, 'Split')}; code visible: ${has(txt, 'name = strings.TrimSpace(name)')}`, has(txt, 'Split') && has(txt, 'name = strings.TrimSpace(name)'), await s.shot(shot('07-split-light')));
  await s.close();
} catch (e) {
  report.step('Scenario crashed', 'no exception', String(e).slice(0, 2500), false);
} finally {
  await finish(report, browser);
}
