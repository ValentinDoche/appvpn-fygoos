# Texts of the App VPN window

The reference for every text of the window: the mockups, `src/appvpn/ui/app.js` and the sentences the Go code sends. When a mockup and this file disagree, this file wins.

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
| access token, then "token" | What NordVPN gives to sign in | key, password, credentials |
| WireGuard file | The .conf file | configuration, config, conf |
| Sign in, Sign out | To add or remove the account or the file | Log in, Connect, Disconnect |
| Reconnect | To connect again, now | Restart, Retry the VPN |
| Connect to {place} | To change location | Apply, Save |
| Replace file | To use another WireGuard file | Replace, Change file |
| Update token | To use another token | Change token, Renew |
| Try again | To repeat something that failed | Retry |
| Run test, Run again | The leak test only | Test, Retest |
| Recommended server | The provider's own choice | Fastest server, Best server |
| location | Country and city together | region, place |
| NAS | The machine | server (that is the VPN server), box |
| report | The diagnostics text | log, dump |
| can't, don't, isn't | Always the short form | cannot, do not |

### Capitals

Sentence case everywhere: "Leak test", "Sign out", "Kill switch". Names keep theirs: App VPN, NordVPN, Nord Account, WireGuard, FygoOS, App Center, Docker, IPv6, DNS. The small capitals of card titles are made by the CSS: write "Leak test", not "LEAK TEST".

### Punctuation

| Element | Final period |
| --- | --- |
| Button, link, label, chip, switch, table header, dot | No |
| Page, card, banner and verdict title | No |
| Dialog title | No, a question mark |
| Banner sentence, help, error, notice, dialog text | Yes, even for one sentence |
| Event in the list | No |
| Something in progress | "…" (one character), never followed by a period |

No exclamation mark, no "please", no "sorry", no "oops". Never a dash as punctuation: use a period, a comma or a colon. A missing value is a hyphen, with "Not available" for screen readers.

### Numbers, durations, names

- Digits always: "2 apps", never "two apps". One is singular: "1 app", "1 city", "1 server", "1 country found".
- Verbs follow: "1 app has no internet access", "2 apps have no internet access".
- Durations: "12 s", "4 min", "2 min 10 s", "3 h 12 min". Under 10 s ago: "just now". Else "{duration} ago".
- Speeds and sizes: "11.8 MB/s", "84 GB". At most one decimal.
- Dates in the event list: "Today, 14:02", "Yesterday, 22:40", then "21 Dec, 09:15". In the language and time zone of the browser, 24 h in English.
- Location: country, then city: "France, Paris". Country alone when no city is chosen.
- Country: its English name as the provider gives it. Never the code alone.
- Server: its full name, "fr842.nordvpn.com". Only on the Server row, never in a banner or an event.
- A WireGuard file: its file name. Never its server address in a banner or an event.
- App: its title from the App Center. More than 3: "qBittorrent, Prowlarr, Sonarr and 2 more".

## 2. Status vocabulary

One value decides the dot, the banner, the chips and the summary of the leak card, so they can't disagree. The banner title is the status itself. The reason comes in the sentence under it.

| Status | Dot and banner title | Icon | Tone | App chip |
| --- | --- | --- | --- | --- |
| Protected | Protected | shield in the banner, tick in chips | green | Protected |
| Blocked | Apps blocked | lock | amber | Blocked |
| Exposed | Apps exposed | warning triangle | solid red banner, soft red chip | Exposed |
| No app | No app uses the VPN | list | neutral | Not using VPN |
| Unknown | Status unknown | question mark | neutral | Unknown |
| Loading | Loading | spinner | neutral | none |

Order, first match wins:

1. No state received yet: Loading.
2. 3 requests in a row failed, or `rulesFailed` is true: Unknown.
3. No chosen app, and no app to choose again: No app.
4. The leak test found a leak: Exposed.
5. `status.state` is `connected`: Protected.
6. `killSwitch` is true: Blocked.
7. Otherwise: Exposed.

The mockups show the connecting state as neutral. With the kill switch on it is "Apps blocked" (amber), as their own dot already says.

### App chips

First match wins.

