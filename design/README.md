# App VPN 1.0.0 mockups

Static HTML mockups of every page of the App VPN window. They are not shipped in the package.

## Open them

Open `index.html` in a browser: no server and no build needed. The bar above each window picks the state and the theme. The choice is in the URL: `overview.html#state=blocked&theme=dark` (no `theme`: light).

## Files

- `base.css`: the proposed stylesheet, meant to replace `src/appvpn/ui/app.css`. Class names are kept where possible.
- `d2.css`: additions for sign in, settings and dialogs. Merge it into `base.css` when porting.
- `NOTES-d2.md`: developer notes for sign in, settings and dialogs.
- `canvas/`: the original design canvas of App VPN (1280x720 boards). It is the reference for the visual language. Its files need a `support.js` that is not here, so they don't render in a browser: read them as source.
- `mock.js`, `mock.css`: the frame and the state bar around the window, not shipped.

## Pages and states

- `signin.html`: `provider`, `provider-view-only`, `nord-empty`, `nord-error-empty`, `nord-checking`, `nord-rejected`, `nord-unreachable`, `wg-empty`, `wg-error-empty`, `wg-drag-over`, `wg-file-chosen`, `wg-invalid`, `wg-checking`
- `overview.html`: `connected`, `connecting`, `reconnecting`, `blocked`, `exposed`, `no-app`, `not-responding`, `bad-token`, `no-server`, `paused`, `loading`, `leak-running`, `leak-passed`, `leak-found`, `leak-blocked`, `leak-inconclusive`
- `location.html`: `default`, `loading`, `failed`, `searching`, `no-result`, `wireguard-file`
- `apps.html`: `default`, `down-blocked`, `down-exposed`, `empty`, `with-docker`, `view-only`
- `settings.html`: `default`, `wireguard`, `update-token`, `update-token-rejected`, `kill-switch-off`, `copied`, `view-only`
- `dialogs.html`: `sign-out`, `sign-out-file`, `kill-switch-off`, `kill-switch-off-while-down`, `replace-file`

## House rules

- The window is 1100x596. The page never scrolls, only inner lists do.
- Light and dark are both designed. Dark is the class `dark` on `<html>`.
- No inline style, no web font, no external file. Icons are inline SVG.
- Plain English: "choose", "can't", "Recommended server", "VPN" (not "tunnel"). Sentence case.
- Sizes follow the canvas, in the 1100x596 version already shipped in `app.css`: sidebar 72, header 64, page title 21, buttons 38 (main action 44), inputs 40, chips 26, content padding 16/24/20.
- The canvas loads Inter from Google Fonts. The app loads nothing from outside: Inter is first in the font stack, then the system font.
- Never colour alone: each status has an icon and a word.

## Canvas vs mockups

Everything not listed here follows the canvas. Where the canvas and `app.css` have different sizes, `app.css` wins: it is the approved version for the real window.

| Page | Canvas | Mockups | Why |
| --- | --- | --- | --- |
| All | 3 sidebar links | 4, with Settings | New page in 1.0.0 |
| All | Status dot green or red | Also amber and grey | "Blocked" is safe, "exposed" is not |
| All | Chips on Apps without icon | Icon and word in every status chip | Never colour alone |
| Overview | 2x2 grid only | Status banner above the same 2x2 grid | Says first if the apps are protected |
| Overview | "Disconnect" | "Pause" and "Reconnect" | Sign out is now in Settings, with a confirmation |
| Overview | "Port forwarding" row | Removed | Never available, nothing to do about it |
| Overview | App rows 36 | 34 | 4 apps fit under the banner. More apps scroll in the card |
| Overview | "Public IP" in Connection | "VPN IP address" | Not mistaken for the home address |
| Overview | Upload line solid | Dashed, in the chart and its legend | Never colour alone |
| Overview | DNS row shows an address | Says where the requests go | An address alone does not say if there is a leak |
| Location | "Countries", "Server", "Fastest server" | "Country", "City", "Recommended server" | Says what is chosen, and promises no speed |
| Location | "Pick a city, or let the app choose..." | "Your apps are blocked for a few seconds during the change." | The first option already says it. Both lines do not fit with 4 cities |
| Location | "16% busy" | Number of servers | The app has this number, not the load by city (same in the shipped app) |
| Location | No "Any country", no mark on the current city | Both added | Go back to automatic, see where you are |
| Apps | "Runs as" column | Removed | Technical user name, nothing to do with it here |
| Apps | Kill switch and IPv6 switches | Moved to Settings | They apply to all apps |
| Apps | Intro sentence | Removed | Already absent from the shipped app. The full list needs the space |
| Apps | No Docker group | Docker group, no switch | Docker apps are not supported yet |
| Sign in | 9 provider tiles, 3x3 | 2 cards in the tile style, with one line of help | Only NordVPN and WireGuard files work |
| Sign in | Protocol selector | Removed | Only WireGuard exists |
| Sign in | "Connect" | "Sign in", "Use this file" | Says what the button does |
| Settings, Dialogs | Not in the canvas | Built with its card, label, button, switch, setting row and badge | New in 1.0.0 |

