# Responsive window

How the App VPN window behaves at every size other than its default one. Class names, sizes and tokens are those of `src/appvpn/ui/app.css`. Texts stay those of [`COPY.md`](COPY.md): this spec adds none.

Reference: Speedtest (`src/speedtest/ui/app.css` of speedtest-fygoos, responsive since 1.2.0-1). Same thresholds, same navigation, same `.main` that scrolls. The differences are listed in section 10.

The values below were tried in a prototype on the real window with the states of `tests/ui/`. The prototype is not in this repo. "Read" marks what comes from the code and was not seen on a screen.

## 1. Defects today

### Phone and tablet

| # | Size | Page | Defect |
| --- | --- | --- | --- |
| 1 | 320, 390, 768 | all | The rail keeps 72 px of the width: at 320, a card has 200 px, its content 158 |
| 2 | 320, 390 | Apps | Columns overlap: the IP address is drawn over the status chip, the switch is cut in half by the edge of the card (content 234 in 198 at 320). The headers are cut: "STATU", "IP ADDRE" |
| 3 | 320, 390 | Apps | App names cut to "qBi...", "Pr...", "Home ...", without even a tooltip (`tbody th`) |
| 4 | 320 | Overview | "Change location" and "Run again" run out of their card and are cut. The IP address breaks over 2 lines, the server name over 3 |
| 5 | 320 | Overview | The header takes 3 lines (120 px): Reconnect falls under the title, then the provider |
| 6 | 320 | Overview, Apps | The sign of the banner is alone on its line, above the title. A banner with a sentence and a button is over 220 px high |
| 7 | 320 | Location, with a file | "Replace file" runs out of the card. The addresses break every 2 or 3 characters, over 6 lines |
| 8 | 320 | Location | The page opens scrolled by 73 px: the title of the Country card is hidden. `reveal()` uses `scrollIntoView`, which scrolls the page as well as the list. At 844x390 it hides the search field too |
| 9 | 320 | Location | The name of the current city, its "Current" chip and its note are wider than the row (211 in 158) and are cut |
| 10 | 320 | Sign in | One tile per row, for 9 providers: 1574 px to scroll in a window of 504 |
| 11 | 320 | Apps, with a notice | The header and the notice are fixed: 247 px are left for the table, which scrolls inside |
| 12 | 844x390 | all | The header (64) is fixed: 326 px are left. Overview is 1017 px high in one column, although two would fit |
| 13 | 821 to 900 | Overview, Location | One column up to 900 px, two are asked for from 821 |
| 14 | 390 and less | all | Targets under 44 px: buttons 38, links 24 (19 in `.says`), switches 24, fields 40, countries 42, back button 36 |
| 15 | any phone | sign in, Settings, Location | Fields have a text of 14 px: iOS zooms the page when they take the focus (read) |
| 16 | under 900 | Settings, Location | The error of a change is at the top of a page that scrolls: after pressing a switch lower down, it is out of sight (read) |
| 17 | touch | all | No hover: the names in the rail, the status under the dot, the help of "Choose again" and "Not found" and the end of cut names can't be read (section 6) |
| 18 | phone | all | No `viewport-fit=cover` and no safe area (read) |

### Full screen

| # | Size | Page | Defect |
| --- | --- | --- | --- |
| 19 | 1920x1080, 2560x1440 | Overview | The four cards have the same height, so Connection, Apps and Leak test are more than half empty. At 2560 each is 1212 px wide for 3 lines of text |
| 20 | 1519 and more | all | Nothing grows: the place stays at 24 px, the speeds at 20, the text at 14 |
| 21 | 1920, 2560 | all | No limit of width: the banner and the table go from edge to edge. On Apps, up to 1300 px between a chip and its switch |
| 22 | 1519 and more | Location | The rows stay at the top of cards as high as the window; "Connect" is 365 px (1519x784) to 1000 px (2560x1440) under the last city |
| 23 | 1920, 2560 | Settings | Everything is in the top half (third) of the window |
| 24 | 1920, 2560 | Sign in | Tiles of 140 px in the middle of an empty page |