| Chip | Icon | Tone | When |
| --- | --- | --- | --- |
| Docker app, not supported yet | none, plain text | neutral | `docker` |
| Choose again | warning triangle | amber | `recovered` and not `selected` |
| Not found | dash | neutral | `missing` |
| Stopped | square | neutral | not `running` |
| Not using VPN | dash | neutral | not `selected` |
| Protected, Blocked, Exposed, Unknown | see above | see above | chosen and running |

Icons alone never carry the meaning: the word is always there.

### Leak card

| Verdict | Icon | Tone |
| --- | --- | --- |
| No leak found | tick | green |
| Leak found, IP address leak found, DNS leak found, IPv6 leak found | warning triangle | red |
| IPv6 is not blocked | warning triangle | amber |
| Test not conclusive | question mark | neutral |
| Not tested yet, No app to test, Testing…, The test could not run | none or spinner | neutral |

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
| access.denied | Open App VPN from the FygoOS desktop, as an admin. | full page, instead of the app | S: "... to sign in.", "... to make changes." |
| load.failed | App VPN is not responding. Check that it is running in the App Center, then try again. | full page, no state yet | S: "App VPN is not responding." |
| lost.selection | Your choice of apps was lost. Choose your apps again. Until then, the ones that used the VPN keep the same protection. | notice on every page, link "Choose apps" | S: "Your app selection was lost. Select your apps again in Apps: until then, the ones that used the VPN stay protected." |

### 3.2 Sign in

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| signin.step1 | Step 1 of 2: provider | provider | |
| signin.step2 | Step 2 of 2: sign in | nord-* | |
| signin.step2file | Step 2 of 2: file | wg-* | M: "Step 2 of 2: sign in" (nobody signs in to a file) |
| signin.title | Choose your VPN provider | provider | |
| signin.nord | NordVPN | card, form title | |
| signin.nord.help | Sign in with an access token from your Nord Account. | card | S: tile without help |
| signin.wg | WireGuard file | card, form title | |
| signin.wg.help | Works with any provider that gives you a WireGuard .conf file. | card | S: "A .conf file from any provider." |
| signin.back | Back to providers | back button, for screen readers | |
| token.label | Access token | nord-* | |
| token.help | Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token. | nord-*, Settings | S: the same path without "Where to find it:" |
| token.submit | Sign in | nord-* | S: "Connect" |
| token.empty | Paste your access token. | nord-error-empty, Settings | |
| signin.checking | Checking… | nord-checking, wg-checking, Settings | S: "Connecting…" |
| token.refused | see 4, `bad_credentials` | nord-rejected | |
| token.unreachable | see 4, `provider_unreachable` | nord-unreachable | |
| token.retry | Trying again in {duration}. | nord-unreachable, after the error | M: "Trying again in a minute." |
| token.trynow | Try again | nord-unreachable, submit button | |
| file.drop | Drop a .conf file here | wg-empty, wg-error-empty | S: "Choose a .conf file" |
| file.choose | Choose file | wg-empty, wg-error-empty | |
| file.over | Drop the file to add it | wg-drag-over | |
| file.replace | Replace file | wg-file-chosen, wg-invalid | M: "Replace" |
| file.help | Your VPN provider gives you this file. It stays on your NAS. | wg-* | |
| file.submit | Use this file | wg-* | S: "Connect" |
| file.empty | Choose a WireGuard file. | wg-error-empty | |
| file.invalid | see 4, `file_*` | wg-invalid | |

Removed: the 7 "Coming soon" providers of S, "Paste your access token" as a placeholder, the state `provider-view-only`.

