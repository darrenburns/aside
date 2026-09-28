// A repository with two widely separated changes in one file, an unchanged
// helper file, and a second round of edits applied later ("agent response").
import { makeRepo, JOB } from './browser-driver.mjs';
import fs from 'fs';

export function contextFixture(name = 'context') {
  const lines = ['package inventory', '', 'import (', '\t"errors"', '\t"fmt"', ')', ''];
  lines.push('// Item is one stocked product.', 'type Item struct {', '\tSKU   string', '\tName  string', '\tCount int', '}', '');
  lines.push('// Store holds items by SKU.', 'type Store struct {', '\titems map[string]Item', '}', '');
  lines.push('// NewStore returns an empty store.', 'func NewStore() *Store {', '\treturn &Store{items: map[string]Item{}}', '}', '');
  lines.push('// Add stocks an item, replacing any existing entry.', 'func (s *Store) Add(item Item) {', '\ts.items[item.SKU] = item', '}', '');
  for (let i = 1; i <= 6; i++) {
    lines.push(`// helper${i} is padding so the two changes are far apart.`, `func helper${i}() int {`, `\treturn ${i}`, '}', '');
  }
  lines.push('// Remove takes count items out of stock.', 'func (s *Store) Remove(sku string, count int) error {', '\titem, ok := s.items[sku]', '\tif !ok {', '\t\treturn errors.New("unknown item")', '\t}', '\titem.Count -= count', '\ts.items[sku] = item', '\treturn nil', '}', '');
  lines.push('// Describe formats an item.', 'func Describe(item Item) string {', '\treturn fmt.Sprintf("%s (%d)", item.Name, item.Count)', '}');
  const original = lines.join('\n') + '\n';
  const changed = original
    .replace('\ts.items[item.SKU] = item\n}', '\tif item.Count < 0 {\n\t\titem.Count = 0\n\t}\n\ts.items[item.SKU] = item\n}')
    .replace('\titem.Count -= count\n', '\tif count > item.Count {\n\t\treturn fmt.Errorf("only %d %s left", item.Count, item.Name)\n\t}\n\titem.Count -= count\n');
  const helper = 'package inventory\n\n// Total counts every item in the store.\nfunc (s *Store) Total() int {\n\ttotal := 0\n\tfor _, item := range s.items {\n\t\ttotal += item.Count\n\t}\n\treturn total\n}\n';
  const repo = makeRepo(`${JOB}/fixtures/${name}`, { 'inventory.go': original, 'total.go': helper, 'README.md': '# inventory\n' }, { 'inventory.go': changed });
  return { repo, original, changed, helper };
}

// The agent's follow-up round: reject negative counts instead of clamping, and
// add validation in Remove.
export function agentRound(repo) {
  const p = `${repo}/inventory.go`;
  let text = fs.readFileSync(p, 'utf8');
  text = text.replace('\tif item.Count < 0 {\n\t\titem.Count = 0\n\t}\n', '\tif item.Count < 0 {\n\t\tpanic("negative stock for " + item.SKU)\n\t}\n');
  text = text.replace('\tif count > item.Count {', '\tif count <= 0 {\n\t\treturn errors.New("count must be positive")\n\t}\n\tif count > item.Count {');
  fs.writeFileSync(p, text);
}
