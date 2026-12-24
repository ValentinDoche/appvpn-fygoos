# Notes: sign in, Settings, dialogs

Texts: `COPY.md` wins over this file and over the pages. Styles are in `d2.css`, loaded after `base.css`, which holds the tokens and the shared parts. Merge both into `app.css`. The design system is in `README.md`.

## Settings in the sidebar (every page)

Last nav item, after Apps: `href="#settings"`, `aria-label="Settings"`, `title="Settings"`.

```html
<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M10.4 5.6L10.6 3.1L13.4 3.1L13.6 5.6L15.4 6.3L17.3 4.7L19.3 6.7L17.7 8.6L18.4 10.4L20.9 10.6L20.9 13.4L18.4 13.6L17.7 15.4L19.3 17.3L17.3 19.3L15.4 17.7L13.6 18.4L13.4 20.9L10.6 20.9L10.4 18.4L8.6 17.7L6.7 19.3L4.7 17.3L6.3 15.4L5.6 13.6L3.1 13.4L3.1 10.6L5.6 10.4L6.3 8.6L4.7 6.7L6.7 4.7L8.6 6.3zM12 9.2a2.8 2.8 0 1 0 0 5.6 2.8 2.8 0 0 0 0-5.6z"></path></svg>
```

`page()` in `app.js` must accept `settings`. The kill switch and IPv6 rows move from Apps to Settings.

## For developers

**The 2-second refresh.** `render()` replaces the whole of `#app`. Three things break if nothing changes:
- A dialog inside `#app` would be destroyed. Put it in its own node next to `#app`, and set `inert` on `#app` while it is open. A native `<dialog>` with `showModal()` also works and gives the focus trap and Escape for free.
- Focus is lost on buttons, switches and the file input (today only text inputs are protected). Restore focus after a render.
- `aria-live="polite"` on `#app` makes screen readers read the page again. Remove it. The errors and the "copied" status have their own live roles.

**Sign in**
- Provider tiles: 140 px squares in a `<ul>`, a logo (40 px, `mark()` of `logos.js`) above the name. They wrap and never grow with the window. `.choices` is not in the 860 px rule any more.
- A usable tile is a `<button>`. A "Soon" tile is a `<div>`, not a disabled button: nothing to press, so no focus and no hover. It is quieter by its colours (`--muted`, `--line`, no card background), never by its opacity.
- The logos have the colours of their brands, those of `logos.js`, made for a white background. In dark each has a white plate, the same for all, or the dark red of WireGuard would not be seen. The light ones (Proton VPN, Surfshark, the disc of CyberGhost) are under 3 on white: the name beside always says the same.
- A "Soon" tile has its logo in grey. In dark its white plate is dimmed too, with the letters of a provider without a logo.
- The same logo, at 32 px, is beside the title in step 2, in the Account card of Settings and in the file card of Location. A provider without a logo has its letters, at the same size.
- Step 2 opens with focus on the token field, the username or the file input. After an error, focus goes back there: with a login, to the password, unless the username is missing.
- Username: `autocomplete="off"`. Password, token and private key: `new-password`. No `name`. The window has the address of FygoOS, and a browser would fill in the account of the NAS.
- The form has `novalidate`: Enter and the button show the same error.
- Clear the error when the user types or chooses another file.
- A refused token stays in the field, so a bad paste can be fixed.
- Nothing tries a token again by itself. The user presses "Try again".
- File input: class `.sr`, never `hidden`. The `<label class="drop">` handles click and keyboard. Add `dragover`, `dragleave` and `drop` on it, class `over` while a file is above it, and `preventDefault()` on the window so a missed drop does not open the file in the frame.
- Other file errors, same place and style: `COPY.md`, section 4.

**Settings**
- The API must send only the last 4 characters of the token, never the token. A sign-in from before 0.4.0 has no file name.
- While the kill switch is on, show IPv6 as on and disabled, but keep the saved `blockIPv6` value for when the kill switch goes off.
- Turning the kill switch on is immediate. Turning it off opens the dialog, and the switch moves only after the confirmation.
- While the token or the password is being updated, the form replaces the provider line of the Account card. One thing to do at a time.
- "Save" checks the new token before replacing the old one. If it is refused, the old one stays in use.
- "Copy diagnostics": `navigator.clipboard` needs HTTPS and is missing when FygoOS is opened over plain HTTP. Fall back to a hidden textarea and `execCommand("copy")`. If that fails too: "Can't copy here. Use Download diagnostics." "Copied" shows for 3 seconds.
- No list of events in 0.4.0. The texts are in the appendix of `COPY.md` for later.
- Links open in a new tab (`target="_blank" rel="noopener noreferrer"`).

**Dialogs**
- Focus starts on Cancel. Tab stays inside. Escape and a click on the dimmed area cancel. Focus returns to the control that opened the dialog.
- While the action runs, both buttons are disabled. An error stays in the dialog, as a `.notice` above the buttons.
- Count and list every chosen app, stopped ones too: they will start one day. Only "exposes {n} apps now" counts the ones that run. "1 app", "3 apps". With no chosen app, use the `textnone` texts of `COPY.md`.
- With more than 3 apps, list 3 names then "and 2 more".
- If the VPN drops while the kill switch dialog is open, switch it to the "VPN is down" text.

## Decided

- No Pause, so no dialog for it.
- Admins only. A user who is not an admin sees `signin.html#state=not-admin`, whatever the page.
- The button for a file is "Use this file": nobody signs in to a file.
- Signing out removes the kill switch rules, so the apps go to the home connection at once. The dialog says so.

## About the pages

The dialogs sit on a dimmed Settings page, where they are opened from. The dimmed page is `inert`.
Ids have a suffix per state only because all states share one page.
