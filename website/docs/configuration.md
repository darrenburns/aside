---
title: Configuration
description: Customize layouts, themes, terminal pane pairing, and storage paths in config.yaml.
section: Reference
order: 8
---

# Configuration

## Config file

Aside reads `aside/config.yaml` from your platform config directory:

| Platform | Default path |
| --- | --- |
| macOS | `~/Library/Application Support/aside/config.yaml` |
| Linux | `~/.config/aside/config.yaml` |
| Windows | `%LOCALAPPDATA%\aside\config.yaml` |

Setting `XDG_CONFIG_HOME` overrides the base directory on every platform (`$XDG_CONFIG_HOME/aside/config.yaml`).

### Precedence

Settings apply in this order:

1. Command-line flags
2. Config file (`--config /path/to/file.yaml`, or the default path above)
3. Built-in defaults

Pass `--no-config` to ignore `config.yaml`. Unrecognized keys or invalid values return an error at startup so typos never fail silently.

To save your current layout, wrap, whitespace, intraline, theme, and sidebar-gradient choices from inside Aside, open `Ctrl+P` and run **Save view settings as defaults**.

## Example `config.yaml`

```yaml
view: split
theme: lantern
sidebar-gradient: theme
intraline-style: background
nerd-fonts: auto
sidebar: true
show-symbols: true
wrap: true
ignore-whitespace: false
open-unread: true
launcher: auto
reuse-scope: tab
```

## All options

| Key | Type | Default | Values |
| --- | --- | --- | --- |
| `view` | string | `unified` | `unified`, `split` (aliases: `side-by-side`, `sidebyside`) |
| `theme` | string | `lantern` | Any built-in theme name (see [Themes](#themes)) |
| `sidebar-gradient` | string | `theme` | `theme` (match active theme), `off`, or any theme name |
| `intraline-style` | string | `background` | `background` (`bg`), `underline`, `off` |
| `nerd-fonts` | string | `auto` | `auto` (on in Ghostty & Herder), `true`, `false` |
| `sidebar` | bool | `true` | `true`, `false` |
| `show-symbols` | bool | `true` | `true`, `false` (`+/-` diff markers) |
| `wrap` | bool | `true` | `true`, `false` |
| `ignore-whitespace` | bool | `false` | `true`, `false` |
| `open-unread` | bool | `true` | `true`, `false` (open newest unread agent activity when launched without target flags) |
| `launcher` | string | `auto` | `auto`, `hc` (Herder), `custom`, `none` |
| `open-command` | string | `""` | Command template to spawn an Aside pane (`launcher: custom`) |
| `focus-command` | string | `""` | Command template to focus an Aside pane (`launcher: custom`) |
| `send-command` | string | `""` | Command template to prompt a paired agent (`launcher: custom`) |
| `siblings-command` | string | `""` | Command template listing sibling pane IDs (`launcher: custom`) |
| `reuse-scope` | string | `tab` | `tab` (reuse within current tab), `global` (reuse any running Aside) |
| `auto-apply-updates` | bool | `true` | `true`, `false` |

### `sidebar-gradient`

Paints a soft gradient behind the sidebar and its divider. `theme` derives it from the active theme, `off` uses a flat background, and naming another theme (such as `amethyst` or `patina`) borrows that palette's gradient while keeping the diff in your main theme. Preview options live via `Ctrl+P` → **Sidebar gradient…**.

### `intraline-style`

Controls how character-level changes inside a modified line stand out: `background` tints changed spans, `underline` underlines them, and `off` shows line-level colors only. Press `i` to cycle styles live.

### `nerd-fonts`

`auto` enables Nerd Font file and status icons in Ghostty and Herder and uses clean Unicode glyphs elsewhere. Set `true` if your terminal uses a Nerd Font, or `false` to always use plain Unicode.

## Themes

Press `t` inside Aside to preview and switch themes live, or set `theme` in `config.yaml` (or `--theme`).

### Signature Aside themes

| Theme | Mode | Palette |
| --- | --- | --- |
| `lantern` *(default)* | Dark | Indigo night, lantern amber, river cyan, blossom pink |
| `moonstone` | Dark | Blue slate, moonlit lavender, sea glass, warm peach |
| `bonsai` | Dark | Forest charcoal, fresh sage, jade, fired copper |
| `garnet` | Dark | Dark burgundy, antique rose, lavender, champagne |
| `kintsugi` | Dark | Glazed charcoal, gold seams, indigo glaze, persimmon |
| `amethyst` | Dark | Violet dusk, amethyst, clear sky, butter yellow |
| `patina` | Dark | Oxidized verdigris slate, patinated turquoise, burnished copper, wisteria |
| `washi` | Light | Handmade mulberry paper, sumi ink, vermilion seal, indigo, plum |
| `alpenglow` | Dark | Polar midnight snow-shadow, horizon coral, glacier cyan, twilight violet |
| `dotonbori` | Dark | Osaka night street, yuzu gold, coral pink, neon turquoise |
| `night-city` | Dark | Midnight asphalt, holosign magenta, cyber cyan, acid gold |
| `skyline` | Dark | Steel-graphite night, ice blue, window gold, beacon rose |

### Additional built-in themes

Aside also ships with 31 classic dark and light palettes:

- **Dark**: `abyss`, `amber`, `aurora`, `catppuccin`, `cyberdeck`, `dracula`, `dwarven`, `galaxy`, `gruvbox`, `hearthstone`, `kanagawa`, `midnight-ember`, `monokai`, `neon-reef`, `nord`, `obsidian-tide`, `phosphor`, `rose-pine`, `solarized`, `tokyo-night`, `understory`, `velvet`
- **Light**: `catppuccin-latte`, `dracula-light`, `gruvbox-light`, `kanagawa-lotus`, `monokai-light`, `nord-light`, `rose-pine-dawn`, `solarized-light`, `tokyo-night-day`

## Environment variables

| Variable | Effect |
| --- | --- |
| `ASIDE_DATA_DIR` | Overrides the local review store directory for the UI, CLI, and MCP server |
| `ASIDE_REDUCED_MOTION` | Set to `1` (or `true`) to disable animations while keeping tints and labels |
| `ASIDE_ENDPOINT` | Current terminal pane ID when using `launcher: custom` |
| `ASIDE_INSTANCE` | Names this Aside UI instance for `aside show` targeting (`--instance` overrides it) |
| `XDG_CONFIG_HOME` | Overrides the base directory for `aside/config.yaml` |
| `XDG_DATA_HOME` | Overrides the base directory for `aside/reviews` when `ASIDE_DATA_DIR` is unset |
| `CLAUDE_CONFIG_DIR` | Replaces `~/.claude` when running `aside setup` |

## Local review store

Reviews, snapshots, and UI state live on disk under `aside/reviews` in your platform data directory:

- **macOS**: `~/Library/Application Support/aside/reviews`
- **Linux**: `~/.local/share/aside/reviews`
- **Windows**: `%LOCALAPPDATA%\aside\reviews`

Set `ASIDE_DATA_DIR` to store reviews somewhere else (for example, an isolated scratch directory). Make sure your terminal UI, CLI commands, and MCP server share the same `ASIDE_DATA_DIR` when overriding it.
