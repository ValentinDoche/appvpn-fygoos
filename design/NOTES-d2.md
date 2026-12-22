# Notes: sign in, Settings, dialogs

New styles are in `d2.css`, component list at its top. Load it after `base.css`, then merge it into `app.css`. Sizes come from the canvas components, see `README.md`.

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
- Step 2 opens with focus on the token field or the file input. After an error, focus goes back there.
- The form has `novalidate`: Enter and the button show the same error.
- Clear the error when the user types or chooses another file.
- A refused token stays in the field, so a bad paste can be fixed.
- "Trying again in a minute" is a promise: a timer must do it. "Try again" does it now.
- File input: class `.sr`, never `hidden`. The `<label class="drop">` handles click and keyboard. Add `dragover`, `dragleave` and `drop` on it, class `over` while a file is above it, and `preventDefault()` on the window so a missed drop does not open the file in the frame.
- Other file errors, same place and style: "This file is too large for a WireGuard configuration.", "This file has no server address. Download it again from your provider.", "This file has more than one server. Use a file with one server.", "This is not a WireGuard file. Choose a .conf file."

**Settings**
- The API must send only the last 4 characters of the token, never the token. For a view-only user it sends neither the 4 characters nor the file name.
- While the kill switch is on, show IPv6 as on and disabled, but keep the saved `blockIPv6` value for when the kill switch goes off.
- Turning the kill switch on is immediate. Turning it off opens the dialog, and the switch moves only after the confirmation.
- While the token is being updated, the form replaces the provider line of the Account card. With both, the page is taller than the window.
- "Save" checks the new token before replacing the old one. If it is refused, the old one stays in use.
- "Copy diagnostics": `navigator.clipboard` needs HTTPS and is missing when FygoOS is opened over plain HTTP. Fall back to a hidden textarea and `execCommand("copy")`. If that fails too: "Can't copy here. Use Download diagnostics." "Copied" shows for 3 seconds.
- Events are written on the NAS without IP address, token or key. When there is none: "No events yet."
- Links open in a new tab (`target="_blank" rel="noopener noreferrer"`).

**Dialogs**
- Focus starts on Cancel. Tab stays inside. Escape and a click on the dimmed area cancel. Focus returns to the control that opened the dialog.
- While the action runs, both buttons are disabled. An error stays in the dialog, as a `.notice` above the buttons.
- Count: "1 app" / "2 apps". With no app selected, sign out says only "Your token is deleted."
- With more than 3 apps, list 3 names then "and 2 more".
- If the kill switch is off, "Turn off" does not exist. If the VPN drops while the kill switch dialog is open, switch it to the "VPN is down" text.

## For the lead to decide

1. **Pause: no confirmation.** If pausing always keeps the apps blocked, nothing leaks and Resume undoes it in one click. A dialog there would teach people to click through the ones that matter. If Pause ever lets apps use the home connection, it needs one: "Pause the VPN? 2 apps will use your home connection until you resume."
2. **WireGuard button: "Use this file"** instead of "Sign in", because nobody signs in to a file.
3. **"these apps" in the Settings switches.** I kept the requested text, but no app is listed on this page. "the apps that use it" would be clearer.
4. **Signing out removes the kill switch rules**, so apps go to the home connection at once. The dialog says so. Blocking them until the next sign in would be safer, but it is a product choice.
5. **"More providers later"** is a small promise. It can go without changing the layout.
6. **View only** keeps Repository and Release notes clickable, since they change nothing and show nothing private.

## Added to the brief

`provider-view-only` (the app has this case today), `wg-error-empty`, `update-token-rejected`, `sign-out-file`.
The dialogs sit on a dimmed Settings page, where they are opened from. The dimmed page is `inert`.
Ids have a suffix per state only because all states share one page.