### What is already right, to keep

- No horizontal scroll of the page at any size: the content is cut instead.
- No inline style is set by the JS. There is nothing to turn into classes.
- `color-scheme` is on `:root` and `:root.dark`: the scrollbars follow the theme.
- The chart is an SVG with `preserveAspectRatio="none"` and `non-scaling-stroke`: it follows its box and needs no redraw. Never give it a fixed height without a query.

## 2. Thresholds

**The hard rule: at exactly 1100x596 no new query matches.** Each new rule is in one of the queries below, and nothing is added outside them. The bounds end in `.98` or `.02`, as in Speedtest: a browser zoom gives widths such as 1099.5.

| Name | Query | At 1100x596 |
| --- | --- | --- |
| Small | `(max-width: 1099.98px)` | no, width |
| Written | `(max-width: 1099.98px), (min-width: 1100px) and (min-height: 700px)` | no, width, then height |
| One column | `(max-width: 820.98px)` | no |
| Phone | `(max-width: 559.98px)` | no |
| Bottom bar | `(max-width: 559.98px), (max-width: 820.98px) and (min-height: 480.02px)` | no |
| Low | `(max-width: 1099.98px) and (max-height: 480px)` | no |
| Low phone | `(max-width: 559.98px) and (max-height: 480px)` | no |
| Landscape | `(min-width: 560px) and (max-width: 1099.98px) and (max-height: 480px)` | no |
| Tall | `(min-width: 1100px) and (min-height: 700px)` | no, height |
| Large | `(min-width: 1400px) and (min-height: 700px)` | no |
| Full | `(min-width: 1700px) and (min-height: 860px)` | no |
| Capped | `(min-width: 1700px)` | no |
| Centred | `(min-width: 1700px) and (min-height: 1200px)` | no |

- They go in one block at the end of `app.css`, in this order, before the `prefers-reduced-motion` rule. The order matters: each refines those above it.
- "Compact" (821 to 1099) is Small without One column: it has no query of its own.
- 1100 to 1399 px wide and under 700 high, or a wider window under 700 high: as today, apart from the cap.
- **The five width queries of today go away** (`419px`, `519px` twice, `860px`, `900px`). What is still needed is in the queries above. They don't match at 1100, so removing them changes nothing there.
- Full needs 860 px of height (as Speedtest): at 1700x700 its sizes would make Overview scroll.

## 3. Navigation

### Bottom bar

Phone, and tablet in portrait. Markup of `frame.js` unchanged.

- 4 items, in the order of the code: Overview, Location, Apps, Settings. Icon 20, label under it.
- `.vpn { flex-direction: column-reverse }`. The bar is first in the code and first for Tab, as the rail.
- `.side`: full width, `flex-direction: column-reverse` (the status goes above the links without `order`), `padding: 4px 8px max(8px, env(safe-area-inset-bottom))`, `border-top` instead of `border-right`. `.logo` and `.grow` are hidden.
- `.links`: a row, gap 4. `.side a`: `flex: 1 1 0`, height 48, column, gap 2.
- Label: `.side a::after { content: attr(aria-label); font-size: var(--f-xs); line-height: 14px; font-weight: 500 }`. The name for screen readers stays `aria-label`.
- Active item: the one of today, `--sel` behind and `--accent-text`, on the whole width of the item.
- **Status line.** The dot is the only place where Location, Settings and Apps say if the apps are protected. In the bar, `.dot` is a line of 20 px above the links: point of 8 px, then its word (`::after`, `attr(aria-label)`, `--f-xs`, 600), centred, in the colour of its tone. Hidden on Overview, where the banner says it (`.side:has(a[href="#overview"][aria-current]) .dot`), and in Low phone.
- Heights without a safe area: 61 on Overview, 81 elsewhere.

### Rail

Everywhere else, phone in landscape included.

