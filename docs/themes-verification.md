# Aside themes

Select a theme with `t`, or launch with `aside --theme NAME`.

| Theme | Mode | Colors |
| --- | --- | --- |
| Moonstone | Dark | Slate blue, lavender, sea glass and peach |
| Bonsai | Dark | Forest charcoal, sage, jade and copper |
| Garnet | Dark | Dark burgundy, rose, lavender and champagne |
| Kintsugi | Dark | Glazed charcoal, gold, indigo glaze and persimmon |
| Amethyst | Dark | Violet dusk, amethyst, clear sky and butter yellow |
| Lantern | Dark | Indigo night, lantern amber, river cyan and blossom pink |
| Patina | Dark | Oxidized verdigris slate, patinated turquoise, burnished copper and tarnished wisteria |
| Washi | Light | Handmade mulberry paper, sumi ink, vermilion hanko seal, aizome indigo and plum |
| Alpenglow | Dark | Polar midnight snow-shadow, sunset horizon coral, glacier cyan and twilight violet |
| Dotonbori | Dark | Wet Osaka night street, signboard yuzu gold, chochin coral pink and canal neon turquoise |
| Night City | Dark | Rain-slicked midnight asphalt, holosign magenta, cyber cyan and headlight acid gold |
| Skyline | Dark | Metropolitan steel-graphite night, glass-tower ice blue, lit office-window gold and spire beacon rose |

These palettes register through Terma’s existing `RegisterTheme` API. The existing picker, preview, configuration and CLI validation discover them automatically. Text, syntax, diff backgrounds, selection gutters, review cards, focus, inputs and scrollbars use the theme’s semantic colors.

## Verification

- **235 passing test cases**, including **22 Aside snapshot tests**; `go vet ./...` and `git diff --check` pass.
- Each theme has a snapshot at 120 × 36 with a split diff, selected lines, finding/explanation cards and the review navigator. All six were rendered to PNG and visually inspected.
- Contrast tests require at least **4.5:1** for primary/secondary body text on base, surface and hover backgrounds, and focused selection text. Every syntax role must reach **3:1** on context, added and removed line backgrounds. These are targeted regression checks, not a claim of universal accessibility certification.
- Race tests were not rerun for these palette-only changes; theme registration happens at startup and no concurrency or persistence behavior changed. Native Ghostty rendering was not separately tested.

### Moonstone, Bonsai and Garnet

Browser verification ran the real native binary through Terma’s PTY launcher in the default 895 × 863 browser viewport, with a new disposable Git repository and isolated review store. Inspected all three palettes with a unified diff, new-line selection, old/new anchors, comments and hatched surrounds. Verified live preview, Escape restoring the prior theme, and Enter applying Garnet and Bonsai.

### Kintsugi, Amethyst and Lantern

Browser verification ran the real native binary through Terma’s PTY launcher at 120 × 36 in a split diff, with a disposable Git repository and isolated review store seeded with a finding and an explanation. Verified `--theme kintsugi` at startup, live preview from the picker, Escape restoring Kintsugi, and Enter applying Lantern. Selected a new-side line and opened the comment editor in Kintsugi and Lantern. Amethyst was checked through its snapshot only; its screenshot below is that snapshot, not a browser capture.

### Patina and Washi

Browser verification ran the real native binary through Terma’s PTY launcher at 120 × 36 in a split diff, with a disposable Git repository and isolated review store seeded with an explanation (`PeakC`) and a finding (`zero PeakC`). Verified `--theme patina` at startup, live preview from the Themes picker, `Escape` restoring Patina, applying Washi via `Enter`, and opening/canceling the inline reply composer in Washi light mode.

### Alpenglow, Dotonbori, Night City and Skyline

Browser verification ran the real native binary through Terma’s PTY launcher at 120 × 36 in a split diff, with a disposable Git repository and isolated review store seeded with an explanation (`Headway`) and a finding (`zero Headway`). Verified `--theme alpenglow` at startup, live preview from the Themes picker (`t` → `night`), `Escape` restoring Alpenglow, applying Dotonbori, Night City, and Skyline via `Enter`, and opening/canceling the inline reply composer in Night City.

## Moonstone

![Moonstone in the browser terminal](../snapshot-output/evidence/themes/moonstone.jpg)

## Bonsai

![Bonsai in the browser terminal](../snapshot-output/evidence/themes/bonsai.jpg)

## Garnet

![Garnet in the browser terminal](../snapshot-output/evidence/themes/garnet.jpg)

## Kintsugi

![Kintsugi in the browser terminal with the comment editor open](../snapshot-output/evidence/themes/kintsugi.jpg)

## Amethyst

![Amethyst snapshot](../snapshot-output/evidence/themes/amethyst.jpg)

## Lantern

![Lantern in the browser terminal with the comment editor open](../snapshot-output/evidence/themes/lantern.jpg)

## Patina

![Patina in the browser terminal](../snapshot-output/evidence/themes/patina.jpg)

## Washi

![Washi in the browser terminal with the reply composer open](../snapshot-output/evidence/themes/washi.jpg)

## Alpenglow

![Alpenglow in the browser terminal](../snapshot-output/evidence/themes/alpenglow.jpg)

## Dotonbori

![Dotonbori in the browser terminal](../snapshot-output/evidence/themes/dotonbori.jpg)

## Night City

![Night City in the browser terminal with the reply composer open](../snapshot-output/evidence/themes/night-city.jpg)

## Skyline

![Skyline in the browser terminal](../snapshot-output/evidence/themes/skyline.jpg)

[Raw test results and screenshots](../snapshot-output/evidence/themes/)
