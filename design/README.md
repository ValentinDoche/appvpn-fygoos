# App VPN 0.4.0 mockups

Static HTML mockups of every page of the App VPN window. They are not shipped in the package.

Texts: [`COPY.md`](COPY.md) wins. When a page here and `COPY.md` disagree, the page is wrong.

Decisions of the owner for 0.4.0: no Pause, ever. Admins only, no view-only mode. Not in 0.4.0: the list of events in Settings, and an automatic retry of a refused or unchecked token.

## Open them

Open `index.html` in a browser: no server and no build needed. The bar above each window picks the state and the theme. The choice is in the URL: `overview.html#state=blocked&theme=dark` (no `theme`: light).

## Files

- `COPY.md`: every text of the window, when it may be shown, and the errors.
- `base.css`: tokens, window, shared parts, Overview, Location, Apps. With `d2.css` it replaces `src/appvpn/ui/app.css`. Class names are kept where possible.
- `d2.css`: sign in, Settings, dialogs. Merge it into `app.css` when porting. No rule is in both files.
- `NOTES-d2.md`: developer notes for sign in, settings and dialogs.
- `canvas/`: the original design canvas of App VPN (1280x720 boards). It is the reference for the visual language. Its files need a `support.js` that is not here, so they don't render in a browser: read them as source.
- `mock.js`, `mock.css`: the frame and the state bar around the window, not shipped.

## Pages and states

- `signin.html`: `provider`, `provider-8`, `provider-6`, `not-admin`, `nord-empty`, `nord-error-empty`, `nord-checking`, `nord-rejected`, `nord-unreachable`, `pia-empty`, `pia-error-username`, `pia-checking`, `pia-rejected`, `surfshark-empty`, `surfshark-error-empty`, `surfshark-checking`, `surfshark-rejected`, `proton-empty`, `ipvanish-empty`, `wg-empty`, `wg-error-empty`, `wg-drag-over`, `wg-file-chosen`, `wg-invalid`, `wg-checking`, `express-empty`, `ghost-empty`, `ghost-files`, `ghost-missing`, `ovpn-empty`, `ovpn-error-empty`, `ovpn-error-password`
- `overview.html`: `connected`, `openvpn`, `connecting`, `connecting-exposed`, `reconnecting`, `blocked`, `exposed`, `no-app`, `not-responding`, `rules-failed`, `bad-token`, `key-no-answer`, `no-server`, `loading`, `leak-running`, `leak-passed`, `leak-found`, `leak-ipv6-open`, `leak-blocked`, `leak-inconclusive`, `port-active`, `port-taken`
- `location.html`: `default`, `loading`, `failed`, `searching`, `no-result`, `wireguard-file`, `proton-file`, `openvpn-file`, `no-port`
- `apps.html`: `default`, `down-blocked`, `down-exposed`, `empty`, `with-docker`, `choose-again`
- `settings.html`: `default`, `wireguard`, `proton`, `openvpn`, `update-token`, `update-token-rejected`, `login`, `update-password`, `update-password-rejected`, `key`, `update-key`, `update-key-rejected`, `kill-switch-off`, `copied`, `port-off`, `port-waiting`, `port-asking`, `port-active`, `port-used`, `port-taken`, `port-unavailable`, `port-failed`, `port-address-error`, `qbt-setting`, `qbt-set`, `qbt-set-only`, `qbt-no-answer`, `qbt-login`, `qbt-other`, `qbt-not-chosen`
- `dialogs.html`: `sign-out`, `sign-out-login`, `sign-out-key`, `sign-out-file`, `sign-out-brand`, `sign-out-openvpn`, `kill-switch-off`, `kill-switch-off-while-down`, `replace-file`

`not-admin` replaces the whole window, whatever the page.

## House rules

- The window is 1100x596, and these files draw that size. The other sizes, from a phone to a full screen, are in `RESPONSIVE.md`.
- From 1100 px the page never scrolls, only inner lists do. Two exceptions: Settings with port forwarding at 1100x596, which has more to say than the window can hold, and very long names. Under 1100 px the page scrolls, never sideways.
- Light and dark are both designed. Dark is the class `dark` on `<html>`.
- No inline style, no web font, no external file. Icons are inline SVG.
- Plain English: "choose", "can't", "Recommended server", "VPN" (not "tunnel"). Sentence case.
- Sizes follow the canvas, in the 1100x596 version already shipped in `app.css`: sidebar 72, header 64 (52 or more in one column; under 560 px what is beside the title goes under it), page title 20 (21 in `app.css`), buttons 38 (main action 44), inputs 40, chips 26, content padding 16/24/20.
- The canvas loads Inter from Google Fonts. The app loads nothing from outside: Inter is first in the font stack, then the system font.
- Never colour alone: each status has an icon and a word, a selected row has a tick.