The leak test keeps the 4 rows of the canvas. Two hints under them were removed to fit: the banner already says the same and has the button.

### Colours that differ from the canvas

Each one can be accepted or refused alone. Contrast needed: 4.5 for text, 3 for controls.

| Colour | Theme | Canvas | Mockups | Contrast before | After |
| --- | --- | --- | --- | --- | --- |
| Green (`--ok`), text on its soft background | Light | `#15803D` | `#166534` | 4.42 | 6.28 |
| Text on the accent, knob of a switch that is on (`--on-accent`) | Dark | `#FFFFFF` | `#111318` | 2.71 | 6.86 |
| Switch off, empty radio (`--control`, was `--off`), on card | Light | `#C9CED6` | `#7F8794` | 1.58 | 3.62 |
| Same | Dark | `#3A3F4A` | `#6F7787` | 1.60 | 3.75 |
| Border of inputs, search and file zone (`--control`, was `--line`), on card | Light | `#E2E5EA` | `#7F8794` | 1.26 | 3.62 |
| Same | Dark | `#2C313B` | `#6F7787` | 1.29 | 3.75 |
| Neutral chip background (`--chip`, was `--bg`), muted text on it | Light | `#F4F5F7` | `#F0F2F5` | 5.56 | 5.41 |
| Same | Dark | `#111318` | `#232730` | 7.76 | 6.25 |

The neutral chip is a choice of look, not a contrast fix: the canvas value passes too. Amber (`--warn`), the solid red (`--alarm`) and the skeleton grey (`--track`) are new: the canvas has no such state.

## Status colours

| Tone | Meaning | Where |
| --- | --- | --- |
| Green | Traffic goes through the VPN | connected |
| Amber | Safe, but the apps are offline | blocked, reconnecting, paused, token refused, no server |
| Solid red | Traffic is outside the VPN | exposed, leak found |
| Neutral | Nothing to protect, or status unknown | connecting, no app, not responding, loading |

If the kill switch is off, "token refused", "no server", "connecting" and "reconnecting" turn red and the chips say "Exposed". Pausing always blocks the apps, whatever the kill switch.

## Choices

- **"Runs as" is gone** from Apps: it shows a technical user name that nobody can act on here.
- **View only** (not an admin): every button and switch that changes something is disabled, on all pages. It is drawn on Apps and Settings.
- **The leak test belongs to the moment it ran.** When the VPN is down, an earlier pass is shown in grey ("No leak at the last test"), never in green.

## Contrast (WCAG AA: text 4.5, controls 3)

| Pair | Light | Dark |
| --- | --- | --- |
| Text on the accent (buttons) | 5.17 | 6.86 |
| Green on its soft background | 6.28 | 7.20 |
| Amber on its soft background | 6.08 | 7.12 |
| Red on its soft background | 5.66 | 4.95 |
| White on the solid red banner | 6.47 | 6.47 |
| Muted text on card | 6.07 | 7.04 |
| Muted text on page background | 5.56 | 7.76 |
| Muted text on grey chip | 5.41 | 6.25 |
| Muted text on selected row | 5.31 | 5.60 |
| Link on card | 6.70 | 9.66 |
| `--control` (input border, switch off, radio) on card | 3.62 | 3.75 |

The lowest text contrast found on all pages is 5.17 in light and 4.95 in dark.

Dark soft backgrounds are measured over the card colour. Disabled controls (opacity 0.55 or 0.6) are exempt from AA.
