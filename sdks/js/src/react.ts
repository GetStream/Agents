/**
 * React hooks over a session's state, opted into by importing this entry:
 *
 * ```ts
 * import { useAgentChatState, useSessionState, useVoiceState } from "@stream-io/stream-agents/react";
 * ```
 *
 * Its own entry point so `react` is resolved only for an app that asked for it. The hooks are
 * `useStateStore` of `@stream-io/state-store/react-bindings`, which needs
 * `use-sync-external-store` installed and reads a store in the browser only. Each takes a
 * selector declared outside the component or memoised.
 */

import type { StateStore } from "@stream-io/state-store";
import { useStateStore } from "@stream-io/state-store/react-bindings";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import type { AgentChat, AgentChatMessage } from "./agent-chat.js";
import type { Dispatch } from "./dispatch.js";
import type { Session, SessionEvent } from "./session.js";
import type { AgentChatState, DispatchState, SessionState, ToolCall } from "./state-types.js";
import { Tools, type Tool } from "./tools.js";

/** What a selector picks: an object or an array of values, each compared by identity. */
type Selection = Readonly<Record<string, unknown>> | readonly unknown[];

/**
 * What `selector` picks of a session's state, re-rendering only when that changed:
 *
 * ```tsx
 * const shown = ({ turns, activity }: SessionState) => ({ turns, activity });
 *
 * function Transcript({ session }: { session: Session }) {
 *   const { turns, activity } = useSessionState(session, shown);
 * }
 * ```
 */
export function useSessionState<O extends Selection>(session: Session, selector: (state: SessionState) => O): O {
  return useStateStore(session.state, selector);
}

/**
 * What `selector` picks of a dispatch worker's state, re-rendering only when that changed:
 * where its connection is, the id the router gave it, and how much it is handling.
 */
export function useDispatchState<O extends Selection>(dispatch: Dispatch, selector: (state: DispatchState) => O): O {
  return useStateStore(dispatch.state, selector);
}

/**
 * What `selector` picks of a call's state (`VoiceState`, from the `/video` entry), re-rendering
 * only when that changed: the call, what the agent is doing, and whether this device's
 * microphone and camera are on. Typed by the voice session it is given, so this entry's types
 * need no `@stream-io/video-client`.
 */
export function useVoiceState<S extends Record<string, unknown>, O extends Selection>(
  voice: { readonly state: StateStore<S> },
  selector: (state: S) => O,
): O {
  return useStateStore(voice.state, selector);
}

/**
 * What `selector` picks of a written conversation's state, re-rendering only when that changed:
 * its messages, each reply's thinking, what the agent is doing.
 */
export function useAgentChatState<M extends AgentChatMessage, O extends Selection>(
  chat: { readonly state: StateStore<AgentChatState<M>> },
  selector: (state: AgentChatState<M>) => O,
): O {
  return useStateStore(chat.state, selector);
}

/**
 * What `selector` picks of the state of the session a written conversation is held in,
 * re-rendering only when that changed, or undefined while it has none. It moves to the next
 * session when the conversation does, as after a drop the first did not come back from: for a
 * connection banner beside the AI components.
 *
 * ```tsx
 * const connected = ({ connection }: SessionState) => ({ connection });
 * const shown = useAgentChatSessionState(chat, connected);
 * ```
 */
export function useAgentChatSessionState<M extends AgentChatMessage, O extends Selection>(
  chat: AgentChat<M>,
  selector: (state: SessionState) => O,
): O | undefined {
  const { session } = useStateStore(chat.state, heldIn);
  return useStateStore(session?.state, selector);
}

/** The session a written conversation is held in. */
const heldIn = ({ session }: { session: Session | undefined }) => ({ session });

/** One tool call as it was last reported, or undefined before the session said anything of it. */
export function useToolCall(session: Session, id: string): ToolCall | undefined {
  const selector = useCallback((state: SessionState) => [state.toolCalls.get(id)] as const, [id]);
  return useSessionState(session, selector)[0];
}

/**
 * The tool calls one agent turn made, in the order they started, re-rendering as one of them
 * changes: the ones to show under that turn's message.
 */
export function useTurnToolCalls(session: Session, turnId: string): readonly ToolCall[] {
  const selector = useMemo(() => {
    let from: SessionState["toolCalls"] | undefined;
    let calls: readonly ToolCall[] = [];
    return (state: SessionState): readonly ToolCall[] => {
      // Asked on every change of the state, a delta of a reply included: only a change of
      // the calls is worth going through them for.
      if (state.toolCalls !== from) {
        from = state.toolCalls;
        calls = [...from.values()].filter((call) => call.turn_id === turnId);
      }
      return calls;
    };
  }, [turnId]);
  return useSessionState(session, selector);
}

/**
 * Calls `handler` with every event of `kind` while the component is mounted. The latest
 * `handler` is the one called, so it need not be memoised.
 */
export function useSessionEvent(session: Session, kind: string, handler: (event: SessionEvent) => void): void {
  const latest = useRef(handler);
  latest.current = handler;
  useEffect(() => session.on(kind, (event) => latest.current(event)), [session, kind]);
}

/**
 * Offers `tool` to the session's agent while the component is mounted, with `addTools`, and
 * withdraws it with `removeTool` on unmount or when `session` or `tool.name` changes. What the
 * model is told of it is read once per session and name; the latest `run` is the one called,
 * so a re-render with new state does not offer it again. Answers why the last add or removal
 * failed, such as the 409 for a name the session already has, or undefined once one after it
 * worked: a failure that was put right is not still shown.
 */
export function useTool<In>(session: Session | undefined, tool: Tool<In>): Error | undefined {
  const latest = useRef(tool);
  latest.current = tool;
  const queue = useRef(Promise.resolve());
  const [failure, setFailure] = useState<Error>();
  useEffect(() => {
    if (!session) {
      // What failed was on a session that is no longer the one given.
      setFailure(undefined);
      return undefined;
    }
    return offerTool(session, latest, queue, setFailure);
  }, [session, tool.name]);
  return failure;
}

/**
 * @internal What `useTool` does when it mounts, returning what it does when it unmounts. Each
 * change waits in `queue` for the one before, so a tool is withdrawn only once it was added:
 * withdrawn after a refused add, it would be the session's own of the same name that went.
 * `reported` is told each outcome: the error, or undefined for one that worked.
 */
export function offerTool<In>(
  session: Session,
  latest: { readonly current: Tool<In> },
  queue: { current: Promise<void> },
  reported: (failure: Error | undefined) => void,
): () => void {
  const { name } = latest.current;
  const report = (cause: unknown): void => reported(cause instanceof Error ? cause : new Error(String(cause)));
  const added = queue.current
    .then(() =>
      session.addTools(
        new Tools().register<In>({ ...latest.current, run: (input, context) => latest.current.run(input, context) }),
      ),
    )
    .then(
      () => {
        reported(undefined);
        return true;
      },
      (cause: unknown) => {
        report(cause);
        return false;
      },
    );
  queue.current = added.then(() => undefined);
  return () => {
    queue.current = added
      .then(async (offered) => {
        if (offered) {
          await session.removeTool(name);
          reported(undefined);
        }
      })
      .catch(report);
  };
}
