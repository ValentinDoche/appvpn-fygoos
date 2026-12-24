# Texts of the App VPN window

The reference for every text of the window: the mockups, the files of `src/appvpn/ui/` and the sentences the Go code sends. When a mockup and this file disagree, this file wins.

Two decisions of the owner are applied here:

- **No Pause, ever.** The header keeps "Reconnect". To stop, the user stops the app in FygoOS or signs out in Settings.
- **Admins only.** There is no view-only mode. A user who is not an admin sees one message and nothing else (`access.denied`).

In the tables, "M" is a mockup, "S" is the shipped `app.js`, "Go" is the Go code. "New" means there was no text. A row without a replaced text is unchanged. `{n}` and the other names in braces are replaced by values.

## 1. Glossary

| Use | For | Do not use |
| --- | --- | --- |
| VPN | The connection that protects the apps | tunnel, WireGuard connection |
| App VPN | This app | the app (ambiguous with the user's apps) |
| app | An app installed on the NAS | package, service, user |
| chosen app | An app whose switch is on | selected app, picked app |
| choose | To make a choice | pick, select |
| kill switch | The option that blocks the apps when the VPN is down. "The kill switch" in a sentence, "Kill switch" as a label | killswitch, protection rules |
| home connection | The normal internet connection of the NAS | normal network, real connection |
| home IP address | The address of the home connection | real IP, public IP |
| VPN IP address | The address websites see when an app uses the VPN | public IP, IP |
| blocked | The app has no internet access, on purpose | offline, cut off, down |
| access token, then "token" | What a provider such as NordVPN gives to sign in | key, password, credentials |
| private key, then "key" | What Surfshark gives to sign in | token, password, secret |
| username, password | What a provider such as Private Internet Access asks for to sign in | login, user name, user ID, credentials |
| sign-in details | A token, a private key, or a username and password, whatever the provider | credentials |
| WireGuard file | The .conf file | configuration, config, conf |
| OpenVPN file | The .ovpn file | profile, configuration, config |
| Sign in, Sign out | To add or remove the account or the file | Log in, Connect, Disconnect |
| Reconnect | To connect again, now | Restart, Retry the VPN |
| Connect to {place} | To change location | Apply, Save |
| Replace file | To use another WireGuard or OpenVPN file | Replace, Change file |
| Update token | To use another token | Change token, Renew |
| Update key | To use another private key | Change key, Renew |
| Update password | To use another password, or another username | Change password (the one of the provider does not change) |
| Try again | To repeat something that failed | Retry |
| Run test, Run again | The leak test only | Test, Retest |
| Recommended server | The server used when no city, or no country, is chosen: the provider's own choice, or the one App VPN finds the fastest to answer when the provider recommends none | Fastest server, Best server |
| location | Country and city together | region, place |
| port forwarding | The feature: the VPN provider lets one port in, for a chosen app | port mapping (that is UPnP), open port |
| port | The number that the provider gives. "Port 47047" | forwarded port, external port, listening port |
| web interface | The page of qBittorrent in the browser | WebUI, admin page |
| NAS | The machine | server (that is the VPN server), box |
| report | The diagnostics text | log, dump |
| can't, don't, isn't | Always the short form | cannot, do not |

### Capitals

Sentence case everywhere: "Leak test", "Sign out", "Kill switch". Names are written as their owner writes them: App VPN, NordVPN, Proton VPN (two words), Surfshark, Private Internet Access, ExpressVPN, CyberGhost, IPVanish, Nord Account, WireGuard, OpenVPN, FygoOS, App Center, Docker, IPv6, DNS. The small capitals of card titles are made by the CSS: write "Leak test", not "LEAK TEST".

### Punctuation

| Element | Final period |
| --- | --- |
| Button, link, label, chip, switch, table header, dot | No |
| Page, card, banner and verdict title | No |
| Dialog title | No, a question mark |
| Banner sentence, help, error, notice, dialog text | Yes, even for one sentence |
| Event in the list (appendix) | No |
| Something in progress | "…" (one character), never followed by a period |

No exclamation mark, no "please", no "sorry", no "oops". Never a dash as punctuation: use a period, a comma or a colon. A missing value is a hyphen, with "Not available" for screen readers.

### Numbers, durations, names

- Digits always: "2 apps", never "two apps". One is singular: "1 app", "1 city", "1 server", "1 country found".
- Verbs follow: "1 app has no internet access", "2 apps have no internet access".
- Durations: "12 s", "4 min", "2 min 10 s", "3 h 12 min". Under 10 s ago: "just now". Else "{duration} ago".
- Speeds and sizes: "11.8 MB/s", "84 GB". At most one decimal.
- Dates in the event list (appendix): "Today, 14:02", "Yesterday, 22:40", then "21 Dec, 09:15". In the language and time zone of the browser, 24 h in English.
- Location: country, then city: "France, Paris". Country alone when no city is chosen.
- Country: its English name as the provider gives it. Never the code alone.
- Server: its full name, "fr842.nordvpn.com". Only on the Server row, never in a banner or an event.
- A WireGuard or OpenVPN file: its file name. Never its server address in a banner or an event.
- App: its title from the App Center. More than 3: "qBittorrent, Prowlarr, Sonarr and 2 more".

## 2. Status vocabulary

The server decides the status (`protection` in `GET /api/state`). It gives the dot, the banner title and the chips, so they can't disagree. The banner title is the status itself. The reason comes in the sentence under it.

| `protection` | Dot and banner title | Icon | Tone | App chip |
| --- | --- | --- | --- | --- |
| `protected` | Protected | shield in the banner, tick in chips | green | Protected |
| `blocked` | Apps blocked | lock | amber | Blocked |
| `connecting` | Apps blocked | spinner in the banner, lock in chips. With the kill switch off the word is `exposed`: triangle, no spinner | amber | Blocked |
| `exposed` | Apps exposed | warning triangle | solid red banner, soft red chip | Exposed |
| `none` | No app uses the VPN | list | neutral | Not using VPN |
| `unknown` | Status unknown | question mark | neutral | Unknown |

The window decides two cases alone, before reading `protection`: no state received yet is "Loading" (spinner, neutral), and 3 requests in a row failed is "Status unknown".

What the server applies:

- Connecting with the kill switch on is "Apps blocked", amber. With the kill switch off it is "Apps exposed", red.
- A leak found gives "Apps exposed", and "Exposed" on every chosen app that runs, even while connected. It lasts until a test passes or the VPN connects again.
- Open IPv6 with both options off (kill switch and Block IPv6) is not a leak: the test is inconclusive and the status stays "Protected".
- Rules that failed give "Status unknown", and "Unknown" on every chosen app that runs.
- Apps are chosen, but the rules cover none of them (not found, or now run by Docker): "Status unknown" too, with `banner.unknown`.

### App chips

First match wins. `protection` is the one of the app.

| Chip | Icon | Tone | When |
| --- | --- | --- | --- |
| Docker app, not supported yet | none, plain text | neutral | `unsupported` |
| Choose again | warning triangle | amber | `recovered` and not `selected` |
| Not found | dash | neutral | `missing` |
| Stopped | square | neutral | `stopped`, or `off` and not `running` |
| Not using VPN | dash | neutral | `off` |
| Protected, Blocked, Exposed, Unknown | see above | see above | the same word in `protection` |

Icons alone never carry the meaning: the word is always there.

### Leak card

| Verdict | Icon | Tone | Under the verdict |
| --- | --- | --- | --- |
| No leak found | tick | green | 4 rows: IP address, DNS, IPv6, Kill switch |
| IP address leak found, DNS leak found, IPv6 leak found, Leak found | warning triangle | red | 4 rows |
| Blocked | lock | amber | sentence, then 3 rows: IP address, DNS, IPv6 |
| IPv6 is not blocked | warning triangle | amber | sentence and button |
| Test not conclusive | question mark | neutral | sentence |
| No leak at the last test, Leak at the last test, Last test not conclusive | none | neutral | sentence |
| Not tested yet, Last result no longer applies, No app to test, The test could not run | none | neutral | sentence |
| Testing… | spinner | neutral | sentence |

The rule: the card shows 4 rows or a sentence, never both, because it can't hold both. A verdict that the rows explain shows the rows. A verdict that needs a reason or an action shows the sentence. "Blocked" is the only mix: its sentence already tells what the kill switch does, so that row is dropped.

## 3. Texts by page

### 3.1 Every page

| Key | Final text | Where | Replaces |
| --- | --- | --- | --- |
| nav.overview | Overview | sidebar, page title | |
| nav.location | Location | sidebar, page title | |
| nav.apps | Apps | sidebar, page title | |
| nav.settings | Settings | sidebar, page title | New in S |
| nav.name | App VPN | sidebar name, window title | |
| dot.* | the 6 titles of section 2 | sidebar dot | S: "Connected", "Connecting", "Not connected" |
| value.none | - (hyphen), "Not available" for screen readers | any empty value | S: a long dash |
| action.reconnect | Reconnect | Overview header or banner, Apps banner | |
| action.retry | Try again | any failed load | |
| action.killon | Turn on the kill switch | Overview and Apps banner | M: "Turn on kill switch" |
| access.denied | Open App VPN from the FygoOS desktop, as an admin. | not-admin: full page, instead of the app | S: "... to sign in.", "... to make changes." |
| load.failed.title | App VPN is not responding | full page, no state yet (not drawn): the title of the page | S: the title and the sentence in one |
| load.failed | Check that it is running in the App Center, then try again. | under the title, button "Try again" | New |
| lost.selection | Your choice of apps was lost. Choose your apps again. Until then, the ones that used the VPN keep the same protection. | choose-again: notice on every page, link "Choose apps" except on Apps | S: "Your app selection was lost. Select your apps again in Apps: until then, the ones that used the VPN stay protected." |

### 3.2 Sign in

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| signin.step1 | Step 1 of 2: provider | provider | |
| signin.step2 | Step 2 of 2: sign in | nord-*, pia-*, surfshark-* | |
| signin.step2file | Step 2 of 2: file | wg-*, proton-*, ipvanish-*, ovpn-*, express-*, ghost-* | M: "Step 2 of 2: sign in" (nobody signs in to a file) |
| signin.title | Choose your VPN provider | provider | |
| signin.other | Another provider? Use its WireGuard or OpenVPN file. | provider, under the title. Only when both tiles of a file are there and usable | New |
| signin.proton | Proton VPN | tile, form title | "ProtonVPN": the name of the brand has two words |
| signin.surfshark | Surfshark | tile, form title | |
| signin.nord | NordVPN | tile, form title | |
| signin.pia | Private Internet Access | tile, form title. In full, never "PIA" nor cut: it wraps between words, on two lines, three if the font is wide | |
| signin.express | ExpressVPN | tile, form title | New |
| signin.ghost | CyberGhost | tile, form title | New |
| signin.ipvanish | IPVanish | tile, form title | New |
| signin.wg | WireGuard file | tile, form title | |
| signin.ovpn | OpenVPN file | tile, form title | New |
| signin.soon | Soon | "Soon" tile, under the name. No provider of this version has one: kept for a server that sends one. Hidden from screen readers, which get `signin.soon.sr` | S: "Coming soon" |
| signin.soon.sr | {name}, not available yet | "Soon" tile, for screen readers: "ExpressVPN, not available yet" | New |
| signin.back | Back to providers | back button, for screen readers | |
| token.label | Access token | nord-* | |
| token.help | Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token. | nord-*, Settings | S: the same path without "Where to find it:" |
| token.submit | Sign in | nord-*, pia-*, surfshark-* | S: "Connect" |
| token.empty | Paste your access token. | nord-error-empty, Settings | |
| key.label | Private key | surfshark-* | New |
| key.help | Where to create it: your Surfshark account › VPN › Manual setup › Desktop or mobile › WireGuard › I don't have a key pair. Surfshark shows it only once. Paste the private key, not the public one. | surfshark-*, Settings. A provider without this sentence has none | New |
| key.empty | Paste your private key. | surfshark-error-empty, Settings | New |
| key.refused | see 4, `invalid_key` | surfshark-rejected, Settings | New |
| login.username | Username | pia-*, Settings | New |
| login.username.help | It looks like p1234567, not your email address. Where to find it: the welcome email from Private Internet Access. | pia-*. A provider without this sentence has none | New |
| login.username.empty | Enter your username. | pia-error-username, a file of ExpressVPN or CyberGhost, Settings. Also when both are empty | New |
| login.password | Password | pia-*, Settings | New |
| login.password.help | App VPN saves it on your NAS, to connect again by itself. It also opens your {provider} account. | pia-* | New |
| login.usernameopt | Username (optional) | ovpn-* | New |
| login.passwordopt | Password (optional) | ovpn-* | New |
| login.username.help.ovpn | Only if your VPN provider gave you a username and password for this file. | ovpn-* | New |
| login.username.help.express | Not the ones of your ExpressVPN account. They are on the same page as the file. | express-* | New |
| login.username.help.ghost | Enter the username and password that CyberGhost gives for this file. | ghost-*. No path until someone has read the page of CyberGhost about it | New |
| login.password.help.file | App VPN saves it on your NAS, to connect again by itself. | ovpn-*, express-*, ghost-*: with a file, it is not the password of the account | New |
| login.password.empty | Enter your password. | under the password, Settings | New |
| signin.checking | Checking… | nord-checking, pia-checking, surfshark-checking, wg-checking, Settings | S: "Connecting…" |
| token.refused | see 4, `bad_credentials` | nord-rejected | |
| login.refused | see 4, `bad_credentials` | pia-rejected, under the password. Both fields are marked: the provider does not say which one is wrong | New |
| token.unreachable | see 4, `provider_down` | nord-unreachable | |
| token.trynow | Try again | nord-unreachable, submit button. Nothing is retried by itself | M: "Trying again in a minute." |
| file.drop | Drop a .conf file here | wg-empty, wg-error-empty | S: "Choose a .conf file" |
| file.dropovpn | Drop a .ovpn file here | ovpn-empty, express-empty, ghost-empty | New |
| file.choosemany | Choose files | same: several files can be chosen or dropped at once | New |
| file.dropmore | Drop more files here | ghost-files, once a file is chosen | New |
| file.add | Add files | same, button | New |
| file.chosen | Files chosen | same, while checking, and the name of the list for screen readers | New |
| file.remove | Remove | beside each file of the list, "Remove {file name}" for screen readers | New |
| file.count | {n} file chosen, {n} files chosen | every file zone, for screen readers only: said when a file is added or removed. "1 file chosen" | New |
| file.none | No file chosen | same, once the last one is removed | New |
| file.overmany | Drop the files to add them | a file above the zone of ovpn-*, express-*, ghost-* | New |
| file.choose | Choose file | wg-empty, wg-error-empty | |
| file.over | Drop the file to add it | wg-drag-over | |
| file.replace | Replace file | wg-file-chosen, wg-invalid | M: "Replace" |
| file.help | Your VPN provider gives you this file. It stays on your NAS. | wg-*, and a provider without its own sentence | |
| file.help.proton | Where to create it: account.protonvpn.com › Downloads › WireGuard configuration. It stays on your NAS. | proton-* | New |
| file.help.ipvanish | IPVanish gives you this file. It stays on your NAS. | ipvanish-*. No path until someone has read the page of IPVanish about it | New |
| file.help.express | Where to find it: the setup page of ExpressVPN › Advanced setup › Manual configuration. Each file is for one location. It stays on your NAS. | express-* | New |
| file.help.ghost | CyberGhost gives you this file. If the download is a ZIP file, extract it first, then add all its files together. They stay on your NAS. | ghost-*. No path until someone has read the page of CyberGhost about it | New |
| file.help.ovpn | Your VPN provider gives you this file. If other files came with it, add them all together. They stay on your NAS. | ovpn-* | New |
| file.submit | Use this file | wg-*, ovpn-*, express-*, ghost-* | S: "Connect" |
| file.empty | Choose a WireGuard file. | wg-error-empty | |
| file.emptyovpn | Choose an OpenVPN file. | ovpn-*, express-*, ghost-*, no file | New |
| file.several | You dropped several files. Drop only one. | several files dropped at once: nothing is read, a file already chosen is removed | New |
| file.zip | This is a ZIP file. Extract it, then choose the files inside. | every file zone, and replace-file. Known by its name or its first bytes. It is not added, the other files are | New |
| file.missingovpn | Choose the .ovpn file too. | other files are chosen, without a .ovpn file | New |
| file.unexpected | {file name} can't be used here. Choose a .ovpn file, and its .crt, .cer, .pem or .key files if it has some. | ovpn-*, express-*, ghost-*, and replace-file: a .conf file, or another kind of file while no .ovpn file is chosen. It is not added | New |
| file.manyovpn | Choose only one .ovpn file. | two .ovpn files are in the list | New |
| file.manyothers | Choose 4 files at most with the .ovpn file. | ovpn-*, express-*, ghost-* | New |
| file.otherlarge | {file name} is too large. A certificate or key file has 64 KB at most. | same | New |
| file.unreadable | {file name} could not be read. Choose it again. | same, several files are chosen. For one: see 4 | New |
| file.invalid | see 4, the files | wg-invalid, ghost-missing: under the file. What is typed below stays | |
| file.login | see 4, `login_needed` and `bad_credentials` | under the password, both fields are marked | New |

A tile has a logo and a name, and nothing else, except "Soon" on a provider that can't be used yet. Order: Proton VPN, Surfshark, NordVPN, Private Internet Access, ExpressVPN, CyberGhost, IPVanish, WireGuard file, OpenVPN file. The server gives it, and only the ones it can use: the window shows what it gets. Rows at the normal size: six are 3 and 3, eight are 4 and 4, nine are 5 and 4.

Proton VPN and IPVanish use the form of the WireGuard file, with their name, their logo (the letters "IP" for IPVanish, which has none) and their help. The other file.* texts are the same.

ExpressVPN, CyberGhost and "OpenVPN file" use one form: the file, then a username and a password. Both are needed for the two brands. For "OpenVPN file" they are optional, but one without the other is an error (`login.username.empty`, `login.password.empty`). A missing file is said first. App VPN only reads the file then: a wrong username or password shows later, in the banner.

Their zone takes several files: one .ovpn file, and at most 4 certificate or key files that it names. The list has only their names. A file with the name of one in the list takes its place. When the server says that a file is missing, its sentence is under the zone and the list stays, so that the missing one can be added. No archive is read: a ZIP file gets its own sentence. Beside a .ovpn file, a file of any other kind than .conf is accepted: the .ovpn file may give any name to its certificates and keys.

Removed: `signin.nord.help` ("Sign in with an access token from your Nord Account.") and `signin.wg.help` ("Works with any provider that gives you a WireGuard .conf file."), the sentences under the names of the tiles, "Paste your access token" as a placeholder, the state `provider-view-only`.

### 3.3 Overview: header and banner

In 3.3 to 3.9, "WireGuard file" in a text or a state is "OpenVPN file" with an OpenVPN file (`account.sign` is `file_login`), "an OpenVPN file" after an article. The rows that differ more are written.

In 3.3 to 3.9, {provider} is the name of the provider in use, as the server gives it (`providerName`). The window never writes one itself. The sentences about a token are for a provider that asks for one, those about a username and a password for a login, those about a private key for a key: `account.sign` says which. "WireGuard file" as a state is any provider that gives a file, unless the row says otherwise. For a kind that the window does not know, it shows the name and "Sign out", nothing to update.

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| header.provider | {provider} · {protocol} | all but loading, the file of a brand too. {protocol} is `status.protocol`: WireGuard or OpenVPN, WireGuard when the server does not send it | "{provider} · WireGuard" |
| header.providerfile | WireGuard file, OpenVPN file | with the provider of that name | S: "WireGuard file · WireGuard" |
| header.reconnect | Reconnect | all, unless the banner has the button | S: "Disconnect" in the header |
| banner.ok | **Protected** {n} apps use the VPN in {place}. | connected, leak-* | |
| banner.okfile | **Protected** {n} apps use the VPN. | connected, WireGuard file | New |
| banner.okidle | **Protected** None of your chosen apps is running. | connected, no chosen app running | New |
| banner.idleblocked | Your chosen apps will have no internet access if they start now. | blocked or connecting, no chosen app running: replaces "{n} apps have no internet access ...", after the same first sentence ("The VPN is down.", "Connecting to {place}.") | New |
| banner.idleexposed | Your chosen apps will use your home connection if they start now. | exposed without a leak, no chosen app running: replaces "{n} apps use ..." and "{n} apps may use ...", after the same first sentence | New |
| banner.connecting | **Apps blocked** Connecting to {place}. {n} apps have no internet access until the VPN is connected. | connecting | M: "Connecting to France, Paris… 2 apps are blocked until the VPN is ready." |
| banner.connectingany | **Apps blocked** Connecting. {n} apps have no internet access until the VPN is connected. | connecting, place unknown | New |
| banner.connectingfile | **Apps blocked** Connecting with your WireGuard file. {n} apps have no internet access until the VPN is connected. | connecting, WireGuard file | New |
| banner.reconnecting | **Apps blocked** Reconnecting. {n} apps have no internet access until the VPN is connected. | reconnecting | M: "Reconnecting… Apps are blocked meanwhile." |
| banner.down | **Apps blocked** The VPN is down. {n} apps have no internet access until it is back. | blocked, leak-blocked | M: "VPN is down, apps are blocked", "2 apps are offline until the VPN is back. Nothing leaks." |
| banner.exposed | **Apps exposed** The VPN is down and the kill switch is off. {n} apps use your home connection. | exposed | M: "Not protected" |
| banner.exposedconnecting | **Apps exposed** The VPN is connecting and the kill switch is off. {n} apps may use your home connection. | connecting-exposed, reconnecting with the kill switch off | New |
| banner.token | **Apps blocked** {provider} refused your token. Update it to connect again. | bad-token | M: "NordVPN no longer accepts your token", "2 apps are blocked until you add a new one." |
| banner.login | **Apps blocked** see 4, `bad_credentials` | the same, for a login, refused or missing | New |
| banner.key | **Apps blocked** see 4, `no_handshake` with a private key, `bad_credentials` with a missing one | key-no-answer | New |
| banner.server | **Apps blocked** No server is available in {place}. Choose another location. | no-server. {place} is added by the window, see 4 | M: "No server available in France, Paris", "Choose another city or country." |
| banner.exposedreason | **Apps exposed** {reason} {n} apps use your home connection. | bad-token, no-server, any error, kill switch off | New |
| banner.none | **No app uses the VPN** Choose the apps that should use it. | no-app | M: "No app uses the VPN yet", "The VPN is connected. Choose the apps that should use it." |
| banner.stale | **Status unknown** App VPN is not responding. The information below is from {duration} ago. | not-responding | M: "The status below may be out of date. Last update 2 min ago." |
| banner.rules | **Status unknown** see 4, `rules_failed` | rules-failed | S: "The protection rules could not be applied. Apps may not be protected. App VPN keeps trying." |
| banner.unknown | **Status unknown** App VPN can't protect your chosen apps now. Check that they are still installed. | `unknown` without `rulesFailed`, button "Choose apps" on Overview, no button on Apps | New |
| banner.leakip | **Apps exposed** The leak test found that {app} shows your home IP address. | leak found | New |
| banner.leakdns | **Apps exposed** The leak test found that the DNS requests of {app} use your home connection. | leak-found | New |
| banner.leakipv6 | **Apps exposed** The leak test found that {app} can use IPv6 outside the VPN. | leak found although IPv6 is blocked | M: "Leak found", "qBittorrent can reach the internet over IPv6, outside the VPN." |
| banner.leakany | **Apps exposed** The last leak test found a leak. Run the test again. | `exposed` and connected, without `leak` | New |
| banner.leakdown | **Apps exposed** The last leak test found a leak. You can test again when the VPN is back. | `exposed`, VPN not connected, kill switch on, without `leak`: "Run again" is disabled | New |
| banner.loading | **Loading** | loading | M: "Checking the VPN…" |
| banner.retry | Next try in {duration}. | after the sentence, when `retryAt` is known | S: "Next try in 30 s" |
| banner.retrynow | Trying again… | when the time is reached | |
| banner.choose | Choose apps | no-app button | |
| banner.token.action | Update token | bad-token button, Settings | |
| banner.login.action | Update password | the same button, for a login | New |
| banner.key.action | Update key | the same button, for a private key. "Reconnect" is then in the header | New |
| banner.server.action | Change location | no-server button, Connection card | |

`banner.down` and `banner.exposed` are for `no_handshake` without a WireGuard file nor a private key. Every other error of section 4 that has no row here uses the title of the status, then its sentence. Removed: the state `paused` ("Pause", "Resume", "VPN paused", "You paused the VPN...").

### 3.4 Overview: cards

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| conn.title | Connection | all | |
| conn.change | Change location | not a file | |
| conn.replace | Replace file | WireGuard file | S: "Reconnect" (now in the header) |
| conn.place | {place} | not a file | S: "Connecting…", "Not connected" |
| conn.placefile | {file name}, or {provider} when it is not known ("Proton VPN", "WireGuard file") | WireGuard file, connected or not | New |
| conn.placeany | Recommended server | no location chosen, not connected | New |
| conn.ip | VPN IP address | all | S: "IP" |
| conn.server | Server | not a file | |
| conn.serverfile | Server address | WireGuard file. The value is the address in the file, only while connected | S: "Server" |
| conn.trying | Trying {server}, attempt {n} | connecting, not a file | S: "Looking for a server, attempt 2" |
| conn.looking | Looking for a server, attempt {n} | connecting, not a file, no server yet | |
| conn.tryingfile | Connecting, attempt {n} | connecting, WireGuard file | S: "Trying" and the address |
| conn.waiting | Waiting for {server} | the connection was repaired, not a file | |
| conn.waitingfile | Waiting for the VPN server | the connection was repaired, WireGuard file | S: "Waiting for" and the address |
| conn.since | Connected for | all | |
| speed.title | Speed | all | |
| speed.down | Download | all | |
| speed.up | Upload | all | |
| speed.sum | Last 10 minutes. This connection: {size} down, {size} up. | connected | M, S: "this session" |
| speed.none | The speed appears here when the VPN is connected. | not connected | M: "Speed appears here when the VPN is connected." |
| speed.zero | No traffic yet. | connected, nothing sent | |
| speed.chart | Speed over the last 10 minutes | chart, for screen readers | |
| speed.chartdown | No traffic: the VPN is not connected | chart, for screen readers | M: "No traffic: the VPN is down" |
| speed.chartzero | No traffic yet | chart, for screen readers | |
| apps.title | Apps | all | |
| apps.manage | Manage apps | all | |
| apps.none | see 3.7, `apps.empty` | no app listed | S: "No app can use the VPN yet." |
| conn.port | Port | only while `portForward.state` is `active`, last row | S: "Port forwarding", "Not available with NordVPN", removed in 0.4.0 |
| conn.port.value | {port}, button "Copy" ("Copy port" for screen readers) | port active | New |
| conn.port.taken | {port}, kept closed | port active and `taken`, no button | New |
| port.copied, port.copied.sr | Copied, Port copied | on the button for 3 s, for screen readers. Settings too | New |
| port.copyfail, port.copyfail.sr | Can't copy, Can't copy here. Enter the port by hand. | same, copy failed | New |

### 3.5 Overview: leak test

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| leak.title | Leak test | all | |
| leak.run | Run test | never run | S: "Run again" |
| leak.again | Run again | a result is shown | M: "Try again" in leak-inconclusive |
| leak.running | Testing… | button and verdict | |
| leak.runningapp | Testing with {app}. This takes up to 40 s. | leak-running, when the app is known | M: "Testing with qBittorrent", "Testing… up to 40 s" |
| leak.runningany | This takes up to 40 s. | leak-running, app not known | New |
| leak.tested | Tested with {app}, {duration} ago | a result is shown | S: "12 min ago" |
| leak.never | Not tested yet | never run | S: "Not tested" |
| leak.never.help | Checks what websites see when an app uses the VPN: its IP address, DNS and IPv6. Takes up to 40 s. | never run | |
| leak.noapp | No app to test | no-app | S: "No app uses the VPN" |
| leak.noapp.help | Choose at least one app first. The test runs as one of your apps. | no-app | |
| leak.wait | You can test when the VPN is connected. | connecting, never tested, button disabled | M: "The VPN was connected then. Test again once it is back." |
| leak.waitdown | The VPN is down. You can test when it is connected again. | VPN down, never tested, title "Not tested yet", button disabled | New |
| leak.old | No leak at the last test | VPN not connected, last verdict `no_leak` | |
| leak.oldbad | Leak at the last test | same, `leak` | New |
| leak.oldunsure | Last test not conclusive | same, `inconclusive` | New |
| leak.old.help | The VPN was connected then. You can test again when it is back. | with the 3 titles above and `leak.tested` ("Tested with {app}, {duration} ago"), button disabled | M: "... Test again once it is back." beside an active "Run again" |
| leak.dropped | Last result no longer applies | rules-failed, connected, tested before, no leak shown | New |
| leak.dropped.help | App VPN will test again when the protection is back. | with the title above | New |
| leak.ok | No leak found | leak-passed | |
| leak.blocked | Blocked | leak-blocked | M: "No internet, nothing leaks", then "No leak found" |
| leak.blocked.help | {app} has no internet access while the VPN is down. | leak-blocked | New |
| leak.badip | IP address leak found | home IP seen | S: "Leak found" |
| leak.badipdns | IP address and DNS leak found | both | M: "IP and DNS leak found" |
| leak.baddns | DNS leak found | DNS only | |
| leak.badipv6 | IPv6 leak found | IPv6 only, although blocked | |
| leak.many | Leak found | any other mix | |
| leak.ipv6open | IPv6 is not blocked | leak-ipv6-open | S: "Not conclusive" |
| leak.ipv6open.help | {app} can use your home IPv6 address, outside the VPN. | same | Go: "IPv6 is open: this app can use your home IPv6 address." |
| leak.ipv6open.action | Block IPv6 | same, button. Turns the option on with `POST /api/options` | |
| leak.unsure | Test not conclusive | leak-inconclusive | M: "Could not check. Try again."; S: "Not conclusive" |
| leak.unsure.help | No leak was seen, but App VPN could not confirm every result. Run the test again. | same | M: "The test did not get an answer, so this is not a pass. It may be a short network problem." |
| leak.unsure.file | No leak was seen, but App VPN could not confirm every result. This can happen each time with a WireGuard file that uses a public DNS server. | same, WireGuard file | New |
| leak.error | The test could not run | error | |
| leak.error.help | Try again. If it happens again, download the diagnostics in Settings. | error | New |
| leak.row.ip | IP address | rows | M: "Public IP"; S: "IP" |
| leak.row.ip.vpn | {ip}, {country} | | |
| leak.row.ip.home | {ip}, your home IP address | | M: "your home IP" |
| leak.row.ip.none | None | | |
| leak.row.dns | DNS | rows | |
| leak.row.dns.vpn | Goes through the VPN | | S: the address of the resolver |
| leak.row.dns.home | Goes outside the VPN | | S: "Home connection" |
| leak.row.dns.unknown | Not confirmed | | S: "Resolver not identified" |
| leak.row.dns.none | No answer | | M: "Not working"; S: "Blocked" |
| leak.row.ipv6 | IPv6 | rows | |
| leak.row.ipv6.blocked | Blocked | | |
| leak.row.ipv6.open | Not blocked | | M: "Not protected"; S: "Open" |
| leak.row.ipv6.none | Not available | | S: "Blocked" |
| leak.row.kill | Kill switch | rows | |
| leak.row.kill.value | On, Off | | |

### 3.6 Location

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| loc.current | Connected to {place} | header, connected | |
| loc.country | Country | default | S: "Countries" |
| loc.search | Search countries | default | |
| loc.any | Any country | default | New in S |
| loc.recommended | Recommended server | default | S: "Fastest server", "Recommended" |
| loc.cities | {n} cities | default. For one city, its name. Nothing if its servers are not counted: the country may have others outside it | |
| loc.virtual | {country} (virtual), {city} (virtual) | a location whose servers are in another country, with addresses of this one. The server writes it in the name, everywhere the place is shown | New |
| loc.found | {n} countries found | searching, for screen readers | |
| loc.nofound | No country found | no-result | |
| loc.nofound.help | Check the spelling, or clear the search to see all countries. | no-result | |
| loc.clear | Clear search | no-result | |
| loc.city | City | default | S: "Server" |
| loc.anycity | Any city | default | |
| loc.servers | {n} servers | default. Nothing when the provider does not count them (0) | |
| loc.now | Current | default | |
| loc.nochoice | Choose a country to see its cities. | "Any country" chosen (not drawn): title "City", this sentence instead of the list, then `loc.warn.*` and `loc.connectany` | S: "Pick a country." |
| loc.warn.on | Your apps have no internet access while the VPN changes location. | default, kill switch on | M: "Your apps are blocked for a few seconds during the change."; S: "Pick a city, or let the app choose the least busy server." |
| loc.warn.off | Your apps may use your home connection while the VPN changes location. | default, kill switch off | M note: "... for a few seconds during the change." |
| loc.noport | No port forwarding | port forwarding on: on the row of a country that has none, instead of its cities. On the row of a city, when only some of the country have none | New |
| loc.noport.help | Port forwarding is not available at this location. | same, once this country or city is chosen, above `loc.warn.*`. "Connect" stays enabled | New |
| loc.connect | Connect to {place} | default | |
| loc.connectany | Connect to the recommended server | "Any country" chosen | S: "Connect to the fastest server" |
| loc.loading | Loading countries… | loading | S: "Loading the countries…" |
| loc.failed | Can't load the countries | failed | |
| loc.failed.help | {provider} did not send the list. Your current connection is not affected. | failed, connected | Go: "Cannot load the locations from the provider." |
| loc.failed.help2 | {provider} did not send the list. Check the internet connection of your NAS, or try again later. | failed, not connected | New |
| loc.file.name | {file name}, with {provider} under it ("WireGuard file", "Proton VPN"). {provider} alone when the name is not known | wireguard-file | |
| loc.file.server | Server address | wireguard-file | |
| loc.file.server.value | {address} | wireguard-file | M: "203.0.113.80, port 51820" (the API does not send the port) |
| loc.file.ip | VPN IP address | wireguard-file | |
| loc.file.help | Your WireGuard file sets the location. To change it, replace the file. | wireguard-file | M: "Your file sets the location. To use another one, replace the file."; S: "... Disconnect and choose another file to change it." |
| loc.file.helpbrand | Your WireGuard file sets the location. To change it, create a file for another location at {provider}, then replace this one. | wireguard-file, of Proton VPN or IPVanish: instead of loc.file.help | New |
| loc.file.helpovpnbrand | Your OpenVPN file sets the location. To change it, get a file for another location from {provider}, then replace this one. | file of ExpressVPN or CyberGhost: instead of loc.file.help | New |
| loc.file.replace | Replace file | wireguard-file | |

### 3.7 Apps

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| apps.count | {n} of {total} apps chosen | header | M, S: "3 of 6 apps use the VPN" (false while the VPN is down) |
| apps.col | App, Status, IP address, Use VPN | table header | M, S: "Public IP"; S: "Runs as" removed |
| apps.ip.vpn | {ip} | Protected | |
| apps.ip.home | Home connection | Exposed | M: "198.51.100.7 (home)" |
| apps.switch | {app} uses the VPN | switch, for screen readers | |
| apps.banner.* | the banner of Overview, same words, `banner.idleblocked` and `banner.idleexposed` included | down-blocked, down-exposed | M: "VPN is down. 2 apps are blocked until it is back.", "Not protected. 2 apps are using your home connection." |
| apps.docker | Docker apps | with-docker | |
| apps.docker.chip | Docker app, not supported yet | with-docker | S: "Docker, not supported" |
| apps.again.help | Your choice for this app was lost. Turn its switch on to use the VPN. To stop using it, turn the switch on, then off. | choose-again. Its switch is off, so it can only be turned on. A "Remove" button is not needed in 0.4.0 | S: "Still protected, but your selection was lost." |
| apps.missing.help | App VPN can't find this app now. Its protection stays in place. Turn its switch off if you uninstalled it. | choose-again, app not found | New |
| apps.system | {n} apps with full access to the NAS can't use the VPN. | with-docker | M: "3 apps run as root and can't use the VPN." |
| apps.empty | No app can use the VPN yet | empty | M: "No compatible app installed" |
| apps.empty.help | Apps with full access to the NAS can't use it. Install another app from the App Center and it will appear here. | empty | M: "Apps that run as root can't use the VPN. ..."; S: "No app can use the VPN: only apps that run as their own user are listed." |
| apps.options | The kill switch and IPv6 options are in Settings. | default | S: the two switches, moved to Settings |

Removed: the state `view-only` ("View only", "Only admins can make changes. Open App VPN from the FygoOS desktop, as an admin.").

### 3.8 Settings

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| set.account | Account | all | |
| set.provider | {provider} | all, beside its logo, above the token or the file. "WireGuard file" with a file | |
| set.token | Token ending in {last4} | default | |
| set.tokenhidden | Token saved | token too short to show 4 characters | New |
| set.login | Signed in as {username} | login | New |
| set.loginmissing | Username and password missing | a login without its username: 0.5.0 was installed again meanwhile, and saved the settings without them | New |
| set.key | Signed in with a private key | key | New |
| set.file | {file name} | wireguard, proton | |
| set.filehidden | File saved | signed in before the name was stored | New |
| set.fileuser | Username: {username} | openvpn, under the file name. Never "Signed in as": the provider is not asked when it is saved | New |
| set.filenouser | Username and password missing | file of ExpressVPN or CyberGhost without its username. With "OpenVPN file", nothing: it may need none | New |
| set.update | Update token | default | |
| set.updatelogin | Update password | login, openvpn (beside Replace file) | New |
| set.updatekey | Update key | key | New |
| set.replace | Replace file | wireguard, proton | |
| set.signout | Sign out | default | S: "Disconnect" |
| set.newtoken | New access token | update-token | M: "New NordVPN access token" |
| set.newtoken.help | Your apps and location stay the same. Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token. | update-token. The path is the one of NordVPN: a provider without one has the first sentence only | M: "Find the token in Nord Account › ..." |
| set.newkey | New private key | update-key | New |
| set.newkey.help | Your apps and location stay the same. Where to create it: your Surfshark account › VPN › Manual setup › Desktop or mobile › WireGuard › I don't have a key pair. Surfshark shows it only once. Paste the private key, not the public one. | update-key | New |
| set.login.help | Your apps and location stay the same. | update-password. The labels are `login.username`, filled in with the saved one, and `login.password`, empty | New |
| set.save | Save | update-token | |
| set.cancel | Cancel | update-token, dialogs | |
| set.saving | Checking… | new token being saved (not drawn): on the Save button, with the spinner. The field is read-only, Save and Cancel are disabled | New |
| set.saving.sr | Checking the new token | same, for screen readers | New |
| set.savingkey.sr | Checking the new key | same, for a private key | New |
| set.savinglogin.sr | Checking your username and password | same, for a login | New |
| set.refused | see 4, `bad_credentials` | update-token-rejected | |
| set.kept | Your current token is still in use. | update-token-rejected, after the error | New |
| set.keptkey | Your current key is still in use. | update-key-rejected, after the error | New |
| set.keptlogin | Your current password is still in use. | update-password-rejected, after the error | New |
| set.protection | Protection | all | |
| set.kill | Kill switch | all | |
| set.kill.help | Blocks internet access for the apps that use the VPN when it is down. | all | M: "If the VPN drops, blocks internet access for the apps that use it."; S: "Cuts these apps off the internet if the VPN drops." |
| set.killoff | The kill switch is off. If the VPN drops, the apps that use it will use your home connection. | kill-switch-off, connected | M: "... your apps will use your home connection." |
| set.killoffdown | The kill switch is off and the VPN is down. The apps that use it are on your home connection now. | kill-switch-off, `error`, at least one chosen app runs | New |
| set.killoffidle | The kill switch is off and the VPN is down. Your chosen apps will use your home connection if they start now. | kill-switch-off, `error`, no chosen app runs | New |
| set.killoffconnecting | The VPN is connecting and the kill switch is off. The apps that use it may use your home connection. | kill-switch-off, connecting | New |
| set.killoffnoapp | The kill switch is off. If the VPN drops, the apps you choose later will use your home connection. | kill-switch-off, no chosen app, any VPN state | New |
| set.ipv6 | Block IPv6 | all | |
| set.ipv6.on | Always on while the kill switch is on. | kill switch on | S: "Always on with the kill switch." |
| set.ipv6.off | Stops the apps that use the VPN from using IPv6 outside it. | kill-switch-off | M, S: "Stops these apps from using IPv6 outside the VPN." |
| set.start | App VPN connects by itself when it starts. | all | M: "... when the NAS starts." |
| port.title | Port forwarding | card, only when the state has `portForward`: a provider that can forward ports. Also the name of its first switch, off by default | New |
| port.help | Lets other people reach a chosen app. | beside the switch, always | New |
| port.waiting | Waiting for the VPN. | port-waiting | New |
| port.asking | Asking for a port… | port-asking | New |
| port.active | Port {port} | port-active, with "Copy" | New |
| port.unused | No app uses this port yet. Enter it in your app. | port-active, no `app`, the qBittorrent switch off | New |
| port.used | {app} uses this port. | port-used, `app` | New |
| port.taken | Another program uses this port, so it is kept closed. Choose it in Apps, or turn this off and on for another port. | port-taken, link "Choose apps" | New |
| port.none | Not available at this location. | port-unavailable, a country is chosen, link "Change location" | New |
| port.noneany | This server can't give a port. | same, any country, button "Reconnect" | New |
| port.failed | see 4: the sentence of the server | port-failed | New |
| qbt.label | Set it in qBittorrent | second switch, only while the first is on. Off by default | New |
| qbt.help | Also turns off UPnP in qBittorrent. | under the switch, always | New |
| qbt.address | qBittorrent address | the switch is on. The field has the saved address, else 127.0.0.1:8080. "Save" is beside it only while the field differs | New |
| qbt.address.empty | Enter the address of qBittorrent. | under the field, empty | New |
| qbt.address.refused | see 4, `invalid_address` | port-address-error, under the field | New |
| qbt.setting | Setting the port in qBittorrent… | qbt-setting | New |
| qbt.set | The port is set in qBittorrent. | set, no `app` yet. Then `port.used` says it alone: one line when all is well | New |
| qbt.noanswer | qBittorrent does not answer. Check the address, and that it is running. App VPN keeps trying. | qbt-no-answer | New |
| qbt.login | qBittorrent asks for a password, which App VPN can't give. Enter the port by hand: Tools › Options › Connection › Port used for incoming connections. | qbt-login. No field for a username nor a password | New |
| qbt.other | This address is not the one of qBittorrent. | qbt-other | New |
| qbt.notchosen | The program at this address is not a chosen app. Check the address, or choose qBittorrent in Apps. | qbt-not-chosen, link "Choose apps" (not twice in the card) | New |
| set.diag | Diagnostics | all | |
| set.report | The report has the version, VPN state, chosen apps, network rules and last log lines. Your sign-in details, keys and home IP address are removed. | all | M: "A report has the version, VPN state, last handshake, last errors and network rules. ..."; S: "A text file for a bug report. ..." |
| set.copy | Copy diagnostics | all | |
| set.copied | Copied | copied, button, 3 s | |
| set.copied.sr | Diagnostics copied | copied, for screen readers | |
| set.copyfail | Can't copy here. Use Download diagnostics. | copy failed | |
| set.download | Download diagnostics | all | |
| set.downloadfail | The diagnostics could not be downloaded. Try again. | download failed | S: without "Try again." |
| set.about | About | all | |
| set.version | App VPN {version} | all | |
| set.repo | Repository | all | |
| set.notes | Release notes | all | |
| set.legal | Not affiliated with any VPN provider. | all | |

Removed: the state `view-only` ("View only", "Signed in", "Open App VPN from the FygoOS desktop, as an admin, to make changes."). The event list is not in 0.4.0, see the appendix.

### 3.9 Dialogs

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| dlg.out.title | Sign out of {provider}? | sign-out | |
| dlg.out.text | Your token is deleted from the NAS and {n} apps will use your home connection. | sign-out | M: "Your token is deleted and 2 apps will use your home connection." |
| dlg.out.textnone | Your token is deleted from the NAS. | no chosen app | |
| dlg.outlogin.text | Your username and password are deleted from the NAS and {n} apps will use your home connection. | sign-out-login | New |
| dlg.outlogin.textnone | Your username and password are deleted from the NAS. | same, no chosen app | New |
| dlg.outkey.text | Your private key is deleted from the NAS and {n} apps will use your home connection. | sign-out-key | New |
| dlg.outkey.textnone | Your private key is deleted from the NAS. | same, no chosen app | New |
| dlg.outany.text | You are signed out and {n} apps will use your home connection. With no chosen app: "You are signed out." | a kind of sign-in that this window does not know | New |
| dlg.outfile.title | Remove your WireGuard file? With the file of a brand: `dlg.out.title`, "Sign out of Proton VPN?" | sign-out-file, sign-out-brand | M: "Sign out?" |
| dlg.outfile.text | You are signed out, the file is deleted from the NAS and {n} apps will use your home connection. | sign-out-file | M: "Your WireGuard file is deleted from the NAS and 2 apps will use your home connection." |
| dlg.outfile.textnone | You are signed out and the file is deleted from the NAS. | no chosen app | New |
| dlg.outovpn.text | Your file, username and password are deleted from the NAS and {n} apps will use your home connection. | sign-out-openvpn, with a username. Without one: dlg.outfile.text | New |
| dlg.outovpn.textnone | Your file, username and password are deleted from the NAS. | same, no chosen app | New |
| dlg.out.ok | Sign out | both | |
| dlg.kill.title | Turn off the kill switch? | kill-switch-off* | |
| dlg.kill.text | If the VPN drops, these apps will use your home connection: | kill-switch-off, 2 apps or more | |
| dlg.kill.textone | If the VPN drops, {app} will use your home connection. | kill-switch-off, 1 app: no list under it | New |
| dlg.kill.list | {app}, {app}, {app} and {n} more | kill-switch-off*, 2 apps or more | |
| dlg.kill.textnone | If the VPN drops, the apps you choose later will use your home connection. | no chosen app | New |
| dlg.kill.ok | Turn off | kill-switch-off | |
| dlg.killdown.notice | The VPN is down. Turning off the kill switch exposes {n} apps now. For one: "... exposes 1 app now." | kill-switch-off-while-down, at least one of these apps runs | M: "The VPN is down. Turning this off exposes 2 apps now." |
| dlg.killdown.noticenone | The VPN is down, but none of your chosen apps is running. | same, no such app runs | New |
| dlg.killdown.text | {apps} will use your home connection until the VPN is back. | same, at least one runs. {apps}: all chosen apps | |
| dlg.killdown.textnone | {apps} will use your home connection if they start before the VPN is back. For one: "... if it starts ..." | same, no such app runs | New |
| dlg.killdown.ok | Turn off now | kill-switch-off-while-down | |
| dlg.file.title | Replace {old file}? | replace-file | |
| dlg.file.titlehidden | Replace your WireGuard file? | old name unknown | New |
| dlg.file.text | The VPN reconnects with {new file} and the old file is deleted from the NAS. Your choice of apps stays the same. | replace-file | M: "... Your apps stay the same. They may lose internet access for a few seconds." |
| dlg.file.others | Files that come with it: {file name}, {file name} | replace-file, OpenVPN file with other files | New |
| dlg.file.wrong | Nothing has changed. Choose the .ovpn file again, with the files that came with it. | replace-file, OpenVPN: the files can't be used. With the error (file.zip, file.unexpected, file.missingovpn, file.manyovpn, file.manyothers, file.otherlarge or the one of section 4), and "Replace file" disabled | New |
| dlg.file.wrongconf | Nothing has changed. | same, WireGuard file. The error is file.zip or the one of section 4 | New |
| dlg.file.login | Your username and password stay the same. If you got new ones with this file, update them in Settings. | replace-file, OpenVPN file with a username | New |
| dlg.file.needed | The sentence of `login_needed`, then: Add them with Update password in Settings, then replace the file. | replace-file, the new file needs a login and none is saved | New |
| dlg.file.on | Your apps have no internet access until the VPN is connected. | kill switch on | same |
| dlg.file.off | Your apps may use your home connection until the VPN is connected. | kill switch off | New |
| dlg.file.ok | Replace file | replace-file | |
| dlg.cancel | Cancel | all | |

## 4. Errors by code

The API sends `error` (the sentence), `code` and, when the provider asked to wait, `retryAfter` in seconds. The state has the same in `status.error`, `status.code` and `status.retryAt`. The window reads the code and never compares sentences. The shape is always: what happened, then what to do. The text of a Go error is never shown, it goes to the log only.

"Form" is the sign-in or the token form. "Status" is the banner. "NordVPN" is the name of the provider in use, or of the one asked at sign-in: another provider gets the same sentence with its own name.

| Code | Case | Final text | Replaces |
| --- | --- | --- | --- |
| `bad_credentials` | form | NordVPN did not accept this token. Check it or create a new one. | "The provider refused these credentials." |
| `bad_credentials` | status | NordVPN refused your token. Update it to connect again. | "The provider refused your sign-in. Disconnect and sign in again." |
| `bad_credentials` | form, username and password | Private Internet Access did not accept this username or password. Check both, then try again. | New |
| `bad_credentials` | status, username and password | Private Internet Access refused your username or password. Update your password to connect again. | New |
| `bad_credentials` | status, username and password missing (see `set.loginmissing`): nothing was asked to the provider | Your Private Internet Access username and password are missing. Enter them again in Settings. | New |
| `bad_credentials` | form and status, private key missing (settings saved by an older version): nothing was asked to the provider | Your Surfshark private key is missing. Enter it again in Settings. | New |
| `bad_credentials` | status, OpenVPN file: refused by the VPN server. The provider is not named: the file may come from another one | The VPN server refused your username or password. They may differ from those of your account. Update your password to connect again. | New |
| `bad_credentials` | status, OpenVPN file: its username and password are missing (settings saved by an older version) | The username and password of your OpenVPN file are missing. Enter them again in Settings. | New |
| `invalid_key` | form and status, private key: not the form of a key, or the public key of a server. Surfshark was not asked | This is not a WireGuard private key. Check it, or create a new one at Surfshark. | New |
| `rate_limited` | form, `retryAfter` known | NordVPN received too many requests. Try again in {duration}. | "The provider asks to wait. Try again in a few minutes." |
| `rate_limited` | form, no `retryAfter` | NordVPN received too many requests. Try again later. | same |
| `rate_limited` | status | NordVPN received too many requests. The window adds `banner.retry` from `retryAt`: "Next try in {duration}." | "The provider asks to wait before the next connection." |
| `provider_down` | not a file | The request to NordVPN failed. Check the internet connection of your NAS. | "Cannot reach the provider. Check the NAS's internet connection.", "Cannot reach the provider." |
| `provider_down` | the server name of a file is not found, after sign-in | Can't find the server of your WireGuard file. Check the internet connection of your NAS, or replace the file. | same |
| `provider_down` | no server name of an OpenVPN file is found, after sign-in | Can't find the server of your OpenVPN file. Check the internet connection of your NAS, or replace the file. | New |
| `provider_down` | list of countries | see 3.6, `loc.failed.help` | "Cannot load the locations from the provider." |
| `no_server` | place known by the window | No server is available in {place}. Choose another location. | "No server available there. Pick another location." |
| `no_server` | country chosen, place not known (sent by the server) | No server is available in this location. Choose another location. | same |
| `no_server` | any country (sent by the server) | No server is available now. App VPN keeps trying. | same |
| `no_handshake` | not a file nor a private key | The VPN server does not answer. App VPN keeps trying. | "The VPN server does not answer." |
| `no_handshake` | WireGuard or OpenVPN file, of a brand too | The VPN server does not answer. If it lasts, download a new file from your provider and replace this one. | same |
| `no_handshake` | private key: a server that does not know it stays silent | The VPN server does not answer. If it lasts, your private key may be wrong or deleted. Create a new one at Surfshark, then update it. | New |
| `tunnel_kept` | Reconnect or change of location | The first sentence of the cause, then: Your current connection is kept. | "The current connection is kept." |
| `rules_failed` | status | The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center. | "The protection rules could not be applied. ..." |
| `rules_failed` | after a change | Your change is saved. Then the sentence above. | "The change is saved, but the protection rules could not be applied. App VPN keeps trying." |
| `rules_remain` | after a sign-out | You are signed out, but some apps may stay blocked. App VPN keeps trying to unblock them. | "Signed out, but some protection rules could not be removed: ..." |
| `config_unreadable` | status | Your settings could not be read. Sign in again, then choose your apps again. | "The saved settings could not be read. ..." |
| `config_unreadable` | a change before the sign-in | Your settings could not be read. Sign in again first. | "Something went wrong: the saved settings cannot be read: sign in first" |
| `invalid_address` | address of the web interface of qBittorrent: not an IPv4 address with a port (a name, `https`, a path) | Enter an address and a port, such as 127.0.0.1:8080. | New |
| `invalid_address` | the same, not an address of the NAS | This address is not the one of your NAS. Use 127.0.0.1 with the port of qBittorrent. | New |
| `bad_request` | not a request of this window | App VPN did not understand this request. Reload the window, then try again. | "Bad request.", "Missing X-Requested-With header." |
| `bad_request` | app not in the list: removed, not readable, or run by the system | This app can't use the VPN now. Reload the window. | "This app is not installed." |
| `bad_request` | Docker app | Docker apps can't use the VPN yet. Choose another app. | "Apps that run in Docker cannot use the VPN yet." |
| `bad_request` | unknown location | This location does not exist. Choose another one. | "Unknown location." |
| `bad_request` | unknown provider | This provider is not supported. Choose another one. | "This provider is not supported yet." |

{place} for `no_server`: the server only knows the country code. The window takes the name from the country list and the city from the state. Without the list, it shows the sentence of the server.

A code with several cases: the window shows the sentence of the server, except for `rate_limited` in the status and `no_server` with a known place.

### Port forwarding

In `portForward.error` and `portForward.code`, only in the state `failed`: no port, or one that the provider has not renewed for 15 minutes. It never changes `status` nor `protection`. The sentence is shown as it comes. The provider is the one in use. Before that, the cause is in the log only.

| Code | Case | Final text |
| --- | --- | --- |
| `provider_down` | no answer, or one that can't be read | Private Internet Access did not answer when asked for a port. App VPN keeps trying. |
| `rate_limited` | asked to wait | Private Internet Access received too many requests. App VPN asks for a port again later. |
| `port_refused` | the request is refused, with a new sign-in too | Private Internet Access refused to give a port. App VPN keeps trying. |
| `port_unusable` | three ports in a row below 1024 or already used on the NAS | Private Internet Access gave only ports that your NAS can't use. App VPN keeps trying. |
| `bad_credentials` | the password is refused when the sign-in is renewed | Private Internet Access refused your username or password, so App VPN has no port. Update your password in Settings. |
| none | the subscription has ended | Your Private Internet Access subscription has expired. Renew it, then try again. |

What goes wrong with qBittorrent has no code here: `portForward.qbittorrent.state` says it, and its sentences are in 3.8.

### Without a code

No code is sent for these: the window shows the sentence as it comes and does nothing special.

| Case | Final text | Replaces |
| --- | --- | --- |
| VPN lost | The VPN connection was lost. App VPN keeps trying. | "The tunnel was lost." |
| VPN could not start | The VPN could not start. App VPN keeps trying. If it lasts, download the diagnostics in Settings. | "The tunnel could not start." |
| No NordVPN key | NordVPN did not send a key for this account. Check your subscription in your Nord Account, then try again. | "This WireGuard file can't be used: ..." (wrong, there is no file) |
| Subscription expired (username and password) | Your Private Internet Access subscription has expired. Renew it, then try again. | New |
| Key refused by the servers, with a new sign-in | Private Internet Access did not accept the key of this NAS. Check your subscription, then try again. | New |
| The home network has the address, or the DNS, of the VPN (private key, or username and password) | Your home network uses the same addresses as Surfshark's VPN. App VPN can't connect from this network. | New |
| OpenVPN: the server compresses | This VPN server uses compression, which App VPN refuses. Ask your provider for a file without it, then replace this one. | New |
| OpenVPN: the server asks for a code | The VPN server asks for a code besides your password, which App VPN can't give. Ask your provider for a file that does not need one. | New |
| OpenVPN: the server gives a public address | This VPN server gives your NAS a public address, which App VPN refuses. Ask your provider for another file, then replace this one. | New |
| OpenVPN or WireGuard file: the home network has the address, or the DNS, of the VPN | Your home network uses the same addresses as this VPN. App VPN can't connect from this network. | New |
| Save failed | Your change could not be saved. The storage of your NAS may be full. Check it, then try again. | "Something went wrong: save settings: ..." |
| Not an admin (HTTP 403) | Open App VPN from the FygoOS desktop, as an admin. | |
| Anything else | Something went wrong. Try again. If it happens again, download the diagnostics in Settings. | "Something went wrong: " and the Go error, "Request failed." |

### WireGuard file

All are shown under the file, in the sign-in form and in the Replace file dialog. Since 0.4.0 a file with a server address that can't be used, or in IPv6, is refused here too, before anything is saved.

| Code | Cause | Final text |
| --- | --- | --- |
| `file_too_large` | more than 32 KB | This file is too large for a WireGuard file. Choose another one. |
| `file_no_endpoint` | no Endpoint | This file has no server address. Download it again from your provider. |
| `file_many_peers` | more than one peer | This file has more than one server. Use a file with one server. |
| `invalid_file` | no section | This is not a WireGuard file. Choose a .conf file from your provider. |
| `invalid_file` | no PrivateKey | This file has no private key. Download it again from your provider. |
| `invalid_file` | a key can't be read | A key in this file is not valid. Download it again from your provider. |
| `invalid_file` | no IPv4 Address | This file has no IPv4 address. Ask your provider for a file with IPv4. |
| `invalid_file` | Address or DNS refused | An address in this file is not valid. Download it again from your provider. |
| `invalid_file` | no peer PublicKey | This file has no server key. Download it again from your provider. |
| `invalid_file` | Endpoint without a valid host or port | The server address in this file is not valid. Download it again from your provider. |
| `invalid_file` | Endpoint in IPv6 | The server of this file uses IPv6, which App VPN can't use. Ask your provider for a server with IPv4. |
| none, window only | the browser can't read it | This file could not be read. Choose it again. |

A file saved by an older version can still fail after the sign-in: the banner shows the same sentence, with the button "Replace file".

### OpenVPN file

Shown as those of a WireGuard file. {option} is always a word of our own lists, and {file} the name of a file without its folder: nothing else of the file is repeated.

| Code | Cause | Final text |
| --- | --- | --- |
| `file_too_large` | more than 64 KB, or one of the files chosen with it | This file is too large for an OpenVPN file. Choose another one. |
| `file_no_endpoint` | no `remote` | This file has no server address. Download it again from your provider. |
| `invalid_file` | no line of an OpenVPN file | This is not an OpenVPN file. Choose a .ovpn file from your provider. |
| `invalid_file` | a line that can't be cut into words, or a block without its end | A line of this file can't be read. Download it again from your provider. |
| `invalid_file` | an option that is not in our lists | This file has an option that App VPN does not know. Ask your provider for a standard OpenVPN file. |
| `invalid_file` | an address or a port that can't be one of a server | A server address in this file is not valid. Download it again from your provider. |
| `invalid_file` | more than 64 servers | This file has too many servers. Use a file with fewer servers. |
| `invalid_file` | only servers in IPv6 | The server of this file uses IPv6, which App VPN can't use. Ask your provider for a server with IPv4. |
| `invalid_file` | `dev tap` | This file uses the TAP mode, which App VPN can't use. Ask your provider for a file with the TUN mode. |
| `invalid_file` | no `ca` | This file has no certificate to check the server. Download it again from your provider. |
| `invalid_file` | a certificate can't be read | A certificate in this file is not valid. Download it again from your provider. |
| `invalid_file` | every `ca` has expired | The certificate of this file has expired. Download it again from your provider. |
| `invalid_file` | a key can't be read, or is not the one of the certificate | A key in this file is not valid. Download it again from your provider. |
| `invalid_file` | the private key has a password | The key of this file is protected by a password, which App VPN can't use. Ask your provider for a file without it. |
| `invalid_file` | neither a login nor a certificate with its key | This file has no way to sign in to the server. Download it again from your provider. |
| `invalid_file` | more than one of `tls-auth`, `tls-crypt` and `tls-crypt-v2` | This file has several keys where one is allowed. Download it again from your provider. |
| `invalid_file` | only ciphers that OpenVPN 2.6 does not have or that are broken | This file uses an encryption that is missing or too old. Ask your provider for a file with AES or ChaCha20. |
| `invalid_file` | the same for `auth` | This file uses a message check that is missing or too old. Ask your provider for a file with SHA256 or SHA512. |
| `invalid_file` | the file turns the compression on | This file uses compression, which App VPN refuses. Ask your provider for a file without it. |
| `invalid_file` | a program to run | This file asks to run a program ("{option}"), which App VPN never does. Use a file without this option. |
| `invalid_file` | something of the computer: a file, a plugin, a smart card | This file uses something outside of itself ("{option}"), which App VPN can't use. Use a file without this option. |
| `invalid_file` | how the client is run | This file changes how OpenVPN is run ("{option}"), which only App VPN does. Use a file without this option. |
| `invalid_file` | a mode that we do not have | This file uses a mode that App VPN does not support ("{option}"). Ask your provider for a standard OpenVPN file. |
| `invalid_file` | the file of a server | This file is for a server ("{option}"). Choose the one for a client. |
| `invalid_file` | the value of a known option | The option "{option}" of this file is not valid. Download it again from your provider. |
| `invalid_file` | a certificate or a key is in a file of its own, which was not chosen too | This file needs "{file}". Add it with the .ovpn file. |
| `invalid_file` | the same, when its name can't be shown | This file needs another file with a certificate or a key. Add it with the .ovpn file. |
| `login_needed` | the file asks for a username and a password: one is missing, and none is saved | This file needs a username and password. |
| `bad_credentials` | form: a username or password that OpenVPN would cut or can't send. The server is not asked before the connection | OpenVPN can't use this username or password. Each has 127 characters at most, on one line. |

## 5. Texts that must be true

| Text | May be shown only when |
| --- | --- |
| Protected | `protection` is `protected` and the last request worked. Open IPv6 with both options off does not change it |
| Apps blocked, "no internet access" | `protection` is `blocked` or `connecting`. The apps still reach the local network: never write "no network" |
| Apps exposed, "{n} apps use your home connection" | `protection` is `exposed` and `status.state` is `error`. While `connecting`, write "may use". While `connected` it is a leak: use the leak sentences |
| {n} apps | On Overview, Apps and in "exposes {n} apps now": the chosen apps that run now, plus the ones to choose again that run. In the other dialog texts: all chosen apps plus the ones to choose again, since stopped apps will start one day |
| Reconnecting | `status.reconnecting` |
| Connecting to {place} | The country name is known: `status.country`, or the loaded country list. The state gives only the code of the chosen country |
| "for a few seconds" | Never. One attempt tries up to 3 servers, 15 s each, then waits 30 s or more. With the kill switch off, the apps use the home connection meanwhile |
| "Nothing leaks" | Never. "No leak found" needs `leak.noLeak` |
| Blocked, on the leak card | `leak.blocked`. It is not a pass: there was no VPN to test |
| No leak at the last test, Leak at the last test, Last test not conclusive | `leak` is empty, the VPN is not connected, and `lastLeak.verdict` says so. `lastLeak` is only about tests made while connected; without it, write "Not tested yet" |
| You can test when the VPN is connected | Not connected. With the kill switch off the server asks nothing then: the apps use the home connection on purpose, which is not a leak |
| Last result no longer applies | `rulesFailed`, connected, and `lastLeak` is known or `leak.noLeak`. The server tests again by itself once the rules are in place |
| IP address leak found | `homeIP` |
| DNS leak found | `dnsLeak` |
| IPv6 leak found | `ipv6` true and `ipv6Blocked` true |
| IPv6 is not blocked | `leak.inconclusive`, `leak.ipv6` true and `ipv6Blocked` false. Never a leak, and the banner stays "Protected" |
| "No leak was seen" | `inconclusive` |
| DNS: Goes through the VPN | `resolver` is not empty |
| DNS: Not confirmed | `dns` true, `resolver` empty, `dnsLeak` false |
| DNS: No answer | `dns` false |
| IPv6: Blocked | `ipv6` false and `ipv6Blocked` true. With the option off, write "Not available": the home connection may have no IPv6 |
| Exposed chips after a leak | One app is tested. The others follow the same rules, so every chosen app that runs gets the chip, but the sentence names only the tested app |
| Testing with {app} | The API gives the app only at the end of the test (`leakRunning` has no name). Until then, `leak.runningany` |
| Next try in {duration} | `retryAt` is in the future |
| App VPN keeps trying | Signed in, in the `error` state. False for a sign-in that failed: nothing is saved |
| Try again, on the sign-in form | Always by hand. The window never signs in by itself: do not write "Trying again" there |
| Your current token is still in use | The update was refused, and the state is still signed in |
| Your current password is still in use | The same, for a login |
| Your current key is still in use | The same, for a private key |
| Your current connection is not affected | `connected` |
| Your current connection is kept | The answer is `tunnel_kept` |
| Token ending in {last4} | `account.tokenEnd` is there: the token has 32 characters or more |
| Signed in as {username} | `account.sign` is `login` and `account.username` is there. The provider accepted it when it was saved |
| Username: {username} | `account.sign` is `file_login` and `account.username` is there. Nothing proves that it is right before the VPN is connected |
| Signed in with a private key | `account.sign` is `key`. It names the kind of sign-in, true even when the key is missing |
| A private key | Only its form is checked, then a server answers or not. Never write that Surfshark accepted or refused it |
| Surfshark shows it only once | Its help page says that the key can't be seen again later |
| Proton VPN, IPVanish, ExpressVPN, CyberGhost | The user chose this name. Nothing proves that the file comes from there: never write that the provider accepted it |
| App VPN saves it on your NAS, to connect again by itself | The password is in `config.json`. If only a token of the provider is kept one day, change this sentence |
| File names | `account.fileName` is there. A sign-in from before 0.4.0 has none |
| Server address of a file | `status.server`, only while connected. The API never sends the port. Never shown as a server of the provider, in a banner or in "Trying" |
| {n} apps with full access to the NAS | The API sends the count. It does not today: leave the line out |
| App VPN connects by itself when it starts | Always true when signed in. "When the NAS starts" is false if the app was stopped before |
| The report has... | Follow `diagnostics.go`. The age of the last handshake is there too since 0.4.0, no need to list it |
| Port {port} | `portForward.state` is `active`: the provider gave it and keeps it. Never write that it is open or can be reached: nothing proves it |
| {app} uses this port | `portForward.app`: a program of this chosen app listens on the port |
| No app uses this port yet | `active`, neither `app` nor `taken`: nothing listens on it |
| Another program uses this port | `portForward.taken`: what listens on it is not a chosen app |
| The port is set in qBittorrent | `qbittorrent.state` is `set`: it is in the settings of qBittorrent. That it listens is `port.used` |
| Also turns off UPnP in qBittorrent | App VPN writes the port and this setting of qBittorrent, and nothing else. Turning the switch off changes nothing there |
| Home IP address removed from the report | Always: other public addresses are replaced too, but the ones of the VPN provider stay |
| Your token is deleted from the NAS | After a sign-out. The token stays valid in the Nord Account: never write "revoked" |
| Your private key is deleted from the NAS | After a sign-out. The key stays valid at Surfshark: never write "revoked" |
| Your file, username and password are deleted from the NAS | The same, for an OpenVPN file with a username |
| Your username and password are deleted from the NAS | After a sign-out. The account itself stays: never write "account deleted" |
| "will use your home connection", sign-out | The sign-out worked. With the code `rules_remain`, show its sentence instead |
| It stays on your NAS | True for the file. Never say it of a token nor of a password: they are sent to their provider |

## 6. Fixes found

### Wrong or misleading

1. "Blocked for a few seconds" (location, dialogs): can last longer, and is false with the kill switch off.
2. "Nothing leaks" (overview): not proven without a test, and false when the rules failed.
3. "It may be a short network problem" (overview): the test can also stay inconclusive because of the DNS server.
4. "2 apps are offline" (overview): they still reach the local network.
5. "IPv6 leak found" with the option off (overview): the server says "inconclusive".
6. "3 of 6 apps use the VPN" (apps) while the VPN is down.
7. "Last handshake" in the report (settings): was not there in 0.3.0.
8. "NAS started" (events): App VPN only knows that it started itself.
9. "App VPN connects by itself when the NAS starts" (settings).
10. "Disconnect and..." (Go, `app.js`): the button no longer exists.
11. "This WireGuard file can't be used" for a NordVPN account without a key (Go).
12. "Run again" active beside "Test again once it is back" (overview): the two contradict each other. The button is now disabled while the VPN is not connected.

### Two words for one thing

13. "Public IP", "IP", "VPN IP address": now "VPN IP address" for the VPN, "IP address" in tables.
14. "Not protected", "Exposed", "Apps exposed": now "Apps exposed" and the chip "Exposed".
15. "VPN is down, apps are blocked" and "VPN is down.": now the same banner on both pages.
16. "Replace" and "Replace file": now "Replace file".
17. "Try again" and "Run again" for the leak test: now "Run again".
18. "Turn on kill switch" and "Turn off the kill switch?": now "the kill switch" in both.
19. "Drops", "dropped", "is down": "drops" only for the future ("If the VPN drops"), "is down" for now.
20. "Select", "pick", "choose": now "choose".
21. "These apps", "your apps", "the apps that use it": "these apps" only before a list of names.
22. "Where to find it" and "Find the token in": now "Where to find it".

### Spelling, grammar, tone

23. "Cannot" becomes "can't".
24. "VPN is down" becomes "The VPN is down" in a sentence.
25. "The NAS's internet connection" becomes "the internet connection of your NAS".
26. "Apps are blocked meanwhile": rewritten.
27. "Could not check. Try again." as a title: titles have no period.
28. "Testing… up to 40 s": two sentences now.
29. "Cuts these apps off the internet": plainer now.
30. "Root", "user", "rules", "resolver", "tunnel", "credentials", "header": technical words removed from the window.
31. "The provider": the window names it when it knows it.
32. "Last 10 minutes · this session: ..." has a period in the final text, like every sentence.

## Appendix: event list, not in 0.4.0

The API sends no events and the page has no list. These texts are kept for a later version, do not use them in 0.4.0. In an event, never write the server name of a file: it is its address.

| Key | Final text | Replaces |
| --- | --- | --- |
| set.events | Last 5 events | |
| set.noevents | No events yet. | |
| ev.started | App VPN started | M: "NAS started, VPN connected" |
| ev.connected | VPN connected to {place} | M: "VPN reconnected to France #482" |
| ev.connectedfile | VPN connected with {file name} | M: "VPN reconnected with office-fr.conf" |
| ev.dropblocked | VPN down, {n} apps blocked | M: "VPN dropped, 2 apps blocked" |
| ev.dropexposed | VPN down, {n} apps exposed | New |
| ev.token | {provider} refused the token | New |
| ev.rules | Protection could not be applied | New |
| ev.leakok | Leak test: no leak found | M: "Leak test passed" |
| ev.leakbad | Leak test: leak found | New |
| ev.leakunsure | Leak test: not conclusive | New |
| ev.appon | {app} added to the VPN | |
| ev.appoff | {app} removed from the VPN | New |
| ev.killon, ev.killoff | Kill switch turned on, Kill switch turned off | New |
| ev.location | Location changed to {place} | New |
| ev.token.new, ev.file.new | Token updated, WireGuard file replaced | New |