## Design system

Everything comes from the tokens at the top of `base.css`. No colour, radius, gap or font size is written elsewhere, except fixed sizes of a component (height, icon).

| Token | Values |
| --- | --- |
| Radius `--r-s`, `--r-m`, `--r-l`, `--r-pill` | 8 (buttons, inputs, rows), 10 (notices, options, tiles of the sidebar), 12 (cards, banner, provider tiles), pill (chips, switches) |
| Gap `--g-s`, `--g-m`, `--g-l` | 8 inside a component, 12 between components, 16 between cards |
| Card padding `--pad-card` | 16 20, for every card, the sign-in form and the dialogs |
| Font `--f-xs` to `--f-2xl` | 12 labels, 13 help and chips, 14 text, 16 card titles and verdict, 20 page, banner and dialog titles, 24 place |
| Surfaces | `--plate` and `--on-plate` (under a provider logo or its letters), `--knob`, `--scrim`, `--shadow`, `--dialog-line` (`--control` in dark, or the dialog has no visible edge) |

- Icon strokes follow the size: 12 is 2.6, 16 and 18 are 2, 20 is 1.8, 22 is 2.2, 24 is 1.8, 26 is 2, 32 is 1.6. The warning triangle has one drawing: 12 in a chip, 16 in a field error or a row, 18 in a notice, 20 in a verdict, 22 in the banner.
- Provider logos have two sizes: 40 in a tile (52 and 64 in a large window, where the tiles grow), 32 beside a name (step 2 of the sign-in, Account card of Settings, file card of Location). They have the colours of their brands, on a white plate (`--plate`) in dark, and are hidden from screen readers. The CyberGhost logo is its own trademarked logo, redrawn from an image supplied by the owner, without any license claim; the others are from Simple Icons. Letters, when there is no logo, have the same sizes, on a neutral plate.
- Under the pointer, the edge of a button or an option becomes `--muted`. The two large zones of the sign-in, the provider tile and the file zone, take `--accent`.
- "Soon" is not a disabled control: `--muted` text and a `--line` edge, no opacity. Its logo is grey, and in dark its white plate is dimmed. A real disabled control keeps its colours, with an opacity.
- One icon per meaning: lock is "blocked", in the leak card too (and the not-an-admin page), triangle is "exposed" or a warning, question mark is "unknown", shield is App VPN and "Protected" in the banner, tick is "Protected" in a chip, a passed test or a selected row. A verdict about an old test, or no test, has no icon.
- The edge of a button, input, option or usable provider tile is `--control`. `--line` is only for the edges of cards and "Soon" tiles, and the lines between rows, which carry no information.
- The button of a banner is always the main style, "Reconnect" too. On the red banner it is white.
- A chosen switch that is disabled keeps an opacity of 0.7, so that "on" is still readable. Off is 0.55.

## Canvas vs mockups

Everything not listed here follows the canvas. Where the canvas and `app.css` have different sizes, `app.css` wins: it is the approved version for the real window.