- Under 1100, and in Tall and above: the labels are written under the icons (Written query). `.side a` is 64x52, `.dot` has its word under it, on two lines when needed. Rail of 72; in Large 88, with items of 72.
- Landscape: no logo, items 48, gaps 4, `padding: 8px 0`, `overflow-y: auto` in case it is lower than 280 px. Width `calc(72px + env(safe-area-inset-left))`.
- 1100 to 1399 under 700 high: icons and tooltips, as today.

### Safe areas

- `index.html`: `<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">`. No effect on a desktop.
- Top: `.top`, in One column. Bottom: `.side` in the bar, and `.center` for the pages without navigation (sign in, not an admin, not responding). Left: `.side` as a rail. Right: `.main` as long as there is a rail. A page without navigation in landscape also needs the left one: `.main:only-child { padding-left: env(safe-area-inset-left) }` in Small.
- `.content` in a rail layout needs the bottom one: add `env(safe-area-inset-bottom)` to its bottom padding in Small.

### What scrolls

In Small, `.main` scrolls, not `.content`: `overflow: hidden auto; overscroll-behavior: contain`. `.content`, `.content.fit` and `.center` become `flex: 1 0 auto; overflow: visible`. `.top` is `position: sticky; top: 0; z-index: 6; background: var(--bg)`, and `static` in Low. The notices under the header scroll away with the page.

Two changes of JS come with it:

1. `app.js`, `draw()`: when `opens`, after `patch(main, html)`, `main.scrollTop = 0`. `replace()` keeps the scroll of the box itself, so a page would open where the last one was (seen in the prototype).
2. `location.js`, `reveal()`: scroll the list alone, not the page. Compare the rectangles of the row and of its parent, and change `parentElement.scrollTop`. Never `scrollIntoView`.

## 4. Pages, block by block

### Shared parts

| | Small | One column | Phone | Tall | Large | Full |
| --- | --- | --- | --- | --- | --- | --- |
| `.top` | 64 | min 52, padding 4 16, wraps | same | 64 | 64 | 64 |
| `.content` padding, gap | 16 24 20, 16 | 12, 12 | 12, 12 | as today | gap 20 | gap 20 |
| `--pad-card` | 16 20 | 14 | 14 | 16 20 | 16 28 | 24 32 |
| Columns | 2 | 1 | 1 | 2 | 2 | 2 |
| `.btn`, `.btn.lg` | 44, 48 | same | same | 38, 44 | 38, 44 | 44, 52 |
| `.input`, `.search` | 44, text 16 | same | same | 40 | 40 | 44 |
| `.chip` | 26 | 26 | 26 | 26 | 28 | 32 |

Landscape: header min 48 and not sticky, content 12 16, gap 12.

The larger texts are the **tokens given again on `:root`** in the query: the house rule holds, no text size is written in a component.

| Token | Default | Large | Full |
| --- | --- | --- | --- |
| `--f-xs` | 12 | 12 | 13 |
| `--f-s` | 13 | 14 | 15 |
| `--f-m` | 14 | 15 | 16 |
| `--f-l` | 16 | 18 | 20 |
| `--f-xl` | 20 | 22 | 24 |
| `--f-2xl` | 24 | 32 | 40 |
| `--g-m`, `--g-l` | 12, 16 | 12, 20 | 16, 20 |

Capped: `.top`, `.top.brand`, `.alerts:not(.in)` and `.content` have `padding-inline: max(24px, calc((100% - 1600px) / 2))`. The rail stays at the left edge of the window. The title of the page is on the edge of the cards.

Header, Phone: `.provider` (Overview) and `[data-region="current"]` (Location) go under the title, `order: 1; flex: 1 1 100%`. They are text, not controls: the focus order does not change. The count of Apps stays beside its title. `.top .btn { min-width: 0 }`.

### Overview

Order in the code, never changed: banner, Connection, Speed, Apps, Leak test.