### 3.3 Overview: header and banner

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| header.provider | {provider} · WireGuard | all but loading | |
| header.providerfile | WireGuard file | with a file | S: "WireGuard file · WireGuard" |
| header.reconnect | Reconnect | all, unless the banner has the button | S: "Disconnect" in the header |
| banner.ok | **Protected** {n} apps use the VPN in {place}. | connected, leak-* | |
| banner.okfile | **Protected** {n} apps use the VPN. | connected, WireGuard file | New |
| banner.okidle | **Protected** None of your chosen apps is running. | connected, no chosen app running | New |
| banner.connecting | **Apps blocked** Connecting to {place}. {n} apps have no internet access until the VPN is connected. | connecting | M: "Connecting to France, Paris… 2 apps are blocked until the VPN is ready." |
| banner.connectingany | **Apps blocked** Connecting. {n} apps have no internet access until the VPN is connected. | connecting, place unknown | New |
| banner.reconnecting | **Apps blocked** Reconnecting. {n} apps have no internet access until the VPN is connected. | reconnecting | M: "Reconnecting… Apps are blocked meanwhile." |
| banner.down | **Apps blocked** The VPN is down. {n} apps have no internet access until it is back. | blocked, leak-blocked | M: "VPN is down, apps are blocked", "2 apps are offline until the VPN is back. Nothing leaks." |
| banner.exposed | **Apps exposed** The VPN is down and the kill switch is off. {n} apps use your home connection. | exposed | M: "Not protected" |
| banner.exposedconnecting | **Apps exposed** The VPN is connecting and the kill switch is off. {n} apps may use your home connection. | connecting, reconnecting, kill switch off | New |
| banner.token | **Apps blocked** NordVPN refused your token. Update it to connect again. | bad-token | M: "NordVPN no longer accepts your token", "2 apps are blocked until you add a new one." |
| banner.server | **Apps blocked** No server is available in {place}. Choose another location. | no-server | M: "No server available in France, Paris", "Choose another city or country." |
| banner.exposedreason | **Apps exposed** {reason} {n} apps use your home connection. | bad-token, no-server, any error, kill switch off | New |
| banner.none | **No app uses the VPN** Choose the apps that should use it. | no-app | M: "No app uses the VPN yet", "The VPN is connected. Choose the apps that should use it." |
| banner.stale | **Status unknown** App VPN is not responding. The information below is from {duration} ago. | not-responding | M: "The status below may be out of date. Last update 2 min ago." |
| banner.rules | **Status unknown** see 4, `rules_failed` | rules failed | S: "The protection rules could not be applied. Apps may not be protected. App VPN keeps trying." |
| banner.leakip | **Apps exposed** The leak test found that {app} shows your home IP address. | leak found | New |
| banner.leakdns | **Apps exposed** The leak test found that the DNS requests of {app} use your home connection. | leak found | New |
| banner.leakipv6 | **Apps exposed** The leak test found that {app} can use IPv6 outside the VPN. | leak-found | M: "Leak found", "qBittorrent can reach the internet over IPv6, outside the VPN." |
| banner.loading | **Loading** | loading | M: "Checking the VPN…" |
| banner.retry | Next try in {duration}. | after the sentence, when `retryAt` is known | S: "Next try in 30 s" |
| banner.retrynow | Trying again… | when the time is reached | |
| banner.choose | Choose apps | no-app button | |
| banner.token.action | Update token | bad-token button, Settings | |
| banner.server.action | Change location | no-server button, Connection card | |

Every error of section 4 that has no row here uses the title of the status, then its sentence. Removed: the state `paused` ("Pause", "Resume", "VPN paused", "You paused the VPN...").

### 3.4 Overview: cards

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| conn.title | Connection | all | |
| conn.change | Change location | NordVPN | |
| conn.replace | Replace file | WireGuard file | S: "Reconnect" (now in the header) |
| conn.place | {place}, or {file name} | all | S: "Connecting…", "Not connected" |
| conn.placeany | Recommended server | no location chosen, not connected | New |
| conn.ip | VPN IP address | all | S: "IP" |
| conn.server | Server | all | |
| conn.trying | Trying {server}, attempt {n} | connecting | S: "Looking for a server, attempt 2" |
| conn.looking | Looking for a server, attempt {n} | connecting, no server yet | |
| conn.waiting | Waiting for {server} | the connection was repaired | |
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
| pf | removed | | S: "Port forwarding", "Not available with NordVPN" |

