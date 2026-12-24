// Session rules, opened from REAPER Studio's page. It is the page a song's
// pop-up shows under Edit rules, on its own: no song, no proposal, no REAPER.
import { createWorkspaceSurfaceSDK } from "../project-tidy/workspace-surface-sdk.js";
import { createRulesPage } from "../project-tidy/rules-page.js";
import { STUDIO_OPERATIONS, startSession } from "./session.js";

const sdk = createWorkspaceSurfaceSDK();
const page = createRulesPage({
  root: document.querySelector("[data-rules-screen]"),
  sdk,
  operations: STUDIO_OPERATIONS,
  sampleNote: "Sample tracks, laid out by the rules on this page.",
});

startSession({ sdk, page });
