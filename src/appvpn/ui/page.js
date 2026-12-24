// What the pages do to the document itself: the focus and the clipboard.

const COPIED_FOR = 3000;

export const control = (key) => document.querySelector(`[data-key="${key}"]`);

// focusBack gives the focus to key, unless the user moved on meanwhile.
export function focusBack(key, from = []) {
  const now = document.activeElement;
  if (document.hasFocus() && (!now || now === document.body || now.id === "main" || from.includes(now.dataset.key))) control(key)?.focus();
}

// forAWhile keeps value in mine[name] for 3 s, then draws the page again. A
// later one starts its own 3 s.
export function forAWhile(ctx, mine, name, value) {
  mine[name] = value;
  ctx.render();
  setTimeout(() => {
    if (mine[name] !== value) return;
    mine[name] = null;
    ctx.render();
  }, COPIED_FOR);
}

// The clipboard of the browser needs HTTPS, and FygoOS is often opened without.
export async function toClipboard(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const focused = document.activeElement, area = document.createElement("textarea");
    Object.assign(area, { value: text, className: "sr", readOnly: true });
    document.body.append(area);
    try {
      area.select();
      return document.execCommand("copy");
    } catch {
      return false;
    } finally {
      area.remove();
      focused?.focus({ preventScroll: true });
    }
  }
}