| Page | Canvas | Mockups | Why |
| --- | --- | --- | --- |
| All | 3 sidebar links | 4, with Settings | New page in 0.4.0 |
| All | Status dot green or red | Also amber and grey | "Blocked" is on purpose, "exposed" is not |
| All | Chips on Apps without icon | Icon and word in every status chip | Never colour alone |
| Overview | 2x2 grid only | Status banner above the same 2x2 grid | Says first if the apps are protected |
| Overview | "Disconnect" | "Reconnect" | Sign out is now in Settings, with a confirmation. There is no Pause |
| Overview | "Port forwarding" row | "Port" row, only while there is a port, with "Copy" | With no port there is nothing to do here: Settings says why |
| Overview | App rows 36 | 34 | 4 apps fit under the banner. More apps scroll in the card |
| Overview | "Public IP" in Connection | "VPN IP address" | Not mistaken for the home address |
| Overview | Upload line solid | Dashed, in the chart and its legend | Never colour alone |
| Overview | DNS row shows an address | Says where the requests go | An address alone does not say if there is a leak |
| Location | "Countries", "Server", "Fastest server" | "Country", "City", "Recommended server" | Says what is chosen, and promises no speed |
| Location | "Pick a city, or let the app choose..." | "Your apps have no internet access while the VPN changes location." | The first option already says it. Both lines do not fit with 4 cities |
| Location | "16% busy" | Number of servers | The app has this number, not the load by city (same in the shipped app) |
| Location | No "Any country", no mark on the current city | Both added | Go back to automatic, see where you are |
| Location | Selected country: background only | Background and tick | The background alone is 1.14 against the card |
| Apps | "Public IP" column | "IP address" | It can also be "Home connection" |
| Apps | "Runs as" column | Removed | Technical user name, nothing to do with it here |
| Apps | Kill switch and IPv6 switches | Moved to Settings | They apply to all apps |
| Apps | Intro sentence | Removed | Already absent from the shipped app. The full list needs the space |
| Apps | No Docker group | Docker group, no switch | Docker apps are not supported yet |
| Sign in | 9 provider tiles, 3x3, with letters | 9 square tiles, 5 and 4, with a logo and no help, and one sentence under the title | Two rows fit in the window. The sentence says that a file works with any other provider |
| Sign in | Protocol selector | Removed | The provider decides: OpenVPN for ExpressVPN, CyberGhost and an OpenVPN file, WireGuard for the others |
| Sign in | "Connect" | "Sign in", "Use this file" | Says what the button does |
| Settings, Dialogs | Not in the canvas | Built with its card, label, button, switch and setting row | New in 0.4.0 |

The leak card holds a verdict and 4 rows, or a verdict and a sentence: both do not fit. `leak-blocked` is the only mix, with the sentence and 3 rows, without "Kill switch".

### Colours that differ from the canvas

Each one can be accepted or refused alone. Contrast needed: 4.5 for text, 3 for controls.

| Colour | Theme | Canvas | Mockups | Contrast before | After |
| --- | --- | --- | --- | --- | --- |
| Green (`--ok`), text on its soft background | Light | `#15803D` | `#166534` | 4.42 | 6.28 |
| Text on the accent, knob of a switch that is on (`--on-accent`) | Dark | `#FFFFFF` | `#111318` | 2.71 | 6.86 |
| Switch off, empty radio (`--control`, was `--off`), on card | Light | `#C9CED6` | `#7F8794` | 1.58 | 3.62 |
| Same | Dark | `#3A3F4A` | `#6F7787` | 1.60 | 3.75 |
| Border of inputs, search, file zone, default buttons, options and provider tiles (`--control`, was `--line`), on card | Light | `#E2E5EA` | `#7F8794` | 1.26 | 3.62 |
| Same | Dark | `#2C313B` | `#6F7787` | 1.29 | 3.75 |
| Neutral chip background (`--chip`, was `--bg`), muted text on it | Light | `#F4F5F7` | `#F0F2F5` | 5.56 | 5.41 |
| Same | Dark | `#111318` | `#232730` | 7.76 | 6.25 |

The neutral chip is a choice of look, not a contrast fix: the canvas value passes too. Amber (`--warn`), the solid red (`--alarm`) and the skeleton grey (`--track`) are new: the canvas has no such state.

## Status colours

| Tone | Status | Where |
| --- | --- | --- |
| Green | Protected | `connected`, `leak-running`, `leak-passed`, `leak-ipv6-open`, `leak-inconclusive` |
| Amber | Apps blocked | kill switch on: `connecting`, `reconnecting`, `blocked`, `bad-token`, `no-server`, `leak-blocked` |
| Solid red | Apps exposed | kill switch off: `connecting-exposed`, `exposed`. Any kill switch: `leak-found` |
| Neutral | No app uses the VPN, Status unknown, Loading | `no-app`, `not-responding`, `rules-failed`, `loading` |

The status word comes from the server and decides the dot, the banner title and the app chips. The order of the rules is in `COPY.md`, section 2. With the kill switch off, `bad-token`, `no-server` and `reconnecting` are red too.

## Choices

