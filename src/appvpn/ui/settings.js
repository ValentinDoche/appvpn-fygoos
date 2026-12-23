// Settings: account, protection, diagnostics and about.
import { header } from "./parts.js";

export const settings = {
  title: "Settings",
  init: () => ({}),
  render: () => header("Settings") + '<div class="content"></div>',
  on: {}
};