### 3.5 Overview: leak test

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| leak.title | Leak test | all | |
| leak.run | Run test | never run | S: "Run again" |
| leak.again | Run again | a result is shown | M: "Try again" in leak-inconclusive |
| leak.running | Testing… | button and verdict | |
| leak.runningapp | Testing with {app}. This takes up to 40 s. | leak-running | M: "Testing with qBittorrent", "Testing… up to 40 s" |
| leak.tested | Tested with {app}, {duration} ago | a result is shown | S: "12 min ago" |
| leak.never | Not tested yet | never run | S: "Not tested" |
| leak.never.help | Checks what websites see when an app uses the VPN: its IP address, DNS and IPv6. Takes up to 40 s. | never run | |
| leak.noapp | No app to test | no-app | S: "No app uses the VPN" |
| leak.noapp.help | Choose at least one app first. The test runs as one of your apps. | no-app | |
| leak.wait | You can test when the VPN is connected. | connecting, button disabled | M: "The VPN was connected then. Test again once it is back." |
| leak.old | No leak at the last test | an older result, VPN down | |
| leak.old.help | The VPN was connected then. | with `leak.old` | M: "... Test again once it is back." beside an active "Run again" |
| leak.ok | No leak found | leak-passed | |
| leak.okblocked | No leak found | leak-blocked | M: "No internet, nothing leaks" |
| leak.okblocked.help | {app} has no internet access while the VPN is down. | leak-blocked | New |
| leak.badip | IP address leak found | home IP seen | S: "Leak found" |
| leak.badipdns | IP address and DNS leak found | both | M: "IP and DNS leak found" |
| leak.baddns | DNS leak found | DNS only | |
| leak.badipv6 | IPv6 leak found | IPv6 only, although blocked | |
| leak.many | Leak found | any other mix | |
| leak.ipv6open | IPv6 is not blocked | IPv6 open, option off | S: "Not conclusive" |
| leak.ipv6open.help | {app} can use your home IPv6 address, outside the VPN. | same | Go: "IPv6 is open: this app can use your home IPv6 address." |
| leak.ipv6open.action | Block IPv6 | same, button | |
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
| loc.cities | {n} cities | default | |
| loc.found | {n} countries found | searching, for screen readers | |
| loc.nofound | No country found | no-result | |
| loc.nofound.help | Check the spelling, or clear the search to see all countries. | no-result | |
| loc.clear | Clear search | no-result | |
| loc.city | City | default | S: "Server" |
| loc.anycity | Any city | default | |
| loc.servers | {n} servers | default | |
| loc.now | Current | default | |
| loc.nochoice | Choose a country to see its cities. | no country chosen | S: "Pick a country." |
| loc.warn.on | Your apps have no internet access while the VPN changes location. | default, kill switch on | M: "Your apps are blocked for a few seconds during the change."; S: "Pick a city, or let the app choose the least busy server." |
| loc.warn.off | Your apps may use your home connection while the VPN changes location. | default, kill switch off | M note: "... for a few seconds during the change." |
| loc.connect | Connect to {place} | default | |
| loc.connectany | Connect to the recommended server | any country | S: "Connect to the fastest server" |
| loc.loading | Loading countries… | loading | S: "Loading the countries…" |
| loc.failed | Can't load the countries | failed | |
| loc.failed.help | NordVPN did not answer. Your current connection is not affected. | failed, connected | Go: "Cannot load the locations from the provider." |
| loc.failed.help2 | NordVPN did not answer. Check the internet connection of your NAS, then try again. | failed, not connected | New |
| loc.file.server | Server address | wireguard-file | |
| loc.file.server.value | {address}, port {port} | wireguard-file | |
| loc.file.ip | VPN IP address | wireguard-file | |
| loc.file.help | Your WireGuard file sets the location. To change it, replace the file. | wireguard-file | M: "Your file sets the location. To use another one, replace the file."; S: "... Disconnect and choose another file to change it." |
| loc.file.replace | Replace file | wireguard-file | |

### 3.7 Apps

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| apps.count | {n} of {total} apps chosen | header | M, S: "3 of 6 apps use the VPN" (false while the VPN is down) |
| apps.col | App, Status, IP address, Use VPN | table header | M, S: "Public IP"; S: "Runs as" removed |
| apps.ip.vpn | {ip} | Protected | |
| apps.ip.home | Home connection | Exposed | M: "198.51.100.7 (home)" |
| apps.switch | {app} uses the VPN | switch, for screen readers | |
| apps.banner.* | the banner of Overview, same words | down-blocked, down-exposed | M: "VPN is down. 2 apps are blocked until it is back.", "Not protected. 2 apps are using your home connection." |
| apps.docker | Docker apps | with-docker | |
| apps.docker.chip | Docker app, not supported yet | with-docker | S: "Docker, not supported" |
| apps.again.help | This app is still protected, but your choice was lost. Turn its switch on or off. | recovered app | S: "Still protected, but your selection was lost." |
| apps.missing.help | App VPN can't find this app now. Its protection stays in place. Turn its switch off if you uninstalled it. | missing app | New |
| apps.system | {n} apps with full access to the NAS can't use the VPN. | with-docker | M: "3 apps run as root and can't use the VPN." |
| apps.empty | No app can use the VPN yet | empty | M: "No compatible app installed" |
| apps.empty.help | Apps with full access to the NAS can't use it. Install another app from the App Center and it will appear here. | empty | M: "Apps that run as root can't use the VPN. ..."; S: "No app can use the VPN: only apps that run as their own user are listed." |
| apps.options | The kill switch and IPv6 options are in Settings. | default | S: the two switches, moved to Settings |

