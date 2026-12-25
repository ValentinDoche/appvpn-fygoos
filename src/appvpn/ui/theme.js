// Dark or light: as FygoOS (same origin through the gateway), else as the browser.
// Not a module: index.html runs it before anything is painted. A module runs
// later, and a dark window would open with a white flash.
{
  const media = matchMedia("(prefers-color-scheme: dark)");
  let desktop = null;
  try {
    if (parent !== window) desktop = parent.document.body;
  } catch { /* not in a FygoOS window */ }
  const apply = () => document.documentElement.classList.toggle("dark",
    desktop ? desktop.getAttribute("theme-mode") === "dark" : media.matches);
  apply();
  if (desktop) new MutationObserver(apply).observe(desktop, { attributes: true, attributeFilter: ["theme-mode"] });
  else media.addEventListener("change", apply);
}
