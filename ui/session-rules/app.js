// Session rules, opened from REAPER Studio's page. It is the page a song's
// pop-up shows under Edit rules, on its own: no song, no proposal, no REAPER.
import { createWorkspaceSurfaceSDK } from "../project-tidy/workspace-surface-sdk.js";
import { createRulesPage } from "../project-tidy/rules-page.js";

const sdk = createWorkspaceSurfaceSDK();
const page = createRulesPage({
  root: document.querySelector("[data-rules-screen]"),
  sdk,
  operations: {
    read: "studio.rules.read",
    preview: "studio.rules.preview",
    save: "studio.rules.save",
  },
  sampleNote: "Sample tracks, laid out by the rules on this page.",
});

sdk.on("ready", () => void page.open());