**Phone and One column**
- Everything stacked. `.grid2` has no fixed row (`grid-template-rows: none`), `.content.fit > .grid2` is `flex: none; min-height: 0`.
- `dl`: first column 112. Chart: 120 high, `flex: none`.
- `.applist`: the whole list, no scroll inside, rows min 40.
- `.tested` goes under the title of its card, on its own line (`order: 1; flex: 1 1 100%`): it is text. "Run again" stays at the right of the title.
- Phone: the button of the banner is on its own line, full width.

**Compact and Landscape**
- 2x2 grid, rows as high as their content. The page scrolls. `.grid2 .chart { flex: 1 0 96px }`: it takes what the card beside it leaves.
- `.applist { max-height: 238px }` with its scroll, as today: 20 apps would leave the Leak test beside an empty column.

**Tall and above.** Three rows, so that only what can use the height gets it:

```css
.content.fit > .grid2 { grid-template-rows: max-content minmax(40px, 1fr) max-content; min-height: 480px; max-height: 760px; }
.grid2 > :nth-child(1) { grid-area: 1 / 1; }           /* Connection */
.grid2 > :nth-child(2) { grid-area: 1 / 2 / span 2; }  /* Speed */
.grid2 > :nth-child(3) { grid-area: 2 / 1 / span 2; }  /* Apps */
.grid2 > :nth-child(4) { grid-area: 3 / 2; }           /* Leak test */
```

- Connection and Leak test have the height of their content. The chart and the list of apps take the rest. The rows are `max-content`, not `auto`: with `overflow: hidden` on the cards, `auto` rows shrink and cut the last line (seen at 1519x784 with a long place).
- `.applist { flex: 1 1 0 }`, its rows `flex: 1 0 auto; max-height: 60px` (72 in Full): 5 apps fill the card at 1519x784. More than fit: they scroll in the card.
- Sizes:

| | Default | Large | Full |
| --- | --- | --- | --- |
| `.banner`, `.sign` | 64, 40 | 72, 48 | 96, 56 |
| `.place` | 24/32 | 32/40 | 40/48 |
| `.speeds .v` | 20/28 | 32/40 (`--f-2xl`) | 40/48 |
| `dl` columns, line | 140, 24 | 180, 28 | 220, 36 |
| `.grid2` max height | | 760 | 860 |

- Measured, connected with a port and a passed test: at 1519x784 Connection 226, Speed 362, Apps 346, Leak test 210; at 1920x1080 282, 582, 558, 258. No page scroll from 1100x700.
- Centred: `margin-top: auto` on the banner region, `margin-bottom: auto` on `.grid2`. They move together.

### Location

- **Phone, One column**: Country, then City. Both lists keep a scroll inside: with 100 countries on the page, City and "Connect" would be 5000 px lower. `max-height: clamp(216px, 36vh, 312px)` on a phone, 336 above, 220 in Landscape. A row cut by the edge shows that there is more. No `overscroll-behavior` on them: at the end of the list the page goes on.
- `.item`, Phone: the grid of today's 419 px query (code, name, tick; the note under the name), min 48. Elsewhere under 1100: min 44.
- `.option`, Phone: the note goes under the name (`flex-wrap: wrap`; the note `flex: 1 0 calc(100% - 30px); margin-left: 30px`), "Current" stays at the right of the name. `height: auto; min-height: 52px` under 1100: a long city takes two lines.
- "Connect" on the whole width, 48. A long place wraps: `white-space: normal; height: auto; min-height` on this button, under 1100.
- **Compact, Landscape**: two columns, cards as high as their content, lists limited as above.
- **Tall and above**: two columns, `.cols { align-items: start; max-height: 880px }`, `.cols > .card { max-height: 100% }`, lists `flex: 0 1 auto`. Each card is as high as its content, up to the window: a long list scrolls in its card, and "Connect" is right under the cities. Rows: countries 42, then 48 and 52; cities 52, then 60 and 68.
- **With a file** (`.filecard`): Phone: name, then "Replace file" on its own line, full width. Large: `width: 100%; max-width: 960px; align-self: center`.

### Apps