Removed: the state `view-only` ("View only", "Only admins can make changes. Open App VPN from the FygoOS desktop, as an admin.").

### 3.8 Settings

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| set.account | Account | all | |
| set.token | Token ending in {last4} | default | |
| set.tokenhidden | Token saved | token too short to show 4 characters | New |
| set.file | {file name} | wireguard | |
| set.filehidden | File saved | signed in before the name was stored | New |
| set.update | Update token | default | |
| set.replace | Replace file | wireguard | |
| set.signout | Sign out | default | S: "Disconnect" |
| set.newtoken | New access token | update-token | M: "New NordVPN access token" |
| set.newtoken.help | Your apps and location stay the same. Where to find it: Nord Account › NordVPN › Set up NordVPN manually › Access token. | update-token | M: "Find the token in Nord Account › ..." |
| set.save | Save | update-token | |
| set.cancel | Cancel | update-token, dialogs | |
| set.saving | Checking… | update-token | New |
| set.refused | see 4, `bad_credentials` | update-token-rejected | |
| set.kept | Your current token is still in use. | update-token-rejected, after the error | New |
| set.protection | Protection | all | |
| set.kill | Kill switch | all | |
| set.kill.help | Blocks internet access for the apps that use the VPN when it is down. | all | M: "If the VPN drops, blocks internet access for the apps that use it."; S: "Cuts these apps off the internet if the VPN drops." |
| set.killoff | The kill switch is off. If the VPN drops, the apps that use it will use your home connection. | kill-switch-off, connected | M: "... your apps will use your home connection." |
| set.killoffdown | The kill switch is off and the VPN is down. The apps that use it are on your home connection now. | kill-switch-off, not connected | New |
| set.ipv6 | Block IPv6 | all | |
| set.ipv6.on | Always on while the kill switch is on. | kill switch on | S: "Always on with the kill switch." |
| set.ipv6.off | Stops the apps that use the VPN from using IPv6 outside it. | kill-switch-off | M, S: "Stops these apps from using IPv6 outside the VPN." |
| set.start | App VPN connects by itself when it starts. | all | M: "... when the NAS starts." |
| set.diag | Diagnostics | all | |
| set.events | Last 5 events | list, for screen readers | |
| set.noevents | No events yet. | empty list | |
| set.report | The report has the version, VPN state, chosen apps, network rules and last log lines. Your token, keys and home IP address are removed. | all | M: "A report has the version, VPN state, last handshake, last errors and network rules. ..."; S: "A text file for a bug report. ..." |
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

Removed: the state `view-only` ("View only", "Signed in", "Open App VPN from the FygoOS desktop, as an admin, to make changes.").

Events:

| Key | Final text | Replaces |
| --- | --- | --- |
| ev.started | App VPN started | M: "NAS started, VPN connected" |
| ev.connected | VPN connected to {place} | M: "VPN reconnected to France #482" |
| ev.connectedfile | VPN connected with {file name} | M: "VPN reconnected with office-fr.conf" |
| ev.dropblocked | VPN down, {n} apps blocked | M: "VPN dropped, 2 apps blocked" |
| ev.dropexposed | VPN down, {n} apps exposed | New |
| ev.token | NordVPN refused the token | New |
| ev.rules | Protection could not be applied | New |
| ev.leakok | Leak test: no leak found | M: "Leak test passed" |
| ev.leakbad | Leak test: leak found | New |
| ev.leakunsure | Leak test: not conclusive | New |
| ev.appon | {app} added to the VPN | |
| ev.appoff | {app} removed from the VPN | New |
| ev.killon, ev.killoff | Kill switch turned on, Kill switch turned off | New |
| ev.location | Location changed to {place} | New |
| ev.token.new, ev.file.new | Token updated, WireGuard file replaced | New |

### 3.9 Dialogs

