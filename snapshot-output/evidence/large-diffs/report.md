# Large diffs: PTY measurements

Fixture: 25 changed files, 15 with 3000/3000 changed lines, 10 one-line changes. 140x40 PTY, keys sent to the real process, time until the screen shows the change.

| action | main (9be4e78) | this branch |
|---|---|---|
| startup (s) | 0.919 | 0.309 |
| n to next small file (ms) | [122, 84, 89, 86, 87, 87, 88, 89, 90] | [14, 14, 16, 18, 20, 24, 13, 16, 18] |
| arrow key in small file (ms) | [77] | [3] |
| n onto 6000-line file (ms) | 576 | 3 |

New build: Enter reveal 504 ms, mouse click on Show diff 499 ms, big00 still shown after returning: True.
Screens: pty-big_file.txt (collapsed), pty-clicked.txt (after clicking Show diff).