- **Phone**: rows on two levels, section 7.
- **One column above 559, Compact, Landscape**: the table with its 4 columns, cell padding 12. The page scrolls, not the card (`.table { flex: none; overflow: visible }`), and the header of the table is not sticky.
- **Tall and above**: rows `height: clamp(46px, calc((100vh - 300px) / 8), 72px)`, "Docker apps" 40. They use the height without being out of proportion: 60 at 1519x784, 72 at 1080. Cell padding 28 in Large. Beyond the window the card scrolls inside, with its sticky header, as today.
- The sentence about Settings stays under the table.
- Centred: `.stack::before, .stack::after { content: ""; flex: 1 1 0 }`. The banner of the page moves with the table; the notices under the header stay at the top.

### Settings

- One column up to 820: the order of the code, Account, Port forwarding, Protection, Diagnostics, About. Two columns above.
- Phone: `.acts` on its own line, its buttons and those of Diagnostics `flex: 1 1 auto`, so they fill their lines. Three buttons (file and password): two, then "Sign out".
- Forms (token, password, address of qBittorrent): the field on the whole width, the buttons under it. This is the wrapping of today.
- Large and Full: the tokens make the cards larger. No third column: it would only shorten the page.
- Centred: `.content:not(.fit)::before, ::after { content: ""; flex: 1 1 0 }`.
- No page scroll from 1100x700, port forwarding on with all its lines included. At 1100x596 that state scrolls today and still does (README, House rules).

### Sign in, step 1

- Phone: 2 tiles per row, `.choices > li { flex: 0 0 calc(50% - 6px) }`, `.choice { width: 100%; min-height: 116px; padding: 16px 8px 10px }`. The ninth stays centred. 9 tiles fit in 390x844 without scrolling.
- 560 to 1099: tiles of 140 as today, 4 or 5 per row.
- Large: tiles of 168, logo 52. Full: 200, logo 64, gap 16. The limits follow so that the rows stay 5 and 4, 4 and 4, 3 and 3:

| | Default | Large | Full |
| --- | --- | --- | --- |
| `.providers` max width | 760 | 900 | 1072 |
| 6 tiles | 444 | 528 | 632 |
| 7 or 8 tiles | 596 | 708 | 848 |

  This replaces "they never grow with the window" (README, comment of `app.css`).
- The logo grows by CSS (`.choice .mark, .choice .mono { width; height }`), not by a new size in `logos.js`.

### Sign in, step 2, and the pages with one message

- Phone: `.signin` on the whole width, `.center` padding 16 12. The head wraps.
- `.drop` under 1100: `height: auto; min-height: 64px; padding-block: 12px`. The selectors `.signin:has([type="password"]) .drop:not(.more)` and `.center:has(.drop):has([type="password"])` are stronger than a plain one: write them again in the query, or the button of 44 px touches the edge.
- Large: 600 wide. Full: 680.
- "App VPN is not responding" and "Open App VPN from the FygoOS desktop, as an admin.": centred at every size, no navigation.

## 5. States

- **Banner and notices, Small**: `flex-wrap: wrap`, the sentence `flex: 1 1 180px`, so the sign stays beside it at 320. Phone: the button under it, full width, 44. `.banner.slim`: its title on its own line.
- **Error of a change** (`[data-region="problem"]`), Small: `position: sticky`, 8 px under the header (72, One column 60, Low 8), `z-index: 5`, `background: var(--bg); border-radius: var(--r-m)`. The background is needed: `--bad-soft` is transparent in dark and the page would show through. Seen from any place of Settings.
- **Notices under the header** are not sticky: up to 150 px of a small phone, for as long as the problem lasts. The status line keeps saying "Status unknown" or "Apps exposed".
- **Not an admin**: there is no read-only mode (README, admins only). The page has one message.
- **Dialogs**: Phone `width: 100%; max-width: calc(100% - 24px); max-height: calc(100% - 24px)`, both buttons on one line, `flex: 1 1 0`, Cancel first. Elsewhere under 1100, 420 wide. Large 480. Centred everywhere. Longer than the screen (long names at 320, zoom): the dialog scrolls inside. The page behind does not move.
- **Open lists**: the window has no dropdown. The countries and the cities are lists in the page: nothing can leave the screen. Never replace them with a `<select>`.
- **Very long strings**: `overflow-wrap: anywhere` on `.main` in Small. In the Written query, the names cut today wrap: `.cut`, `.tested`, `.who b`, `.who span`, `.files span`, `.drop.chosen b`, `tbody th`, with `white-space: normal; overflow: visible; overflow-wrap: anywhere`, and `.applist b { min-width: 0; overflow-wrap: anywhere }`. Chips never wrap. A very long place may make Overview scroll in a large window: as today, it scrolls rather than hide.
- **Empty lists**: "No app can use the VPN yet" keeps its card on the whole height at 1100x596; elsewhere too, it is one centred message. "No country found": the button "Clear search" is 44 under 1100.
- **Loading**: same grid as the page, so nothing jumps. `.skel.fill` follows the rules of `.chart`. The status says "Loading".
- **Not responding, with old values**: `.stale` unchanged. On Location, Apps and Settings the notice is above the cards, its button full width on a phone, and the status says "Status unknown".