| Key | Final text | State | Replaces |
| --- | --- | --- | --- |
| dlg.out.title | Sign out of NordVPN? | sign-out | |
| dlg.out.text | Your token is deleted from the NAS and {n} apps will use your home connection. | sign-out | M: "Your token is deleted and 2 apps will use your home connection." |
| dlg.out.textnone | Your token is deleted from the NAS. | no chosen app | |
| dlg.outfile.title | Remove your WireGuard file? | sign-out-file | M: "Sign out?" |
| dlg.outfile.text | You are signed out, the file is deleted from the NAS and {n} apps will use your home connection. | sign-out-file | M: "Your WireGuard file is deleted from the NAS and 2 apps will use your home connection." |
| dlg.outfile.textnone | You are signed out and the file is deleted from the NAS. | no chosen app | New |
| dlg.out.ok | Sign out | both | |
| dlg.kill.title | Turn off the kill switch? | kill-switch-off* | |
| dlg.kill.text | If the VPN drops, these apps will use your home connection: | kill-switch-off | |
| dlg.kill.list | {app}, {app}, {app} and {n} more | kill-switch-off* | |
| dlg.kill.textnone | If the VPN drops, the apps you choose later will use your home connection. | no chosen app | New |
| dlg.kill.ok | Turn off | kill-switch-off | |
| dlg.killdown.notice | The VPN is down. Turning off the kill switch exposes {n} apps now. | kill-switch-off-while-down | M: "The VPN is down. Turning this off exposes 2 apps now." |
| dlg.killdown.text | {apps} will use your home connection until the VPN is back. | kill-switch-off-while-down | |
| dlg.killdown.ok | Turn off now | kill-switch-off-while-down | |
| dlg.file.title | Replace {old file}? | replace-file | |
| dlg.file.titlehidden | Replace your WireGuard file? | old name unknown | New |
| dlg.file.text | The VPN reconnects with {new file} and the old file is deleted from the NAS. Your choice of apps stays the same. | replace-file | M: "... Your apps stay the same. They may lose internet access for a few seconds." |
| dlg.file.on | Your apps have no internet access until the VPN is connected. | kill switch on | same |
| dlg.file.off | Your apps may use your home connection until the VPN is connected. | kill switch off | New |
| dlg.file.ok | Replace file | replace-file | |
| dlg.cancel | Cancel | all | |

## 4. Errors by code

The API should send a code beside the sentence, so that the window never compares sentences. The shape is always: what happened, then what to do. The text of a Go error is never shown, it goes to the log only.

{provider} is "NordVPN", or "your VPN provider" with a file.

