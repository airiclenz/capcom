// Briefs OMP (oh-my-pi) with `capcom prime` when a session starts, is switched, branched or cleared,
// and after a compaction. Written by `capcom init --omp-hooks`.
import type { ExtensionAPI, ExtensionContext } from "@oh-my-pi/pi-coding-agent";

const PRIME_TIMEOUT_MS = 10_000;

export default function capcomPrime(pi: ExtensionAPI): void {
  // The session events only mark the briefing as due: a message sent from them can be overwritten
  // when OMP then replaces the history, or can start a turn nobody asked for.
  let isDue = true;
  // OMP may prepare one prompt several times and keep only the last answer, so a briefing handed to
  // before_agent_start stays due until the turn starts.
  let isOffered = false;

  const markDue = (): void => {
    isDue = true;
    isOffered = false;
  };

  const readBriefing = async (ctx: ExtensionContext) => {
    try {
      const result = await pi.exec("capcom", ["prime"], { cwd: ctx.cwd, timeout: PRIME_TIMEOUT_MS });
      if (result.code !== 0) {
        throw new Error(result.stderr.trim() || (result.killed ? "timed out" : `exit code ${result.code}`));
      }
      return { customType: "capcom-prime", content: result.stdout, display: false };
    } catch (error) {
      const reason = error instanceof Error ? error.message : String(error);
      ctx.ui.notify(`capcom prime failed: ${reason}`, "warning");
      return undefined;
    }
  };

  pi.on("session_start", markDue);
  pi.on("session_switch", markDue);
  pi.on("session_branch", markDue);
  pi.on("session_tree", markDue);
  pi.on("session_clear", markDue);
  pi.on("session_compact", markDue);

  pi.on("before_agent_start", async (_event, ctx) => {
    if (!isDue || ctx.agent.kind === "sub") {
      return undefined;
    }
    const message = await readBriefing(ctx);
    if (!message) {
      isDue = false;
      return undefined;
    }
    isOffered = true;
    return { message };
  });

  pi.on("turn_start", () => {
    if (isOffered) {
      isDue = false;
      isOffered = false;
    }
  });

  // A compaction in the middle of a run has no next prompt to wait for. After a tool result the run
  // always goes on, so "aside" adds the briefing to its next request and starts no turn.
  pi.on("tool_result", async (_event, ctx) => {
    if (!isDue || isOffered || ctx.agent.kind === "sub") {
      return;
    }
    isDue = false;
    const message = await readBriefing(ctx);
    if (message) {
      pi.sendMessage(message, { deliverAs: "aside" });
    }
  });
}