- **After a leak**, every chosen app that runs is "Exposed", not only the tested one, until a later test passes.
- **IPv6 open with both options off** is not a leak: the status stays "Protected", the verdict is "IPv6 is not blocked" in amber, with the button "Block IPv6".
- **The leak test belongs to the moment it ran.** When the VPN is down, an earlier pass is shown in grey ("No leak at the last test"), never in green. "Run test" and "Run again" are disabled while the VPN is not connected.
- **"Next try in..."** is in the banner, after the sentence and outside its live region: a screen reader must not read a countdown.
- **"Runs as" is gone** from Apps: it shows a technical user name that nobody can act on here.
- **The data is the same on every page**: 6 apps, 3 chosen (qBittorrent, Prowlarr, Sonarr), 2 of them running. `choose-again` has one more, not found.

- **Port forwarding never changes the status.** A port that is missing, refused or kept closed is said in its own card, in amber with an icon: the apps are as protected as before.
- **The Port row fills the Connection card**: at 1100x596 its 4 rows leave the usual 16 under them. Do not add a fifth one.
- **Settings with a provider that can forward ports**: Port forwarding goes under Account and Protection to the other column, for two columns of about the same height.

## Contrast

WCAG AA needs 4.5 for text and 3 for icons and the edges of controls. Ratios measured on the colours of `base.css`. Soft backgrounds are blended over the card, or over the page for the banner.

| Pair | Light | Dark |
| --- | --- | --- |
| Text on page | 16.31 | 15.43 |
| Text on card | 17.79 | 14.00 |
| Text on the green banner | 15.67 | 11.75 |
| Text on the amber banner | 15.92 | 11.72 |
| White on the solid red banner and the red dialog button | 6.47 | 6.47 |
| Muted text on page | 5.56 | 7.76 |
| Muted text on card | 6.07 | 7.04 |
| Muted text on grey chip | 5.41 | 6.25 |
| Name of a "Soon" tile, and "Soon", on page | 5.56 | 7.76 |
| Name of a pressed tile (`--sel`) | 15.57 | 11.17 |
| Edge of a tile under the pointer (`--accent`), on page | 4.74 | 6.86 |
| Letters of a provider without a logo | 6.74 | 7.56 |
| Muted text on selected row | 5.31 | 5.62 |
| Text on the accent (main button) | 5.17 | 6.86 |
| Link on card | 6.70 | 9.66 |
| Tick on selected row | 5.87 | 7.70 |
| "Current" chip | 5.83 | 7.43 |
| Green chip | 6.28 | 7.20 |
| Amber chip and notice | 6.08 | 7.14 |
| Red chip and notice | 5.66 | 4.97 |
| Green title on its banner | 6.28 | 8.12 |
| Amber title on its banner | 6.08 | 8.06 |
| Download line on card | 5.17 | 6.23 |
| Upload line on card | 4.16 | 8.11 |
| Focus ring on card | 5.17 | 6.23 |
| Focus ring on page | 4.74 | 6.86 |
| `--control` on card (edges, switch off, radio) | 3.62 | 3.75 |
| `--control` on page | 3.32 | 4.13 |
| Knob on a switch that is off | 3.62 | 4.50 |
| Edge of the red banner on page (`--alarm-line`) | 5.93 | 6.72 |

The lowest text contrast found in the browser, on every state of the 6 pages, is 5.17 in light and 4.97 in dark.

Under the threshold on purpose: `--line` on card (1.26 and 1.29) and on page (1.16 and 1.42, the edge of a "Soon" tile), only for decorative lines, and disabled controls, exempt from AA. A disabled switch that is on still has 3.03 and 3.74.

Logos keep the colours of their brands, exempt from AA, and the name is always beside. On white, in both themes: Proton VPN 1.66, Surfshark 2.27, OpenVPN 2.80, NordVPN 3.40, ExpressVPN 4.53, Private Internet Access 4.98, WireGuard 9.61, CyberGhost 1.51 for its disc and 8.60 for the ghost on it. On the dark card without a plate, WireGuard would have 1.75.

To check again: for each colour, `c = v / 255`, linear `c / 12.92` up to 0.03928, else `((c + 0.055) / 1.055) ^ 2.4`; luminance `0.2126 R + 0.7152 G + 0.0722 B`; ratio `(lighter + 0.05) / (darker + 0.05)`.