| Code | Go today | Final text | Replaces |
| --- | --- | --- | --- |
| bad_credentials, in a form | `ErrBadCredentials` | NordVPN did not accept this token. Check it or create a new one. | "The provider refused these credentials." |
| bad_credentials, in the banner | same | NordVPN refused your token. Update it to connect again. | "The provider refused your sign-in. Disconnect and sign in again." |
| rate_limited | `ErrRateLimited` | NordVPN received too many requests. Try again in {duration}. Without a duration: Try again in a few minutes. | "The provider asks to wait. Try again in a few minutes.", "The provider asks to wait before the next connection." |
| provider_unreachable | `ErrProviderDown`, NordVPN | Can't reach NordVPN. Check the internet connection of your NAS. | "Cannot reach the provider. Check the NAS's internet connection.", "Cannot reach the provider."; M: "Can't reach NordVPN." |
| file_server_notfound | `ErrProviderDown`, file | Can't find the server of your WireGuard file. Check the internet connection of your NAS, or replace the file. | same sentences |
| no_server | `ErrNoServer` | No server is available in {place}. Choose another location. | "No server available there. Pick another location." |
| no_server, any country | same | No server is available now. App VPN keeps trying. | same |
| no_answer | `errNoHandshake`, NordVPN | The VPN server does not answer. App VPN keeps trying. | "The VPN server does not answer." |
| no_answer, file | same | The VPN server does not answer. If it lasts, download a new file from your provider and replace this one. | same |
| vpn_lost | `errTunnelLost` | The VPN connection was lost. App VPN keeps trying. | "The tunnel was lost." |
| vpn_failed | any other connection error | The VPN could not start. App VPN keeps trying. If it lasts, download the diagnostics in Settings. | "The tunnel could not start." |
| nord_key | `ErrInvalidWireGuard`, NordVPN | NordVPN did not send a key for this account. Check your subscription in your Nord Account, then try again. | "This WireGuard file can't be used: ..." (wrong, there is no file) |
| tunnel_kept | `ErrTunnelKept` | The first sentence of the cause, then: Your current connection is kept. | "The current connection is kept." |
| rules_failed | `ErrRulesFailed`, `rulesFailed` signed in | The protection could not be applied, your apps may be exposed. App VPN keeps trying. If it lasts, restart App VPN from the App Center. | "The change is saved, but the protection rules could not be applied. App VPN keeps trying." |
| rules_failed, after a change | same | Your change is saved. Then the sentence above. | same |
| rules_remain | `ErrRulesRemain`, `rulesFailed` signed out | You are signed out, but some apps may stay blocked. App VPN keeps trying to unblock them. | "Signed out, but some protection rules could not be removed: apps may stay blocked. App VPN keeps trying.", "The protection rules could not be removed. ..." |
| settings_lost | `ErrConfigUnreadable` | Your settings could not be read. Sign in again, then choose your apps again. | "The saved settings could not be read. Sign in again, then select your apps again." |
| signin_first | `ErrSignInFirst` | Your settings could not be read. Sign in again first. | "Something went wrong: the saved settings cannot be read: sign in first" |
| save_failed | "save settings: ..." | Your change could not be saved. Check the free space of your NAS, then try again. | "Something went wrong: save settings: ..." |
| unknown_app | `ErrUnknownApp` | This app is no longer installed. Reload the window. | "This app is not installed." |
| docker_app | `ErrDockerApp` | Docker apps can't use the VPN yet. Choose another app. | "Apps that run in Docker cannot use the VPN yet." |
| bad_location | `ErrBadLocation` | This location does not exist. Choose another one. | "Unknown location." |
| unknown_provider | `ErrUnknownProvider` | This provider is not supported. Choose NordVPN or a WireGuard file. | "This provider is not supported yet." |
| not_admin | `errNotFromFygoOS` | Open App VPN from the FygoOS desktop, as an admin. | |
| bad_request | "Bad request.", `errNoRequestedWith` | App VPN did not understand this request. Reload the window, then try again. | "Bad request.", "Missing X-Requested-With header." |
| unknown | default | Something went wrong. Try again. If it happens again, download the diagnostics in Settings. | "Something went wrong: " and the Go error, "Request failed." |

### WireGuard file

All are shown under the file, in the sign-in form and in the Replace file dialog. Today the window gets, for example, "This WireGuard file can't be used: no PrivateKey: invalid WireGuard configuration."

| Code | Cause | Final text |
| --- | --- | --- |
| file_too_large | more than 32 KB | This file is too large for a WireGuard file. Choose another one. |
| file_not_wireguard | no `[Interface]` and no `[Peer]` | This is not a WireGuard file. Choose a .conf file from your provider. |
| file_no_key | no PrivateKey | This file has no private key. Download it again from your provider. |
| file_bad_key | a key can't be read | A key in this file is not valid. Download it again from your provider. |
| file_no_address | no IPv4 Address | This file has no IPv4 address. Ask your provider for a file with IPv4. |
| file_bad_address | Address or DNS refused | An address in this file is not valid. Download it again from your provider. |
| file_no_peer | no peer PublicKey | This file has no server key. Download it again from your provider. |
| file_no_server | no Endpoint | This file has no server address. Download it again from your provider. |
| file_bad_server | Endpoint without a valid port | The server address in this file is not valid. Download it again from your provider. |
| file_server_ipv6 | Endpoint in IPv6 | The server of this file uses IPv6, which App VPN can't use. Ask your provider for a server with IPv4. |
| file_many_servers | more than one peer | This file has more than one server. Use a file with one server. |
| file_unreadable | the browser can't read it | This file could not be read. Choose it again. |

Once signed in, a file that can't be used shows the same sentence in the banner, with the button "Replace file". It replaces "The WireGuard file can't be used. Disconnect and choose another one."

## 5. Texts that must be true