## 6. Touch

### 44 px, everywhere under 1100

In FygoOS a window is never narrower than 1100: under it, it is a phone, a tablet or a zoom. So the query is Small, without `pointer: coarse`.

| Control | Today | How |
| --- | --- | --- |
| `.btn`, `.btn.lg` | 38, 44 | height 44, 48 |
| `.input`, `.search` | 40 | height 44, text 16 (iOS does not zoom) |
| `.item`, `.option` | 42, 52 | min 44 (48 on a phone), 52 |
| `.square` (back) | 36 | 44x44 |
| `.switch` | 44x24 | drawn the same, zone: `::before { content: ""; position: absolute; inset: -10px 0 }` |
| `.link` | 24, 19 | text the same, zone: `position: relative`, `::before { inset: -10px -8px }`, more in `.says` where the link is 19: 44 at least |
| "Remove" of a file | 24 | rows `.files li` min 44, or the zones overlap |
| Links of the bar, rail | 44 | 48, 52 |

`touch-action: manipulation` on `button`, `a`, `label`. A link inside a sentence (Settings, under the table of Apps) is exempt, as in WCAG 2.5.8, and gets the zone anyway.

### Known only by hovering today

| Tooltip (`title`) | File | Where it is written |
| --- | --- | --- |
| Names of the 4 pages | `frame.js` | Label under the icon, bar and rail |
| Status, on the dot | `frame.js` | Word beside the point (bar) or under it (rail) |
| Help of "Choose again" and "Not found" | `apps.js` | The row `.tip`, already in the page for the keyboard, always shown |
| Place, or file name (`.place.cut`) | `overview.js` | The text wraps |
| "Tested with {app}" | `overview.js` | The text wraps |
| Provider, account, file (`.who`) | `settings.js` | The text wraps |
| Names of the files (`.files span`) | `signin.js` | The text wraps |
| Name of an app (`tbody th`), chosen file (`.drop.chosen b`) | `apps.js`, `signin.js` | Cut without a tooltip today: the text wraps |

All of it is in the Written query. The `title` attributes stay: at 1100x596 nothing changes.

`.tip`: `tr:has(:focus-visible) + .tip` is stronger than `.tip`. Write both selectors in each query that changes its `display` (`table-row`, and `block` on a phone), or the row jumps when its switch takes the focus. No line between an app and its help: `tr:has(+ .tip) > * { border-bottom: 0 }`.

## 7. Apps on a phone: rows on two levels

```
+--------------------------------------------+
| qBittorrent                          [ on] |   level 1: name, 600, wraps
| (v Protected) 203.0.113.24                 |   level 2: chip, then the address
+--------------------------------------------+
| Jellyfin                             [off] |
| (! Choose again)                           |
| Your choice for this app was lost. Turn... |   .tip, whole width
+--------------------------------------------+
| Docker apps                                |   group: --bg, padding 8 14
| Home Assistant                             |
| Docker app, not supported yet              |
+--------------------------------------------+
```

