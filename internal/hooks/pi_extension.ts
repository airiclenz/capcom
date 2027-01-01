// Briefs pi with `capcom prime` when a session starts, is switched or forked, when its tree is
// navigated, and after a compaction. Written by `capcom init --pi-hooks`.
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

const PRIME_TIMEOUT_MS = 10_000;
const BRIEFING_TYPE = "capcom-prime";

export default function capcomPrime(pi: ExtensionAPI): void {
  // The session events only mark the briefing as due; the next prompt or tool result hands it over,
  // so no event starts a turn nobody asked for.
  let isDue = false;

  const markDue = (): void => {
    isDue = true;
  };

  const hasBriefing = (ctx: ExtensionContext): boolean =>
    ctx.sessionManager
      .buildContextEntries()
      .some((entry) => entry.type === "custom_message" && entry.customType === BRIEFING_TYPE);

  const takeBriefing = async (ctx: ExtensionContext) => {
    isDue = false;
    try {
      const result = await pi.exec("capcom", ["prime"], { cwd: ctx.cwd, timeout: PRIME_TIMEOUT_MS });
      if (result.code !== 0) {
        throw new Error(result.stderr.trim() || (result.killed ? "timed out" : `exit code ${result.code}`));
      }
      return { customType: BRIEFING_TYPE, content: result.stdout, display: false };
    } catch (error) {
      const reason = error instanceof Error ? error.message : String(error);
      ctx.ui.notify(`capcom prime failed: ${reason}`, "warning");
      return undefined;
    }
  };

  // pi loads a new instance of this module on /reload, which forgets whether a briefing was still
  // due. The context tells: it holds a briefing unless none was delivered since the last compaction.
  pi.on("session_start", (event, ctx) => {
    if (event.reason !== "reload" || !hasBriefing(ctx)) {
      markDue();
    }
  });
  pi.on("session_tree", markDue);
  pi.on("session_compact", markDue);

  pi.on("before_agent_start", async (_event, ctx) => {
    if (!isDue) {
      return undefined;
    }
    const message = await takeBriefing(ctx);
    return message && { message };
  });

  // A compaction in the middle of a run has no next prompt to wait for. "steer" delivers the
  // briefing after the running tools, before the next request.
  pi.on("tool_result", async (_event, ctx) => {
    if (!isDue) {
      return;
    }
    const message = await takeBriefing(ctx);
    if (message) {
      pi.sendMessage(message, { deliverAs: "steer" });
    }
  });
}