| Text | May be shown only when |
| --- | --- |
| Protected | `connected`, `rulesFailed` false, the last request worked, and the last leak test found no leak |
| Apps blocked, "no internet access" | not `connected`, `killSwitch` true, `rulesFailed` false. The apps still reach the local network: never write "no network" |
| Apps exposed, "{n} apps use your home connection" | `error` state, `killSwitch` false. While `connecting`, write "may use" |
| {n} apps | Chosen apps that run now, on Overview and Apps. In dialogs and "Settings", all chosen apps plus the ones to choose again, since stopped apps will start one day |
| Reconnecting | This window has seen `connected` before. The API does not say it, otherwise write "Connecting" |
| Connecting to {place} | The country name is known: `status.country`, or the loaded country list. The state gives only the code of the chosen country |
| "for a few seconds" | Never. One attempt tries up to 3 servers, 15 s each, then waits 30 s or more |
| "Nothing leaks" | Never. "No leak found" needs a leak test with `noLeak` |
| No leak found, with "has no internet access while the VPN is down" | `noLeak` true, no `ip`, `dns` false |
| No leak at the last test | A result from before the VPN went down. The server clears it when it reconnects, so the window has to keep it, or this text is never seen |
| IP address leak found | `homeIP` |
| DNS leak found | `dnsLeak` |
| IPv6 leak found | `ipv6` true and `ipv6Blocked` true |
| IPv6 is not blocked | `inconclusive`, `ipv6` true and `ipv6Blocked` false. The mockup `leak-found` shows this case as a leak: the server does not |
| "No leak was seen" | `inconclusive` |
| DNS: Goes through the VPN | `resolver` is not empty |
| DNS: Not confirmed | `dns` true, `resolver` empty, `dnsLeak` false |
| DNS: No answer | `dns` false |
| IPv6: Blocked | `ipv6` false and `ipv6Blocked` true. With the option off, write "Not available": the home connection may have no IPv6 |
| Exposed chips after a leak | One app is tested. The others follow the same rules, so all chosen running apps get the chip, but the sentence names only the tested app |
| Testing with {app} | The API gives the app only at the end of the test. Until it does, write "Testing… This takes up to 40 s." |
| Next try in {duration} | `retryAt` is in the future |
| App VPN keeps trying | Signed in, in the `error` state. False for a sign-in that failed: nothing is saved |
| Trying again in {duration}, on the sign-in form | A timer of the window really does it. Not for a refused token |
| Your current token is still in use | The update was refused, and the state is still signed in |
| Your current connection is not affected | `connected` |
| Your current connection is kept | The answer is `tunnel_kept` |
| Token ending in {last4} | The API sends the 4 characters. It does not today |
| File names | The name is stored. It is not today, and older sign-ins have none |
| Server address of a file | The API sends it. `status.server` has the host while connecting or connected, never the port |
| {n} apps with full access to the NAS | The API sends the count. It does not today |
| App VPN connects by itself when it starts | Always true when signed in. "When the NAS starts" is false if the app was stopped before |
| The report has... | Follow `diagnostics.go`. It has no last handshake today: do not promise it |
| Home IP address removed from the report | Always: other public addresses are replaced too, but the ones of the VPN provider stay |
| Your token is deleted from the NAS | After a sign-out. The token stays valid in the Nord Account: never write "revoked" |
| "will use your home connection", sign-out | `rulesFailed` false afterwards. Otherwise show `rules_remain` |
| VPN connected to {place}, in an event | Never the server name of a file: it is its address |
| It stays on your NAS | True for the file. Never say it of the token: it is sent to NordVPN |

## 6. Fixes found

### Wrong or misleading

1. "Blocked for a few seconds" (location, dialogs): can last longer, and is false with the kill switch off.
2. "Nothing leaks" (overview): not proven without a test, and false when the rules failed.
3. "It may be a short network problem" (overview): the test can also stay inconclusive because of the DNS server.
4. "2 apps are offline" (overview): they still reach the local network.
5. "IPv6 leak found" with the option off (overview): the server says "inconclusive".
6. "3 of 6 apps use the VPN" (apps) while the VPN is down.
7. "Last handshake" in the report (settings): not there.
8. "NAS started" (settings): App VPN only knows that it started itself.
9. "App VPN connects by itself when the NAS starts" (settings).
10. "Disconnect and..." (Go, `app.js`): the button no longer exists.
11. "This WireGuard file can't be used" for a NordVPN account without a key (Go).
12. "Run again" beside "Test again once it is back" (overview): the two contradict each other.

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