- `table`, `tbody`: `display: block`. `tr`: grid, `grid-template-columns: auto minmax(0, 1fr) 44px`, gap 4 8, padding 10 14, `border-bottom: 1px solid var(--line)` except the last. The cells have no height, padding nor border of their own.
- Name `1 / 1 / auto / span 2`. Status `2 / 1`. Address `2 / 2`. Switch `1 / 3 / span 2`, centred on both levels.
- "Docker app, not supported yet" (`td[colspan]`): level 2, columns 1 and 2. A Docker app that was chosen keeps its switch.
- No address (`NONE`): the "-" is hidden (`td.num:has(> .sr) > [aria-hidden]`), "Not available" stays for screen readers.
- `thead`: for screen readers only (`position: fixed`, 1 px, `clip-path: inset(50%)`).
- `display: grid` may take the table away from screen readers: add `role="table"`, `rowgroup`, `row`, `columnheader`, `rowheader`, `cell` in `apps.js`. Not visible, so 0 pixel changes. Each switch already has the name of its app.
- Overview: its rows (name, chip) fit on one line at 320. A long name wraps, the chip stays at the right.

## 8. Keyboard, zoom, motion, theme

- **Focus order**: the order of the code at every size. Overview: 4 links, Reconnect, Change location, Copy, Manage apps, list of apps, Run test. In Tall it goes down the left column, then to the Leak test. `order` is only used on text (`.provider`, `current`, `.tested`), never on a control nor on something that holds one.
- Focus hidden by the header: `scroll-padding-top` on `.main`, 64, then 52, and 0 in Low.
- Rings: `.link::before` and `.switch::before` don't change them.
- **Zoom 200 %**: 1100x596 becomes 550x298 (Low phone: bar without its status line, header that scrolls), 1519x784 becomes 760x392 (Landscape). Nothing cut, no horizontal scroll.
- On-screen keyboard: it may make a phone lower than 480: Low phone gives the height back to the form.
- **Text**: `html { text-size-adjust: 100% }` with its `-webkit-` form, in Small.
- **Motion**: no new animation nor transition. The rule of today stays last in the file.
- **Theme**: `color-scheme` is there. Every new background is a token. The sticky parts are opaque in dark.

## 9. Checklist for the QC

States: `/state/<name>` of `tests/ui/serve.mjs`. All in light and dark unless one is given.

**Default window**
1. 1100x596, every page, every state, clock frozen: 0 pixel of difference with the version before.
2. 1100x596: no new query matches (`matchMedia` of each query of section 2 is false). At 1099x596 and at 1100x700 some do.

**Every size** (320x568, 390x844, 844x390, 768x1024, 900x596, 1519x784, 1920x1080, 2560x1440, and 559/560, 820/821, 1099/1100, 1399/1400, 1699/1700 px wide)

3. No horizontal scroll: `scrollWidth` of the page is its width, and `#main` too.
4. No text over another, no text or button cut by its card.
5. `connected`, `blocked`, `exposed`, `recovered`, `pf-qbt-not-chosen`: every sentence and every button can be read whole.
6. Dark: no white scrollbar, no text seen through the header or an error.

**Under 1100**

7. 320x568, 390x844, 768x1024: bar at the bottom, 4 labels, the active one marked. 844x390, 900x596, 667x375: rail with labels.
8. 390x844, Location, Apps, Settings: the status is written above the bar, and is the word of the dot. Not on Overview.
9. 390x844, Apps `exposed`: two levels, address beside the chip, switch at the right, no "-" alone.
10. 390x844, 844x390, 900x596, Apps `recovered`: the help of "Choose again" and of "Not found" is written without hovering nor focus. It does not move when Tab reaches the switch.
11. 390x844: every button, link, switch, field, row and tile answers on 44x44 px (`elementFromPoint` 21 px around its centre). The zones of two controls don't overlap.
12. Location, with a country far down the list: the page opens at its top, the chosen country is in sight in its list, "Connect" can be reached.
13. Scroll Overview down, open Settings: the page is at its top. Wait for a refresh (2 s): the scroll does not move.
14. Settings `exposed`, scrolled down, `/fail/provider_down`, press the kill switch: the error is in sight.
15. Dialogs (`sign out`, kill switch, replace a file) at 320x568, 844x390 and 550x298: whole on the screen or scrolling inside, buttons 44, focus on Cancel, Escape closes.
16. Sign in at 320x568: two tiles per row, no name cut. Step 2 of a token, a login, a `.conf` and a `.ovpn` file with 5 files.
17. 844x390: Overview in two columns, header that scrolls, rail without a scroll.
18. Safe areas (emulated, or `env()` replaced by 34 px): nothing under the edge at the bottom, on the left in landscape, at the top, sign in included.
19. Text of the fields: 16 px.

