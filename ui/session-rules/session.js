export const STUDIO_OPERATIONS = Object.freeze({
  read: "studio.rules.read",
  preview: "studio.rules.preview",
  save: "studio.rules.save",
});

// Ori ends a pop-up's session after 15 minutes without a request, and changes
// that are not saved could then never be. A song's pop-up polls; this one has
// nothing to poll, so it asks for the rules now and then and ignores the answer.
export const KEEP_OPEN_MS = 5 * 60 * 1000;

export function startSession({ sdk, page, timers = globalThis }) {
  let timer = null;
  const stop = () => timers.clearInterval(timer);
  sdk.on("ready", () => {
    stop();
    timer = timers.setInterval(() => {
      sdk.invoke(STUDIO_OPERATIONS.read, {}).catch(() => {});
    }, KEEP_OPEN_MS);
    void page.open();
  });
  sdk.on("invalidated", stop);
}