**1100 and above**

20. 1100x700, 1400x700, 1519x784, 1920x1080, 2560x1440: no page scroll on any page, with normal names.
21. 1519x784, 1920x1080, Overview: Connection and Leak test are as high as their text; the chart and the apps take the rest; the figures of the speed are 32, then 40 px.
22. 1920x1080, 2560x1440: the content is 1600 px wide, centred between the rail and the right edge. The title is on the edge of the cards.
23. 2560x1440: every page is centred in height. The banner stays with its cards.
24. Location with 90 countries: the list scrolls in its card; "Connect" is right under the cities. Type in the search: the field does not move.
25. Sign in, 6, 8 and 9 providers: rows of 3 and 3, 4 and 4, 5 and 4 at 1400x700, 1920x1080.

**Behaviour**

26. Resize live from 2560 to 320 and back, on each page: no reload needed, the chart fills its box, a typed field, the focus and an open dialog stay.
27. Keyboard on each page at 390, 900 and 1519: the focus follows the order on the screen and is always in sight, never under the header or the bar.
28. Browser zoom 200 % in 1100x596 and 1519x784.
29. Long strings: place of 100 characters, server of 60, app of 60 without a space, file of 64, username of 60, 22 apps, 90 countries. Points 3 and 4 again.
30. `prefers-reduced-motion`: nothing moves.
31. `loading` (`slow`), stale (`down` with the window open for 10 s), `forbidden`, `no-app-listed`: at 320x568, 844x390 and 1920x1080.

The countries of `serve.mjs` are 3: points 12, 24 and 29 need a longer list in the test server.

## 10. Choices

For the Lead to confirm:

1. **Labels under the icons of the rail**, everywhere but in the default window. Speedtest has icons only. Chosen because what is in a tooltip must be written.
2. **Status line above the bar** (20 px, not on Overview), instead of a coloured point on an icon as in Speedtest: "Never colour alone" (README), and the protection is what this app is about.
3. **Overview on three rows** from 1100x700. The other option, the 2x2 grid with larger texts, leaves three cards half empty at 1080.
4. **Cards of Location as high as their content** in a tall window, with "Connect" under the cities. The other option, as at 1100x596, leaves it far below. The Country card gets shorter while searching.
5. **Provider tiles grow** (168, 200). The house rule said never: the new request says that the main elements grow.
6. **44 px for the whole of Small**, without looking at the pointer. Speedtest looks at it between 821 and 1099.
7. **Apps and Settings keep empty space below** at 1920x1080 when there is little to show: they are larger, not stretched. Centring starts at 1200 of height, as asked.
8. **Back button of the FygoOS mobile app.** Speedtest replaced its links by `location.replace`, so that the button leaves the app instead of going through the pages. Here each page adds a step (`href="#..."`, `ctx.go`). Recommended: the same as Speedtest, as its own commit, keeping Ctrl+click. It changes a behaviour, not a size, so it is not part of this spec.

To change with the implementation: `design/README.md` (House rules: the exceptions to "the page never scrolls", the header under 520 px, the tiles, the two sizes of logos), the comment of `.choices` in `app.css`, and a line in `CLAUDE.md` as in Speedtest. The mock-ups stay at 1100x596.
