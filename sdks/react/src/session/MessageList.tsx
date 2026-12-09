import type { AgentSessionState, AgentSessionStateValue, AIMessage } from "@stream-io/stream-agents/chat";
import { isAnswering, useIsomorphicLayoutEffect, useStateStore } from "@stream-io/stream-agents/react";
import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";

import { aiUIDocumentOf } from "../generative-ui/AIUIDocument.js";
import type { AIUIHost } from "../generative-ui/AIUIHost.js";
import { AIUIGenerated, useAIUIHostRefresh } from "../generative-ui/AIUIView.js";
import { IconArrowDown, IconLoading } from "../icons.js";
import { cx, prefersReducedMotion } from "../internal/utils.js";
import { AIThinkingView } from "../reasoning/StreamingReasoningView.js";
import { AIThinkingClock, AIThinkingTurnContext } from "../reasoning/thinkingClock.js";
import { useAgentStrings } from "../strings.js";
import {
  type AgentSessionComponentFactory,
  type AIReplyActions,
  type BranchSwitch,
  ComponentFactoryProvider,
  useComponentFactory,
} from "./AgentSessionComponentFactory.js";
import {
  AIPendingMessageTracker,
  type MessageListEntry,
  type MessageListTurn,
  turnsOf,
  uiPartOf,
} from "./entries.js";

/**
 * What a `MessageList` offers the person to do with its messages, besides copying and sharing
 * replies: write a reply again, rate replies (kept on this device), and edit their questions.
 * Each is offered only where the state says it can be done, and never while the agent answers.
 */
export type MessageListAction = "regenerate" | "rate" | "edit";

/** The actions a `MessageList` offers: none by default. `["regenerate", "rate", "edit"]` for all. */
export type MessageListActions = readonly MessageListAction[];

export type MessageListProps = {
  readonly state: AgentSessionState;
  /**
   * Shows the UI the agent writes for its replies in place of their text, with the renderers of
   * the formats it writes. Keep one host per conversation, for as long as it shows.
   */
  readonly ui?: AIUIHost | undefined;
  /** What the person can do with the messages: none by default. */
  readonly actions?: MessageListActions | undefined;
  /** Whether passive tool call rows show. Approvals and sign-ins show either way. True by default. */
  readonly showToolCalls?: boolean | undefined;
  /** The slots to change, over those of the `AgentSessionView` around it. */
  readonly componentFactory?: Partial<AgentSessionComponentFactory> | undefined;
  /**
   * Room left under the latest turn, in pixels, for a composer floating over the bottom of the
   * list. A new question pins to the top of what is visible above it.
   */
  readonly bottomInset?: number | undefined;
  readonly className?: string | undefined;
};

// How far from the end still counts as at the end, in pixels.
const END_SLACK = 32;
// How long the spinner above the turns stays in view before older messages load, so a list
// that opens at its end does not load for the frame its start shows.
const LOAD_OLDER_DELAY_MS = 300;

const NO_ACTIONS: MessageListActions = Object.freeze([]);

const listShown = ({ hasOlderMessages, isSwitchingBranch, messages, ratings, status }: AgentSessionStateValue) => ({
  hasOlderMessages,
  isSwitchingBranch,
  messages,
  ratings,
  status,
});

// The turn's first round of thinking, which takes over the seconds the turn was seen thinking.
const firstStepOf = (turn: MessageListTurn | undefined) => {
  for (const { message } of turn?.entries ?? []) {
    if (!message || message.role === "user") {
      continue;
    }
    const step = message.parts.find((part) => part.type === "reasoning");
    if (step) {
      return step.id;
    }
  }
  return undefined;
};

const scrollScroller = (scroller: HTMLElement, top: number, smooth: boolean) => {
  if (typeof scroller.scrollTo !== "function") {
    scroller.scrollTop = top;
    return;
  }
  scroller.scrollTo({ behavior: smooth && !prefersReducedMotion() ? "smooth" : "auto", top });
};

type Offers = {
  readonly state: AgentSessionState;
  readonly actions: MessageListActions;
  readonly busy: boolean;
  readonly ratings: AgentSessionStateValue["ratings"];
};

// The ‹ i/n › switcher of a message with several versions of the kind `of`. Its arrows are left
// out at their ends, and while the agent answers or another version is on its way.
const branchOf = ({ busy, state }: Offers, message: AIMessage, of: "reply" | "question"): BranchSwitch | undefined => {
  const { branch } = message;
  if (branch?.of !== of || !(branch.count > 1)) {
    return undefined;
  }
  return {
    count: branch.count,
    index: branch.index,
    onNext: !busy && branch.index < branch.count ? () => state.switchBranch(message, "next") : undefined,
    onPrevious: !busy && branch.index > 1 ? () => state.switchBranch(message, "previous") : undefined,
  };
};

// What the person can do with a finished reply: rate it, write it again, and switch between its versions.
const replyActionsOf = (offers: Offers, reply: AIMessage): AIReplyActions | undefined => {
  const { actions, busy, ratings, state } = offers;
  const branch = branchOf(offers, reply, "reply");
  const onRate = actions.includes("rate") ? (rating: "positive" | "negative" | null) => state.rate(reply, rating) : undefined;
  const onRegenerate =
    actions.includes("regenerate") && !busy && state.canRegenerate(reply) ? () => state.regenerate(reply) : undefined;
  if (!branch && !onRate && !onRegenerate && !actions.length) {
    return undefined;
  }
  return { branch, onRate, onRegenerate, rating: ratings[reply.id] };
};

type EntryViewProps = {
  readonly entry: MessageListEntry;
  readonly offers: Offers;
  readonly ui: AIUIHost | undefined;
  /** The host's version: what its renderers show changed when it does. */
  readonly uiVersion: unknown;
  readonly showToolCalls: boolean;
};

const sameAttachments = (a: readonly unknown[], b: readonly unknown[]) => a === b || (a.length === 0 && b.length === 0);

// A row draws the same while its message does: the state keeps a message that didn't change the
// same object, so a reply streaming in at the end leaves the rows above it alone.
const sameEntry = ({ entry: a, ...was }: EntryViewProps, { entry: b, ...is }: EntryViewProps) =>
  a.id === b.id &&
  a.message === b.message &&
  a.pending?.message === b.pending?.message &&
  a.isLatestReply === b.isLatestReply &&
  sameAttachments(a.sentAttachments, b.sentAttachments) &&
  was.offers === is.offers &&
  was.ui === is.ui &&
  was.uiVersion === is.uiVersion &&
  was.showToolCalls === is.showToolCalls;

const EntryView = memo(({ entry, offers, showToolCalls, ui }: EntryViewProps) => {
  const { AssistantMessage, ReplyActions, UserMessage } = useComponentFactory();
  const { message, pending } = entry;
  if (!message) {
    return pending ? <UserMessage attachments={pending.attachments} message={pending.message} text={pending.text} /> : null;
  }
  const { busy, state } = offers;
  if (message.role === "user") {
    const canEdit = offers.actions.includes("edit") && !busy && state.canEdit(message);
    return (
      <UserMessage
        attachments={entry.sentAttachments.length ? entry.sentAttachments : message.attachments}
        branch={branchOf(offers, message, "question")}
        message={message}
        onEdit={canEdit ? (text) => state.edit(message, text) : undefined}
        text={message.text}
      />
    );
  }
  // The UI the agent wrote for the reply, when one of the host's renderers shows it: in place of
  // the reply's text, where its parts have it.
  const part = uiPartOf(message);
  const document = part && aiUIDocumentOf(part);
  const content = ui && document ? ui.content(document, message.id) : null;
  const showsUI = !!document && content !== null && content !== undefined;
  const generatedUI = showsUI ? (
    <AIUIGenerated isStreaming={document.isStreaming} onError={(error) => ui?.fail(message.id, error)}>
      {content}
    </AIUIGenerated>
  ) : undefined;
  // A finished reply has its actions under it whether it answers in text or in UI, once written.
  const hasAnswer = message.text !== "" || message.attachments.length > 0 || showsUI;
  const isWritingUI = showsUI && document.isStreaming;
  return (
    <div className="str-agents__message-list__reply">
      <AssistantMessage
        attachments={message.attachments}
        generatedUI={generatedUI}
        isGenerating={message.isGenerating}
        message={message}
        parts={message.parts}
        showToolCalls={showToolCalls}
        state={state}
        text={showsUI ? "" : message.text}
      />
      {!message.isGenerating && hasAnswer && !isWritingUI && (
        <ReplyActions
          actions={replyActionsOf(offers, message)}
          isLatestReply={entry.isLatestReply}
          message={message}
          text={message.text}
        />
      )}
    </div>
  );
}, sameEntry);
EntryView.displayName = "EntryView";

type TurnViewProps = {
  readonly turn: MessageListTurn;
  readonly isLatest: boolean;
  /** Whether the agent thinks under the turn, the latest. */
  readonly thinking: boolean;
  readonly minHeight: number | undefined;
  readonly clock: AIThinkingClock;
  readonly offers: Offers;
  readonly ui: AIUIHost | undefined;
  readonly uiVersion: unknown;
  readonly showToolCalls: boolean;
  readonly register: (id: string, element: HTMLDivElement | null) => void;
};

const TurnView = ({ clock, isLatest, minHeight, offers, register, showToolCalls, thinking, turn, ui, uiVersion }: TurnViewProps) => {
  const { Footer } = useComponentFactory();
  const { id } = turn;
  const firstStepId = firstStepOf(turn);
  // The same while the turn's thinking is, so its views don't draw again for a reply's words.
  const thinkingTurn = useMemo(() => ({ clock, firstStepId, key: id }), [clock, firstStepId, id]);
  const ref = useCallback((element: HTMLDivElement | null) => register(id, element), [id, register]);
  return (
    <div
      className={cx("str-agents__message-list__turn", isLatest && "str-agents__message-list__turn--latest")}
      data-turn-id={id}
      ref={ref}
      style={minHeight === undefined ? undefined : { minHeight }}
    >
      <AIThinkingTurnContext.Provider value={thinkingTurn}>
        {turn.entries.map((entry) => (
          <EntryView entry={entry} key={entry.id} offers={offers} showToolCalls={showToolCalls} ui={ui} uiVersion={uiVersion} />
        ))}
        {isLatest && thinking && <AIThinkingView />}
        {isLatest && <Footer showToolCalls={showToolCalls} state={offers.state} />}
      </AIThinkingTurnContext.Provider>
    </div>
  );
};

/**
 * The conversation, laid out by turn: each of the person's questions starts a turn, with the
 * agent's reply under it.
 *
 * - A new question pins to the top of what is visible, and the reply writes out below it without
 *   moving what is on screen. The latest turn is at least as tall as the list.
 * - It opens at its end; older messages load as the person scrolls to its start, and what is on
 *   screen stays in place as they arrive.
 * - A button scrolls back to the latest message when the end is out of view.
 * - The person's question shows at once, and the agent thinks under it until its reply shows
 *   something. The `Footer` slot follows the latest turn.
 */
export const MessageList = (props: MessageListProps) =>
  props.componentFactory ? (
    <ComponentFactoryProvider componentFactory={props.componentFactory}>
      <MessageListContent {...props} />
    </ComponentFactoryProvider>
  ) : (
    <MessageListContent {...props} />
  );

const MessageListContent = ({
  actions = NO_ACTIONS,
  bottomInset = 0,
  className,
  showToolCalls = true,
  state,
  ui,
}: MessageListProps) => {
  const strings = useAgentStrings();
  const { EmptyView, Footer } = useComponentFactory();
  const { hasOlderMessages, isSwitchingBranch, messages: all, ratings, status } = useStateStore(state.state, listShown);

  const [tracker] = useState(() => new AIPendingMessageTracker());
  const [clock] = useState(() => new AIThinkingClock());

  // Every reply's UI reaches its renderer before any row asks for its view, oldest first, whether
  // or not the row is on screen. The rows show again when the host says what one shows changed.
  const uiVersion = useAIUIHostRefresh(ui);
  ui?.receive(all);
  const canShowUI = useMemo(() => (ui ? ui.canShow.bind(ui) : undefined), [ui]);
  const { entries, pending } = useMemo(() => {
    const { messages, pending } = tracker.split(all);
    return { entries: tracker.entries(messages, pending, canShowUI), pending };
  }, [all, canShowUI, tracker]);
  const busy = isAnswering(status) || isSwitchingBranch;
  const thinking = isAnswering(status) && (entries[entries.length - 1]?.isFromUser ?? !!pending);

  // The rows that started a turn keep starting one, so a turn keeps its key as older messages load.
  const turnStarts = useRef(new Set<string>());
  const turns = useMemo(() => turnsOf(entries, turnStarts.current), [entries]);
  const latest = turns[turns.length - 1];
  const latestHasReplies = (latest?.entries.length ?? 0) > 1;
  const latestHasFirstStep = firstStepOf(latest) !== undefined;
  // Before the views below read it: a turn's thinking starts and ends once.
  useIsomorphicLayoutEffect(() => {
    clock.update(latest?.id, thinking, latestHasReplies, latestHasFirstStep);
  }, [clock, latest?.id, latestHasFirstStep, latestHasReplies, thinking]);

  const offers = useMemo<Offers>(() => ({ actions, busy, ratings, state }), [actions, busy, ratings, state]);

  const scrollerRef = useRef<HTMLDivElement>(null);
  const contentRef = useRef<HTMLDivElement>(null);
  const turnElements = useRef(new Map<string, HTMLDivElement>());
  const registerTurn = useCallback((id: string, element: HTMLDivElement | null) => {
    if (element) {
      turnElements.current.set(id, element);
    } else {
      turnElements.current.delete(id);
    }
  }, []);
  const [height, setHeight] = useState(0);
  const [isEndInView, setIsEndInView] = useState(true);
  const lastTurnIdRef = useRef<string | undefined>(undefined);
  lastTurnIdRef.current = latest?.id;
  const bottomInsetRef = useRef(bottomInset);
  bottomInsetRef.current = bottomInset;

  // The end is where the latest turn's content ends, above a floating composer: not the room the
  // latest turn's minimum height leaves under a short reply.
  const checkEnd = useCallback(() => {
    const scroller = scrollerRef.current;
    if (!scroller) {
      return;
    }
    const turn = lastTurnIdRef.current === undefined ? undefined : turnElements.current.get(lastTurnIdRef.current);
    const last = turn?.lastElementChild as HTMLElement | null | undefined;
    const end = last ? last.offsetTop + last.offsetHeight : scroller.scrollHeight - bottomInsetRef.current;
    const visibleEnd = scroller.scrollTop + scroller.clientHeight - bottomInsetRef.current;
    setIsEndInView(end <= visibleEnd + END_SLACK);
  }, []);

  useIsomorphicLayoutEffect(() => {
    const scroller = scrollerRef.current;
    if (!scroller) {
      return;
    }
    setHeight(scroller.clientHeight);
    if (typeof ResizeObserver === "undefined") {
      return;
    }
    const observer = new ResizeObserver(() => {
      setHeight(scroller.clientHeight);
      checkEnd();
    });
    observer.observe(scroller);
    return () => observer.disconnect();
  }, [checkEnd]);

  // Content that grows without this rendering, such as an answer typing out or an image loading,
  // moves the end too.
  const hasTurns = turns.length > 0;
  useEffect(() => {
    const content = contentRef.current;
    if (!content || typeof ResizeObserver === "undefined") {
      return;
    }
    const observer = new ResizeObserver(() => checkEnd());
    observer.observe(content);
    return () => observer.disconnect();
  }, [checkEnd, hasTurns]);

  // Where the turns in view were, the top one first, so older messages arriving above leave them in place.
  const held = useRef<{ id: string; top: number }[]>([]);
  const noteHeld = useCallback(() => {
    const scroller = scrollerRef.current;
    if (!scroller) {
      return;
    }
    const top = scroller.scrollTop;
    const bottom = top + scroller.clientHeight;
    held.current = [...turnElements.current]
      .map(([id, element]) => ({ element, id }))
      .filter(({ element }) => element.offsetTop + element.offsetHeight > top && element.offsetTop < bottom)
      .sort((a, b) => a.element.offsetTop - b.element.offsetTop)
      .map(({ element, id }) => ({ id, top: element.offsetTop - top }));
  }, []);

  // Noting where the turns are reads the layout of each, so scrolling does it once a frame.
  const scrollFrame = useRef<number | undefined>(undefined);
  const onScroll = () => {
    if (scrollFrame.current !== undefined) {
      return;
    }
    scrollFrame.current = requestAnimationFrame(() => {
      scrollFrame.current = undefined;
      noteHeld();
      checkEnd();
    });
  };
  useEffect(() => () => cancelAnimationFrame(scrollFrame.current ?? 0), []);

  const scrollToEnd = useCallback((smooth: boolean) => {
    const scroller = scrollerRef.current;
    if (scroller) {
      scrollScroller(scroller, scroller.scrollHeight, smooth);
    }
  }, []);

  const firstTurnId = turns[0]?.id;
  const lastTurnId = latest?.id;
  const loadsOlder = hasOlderMessages && turns.length > 0;
  const shown = useRef<{ firstTurnId?: string | undefined; height: number; lastTurnId?: string | undefined; loadsOlder: boolean; mounted: boolean }>({
    height: 0,
    loadsOlder,
    mounted: false,
  });

  // Runs when the turns around what is in view change, not on every render: a reply streaming in
  // grows only the latest turn, which the observers above follow.
  useIsomorphicLayoutEffect(() => {
    const previous = shown.current;
    shown.current = { firstTurnId, height, lastTurnId, loadsOlder, mounted: true };
    const scroller = scrollerRef.current;
    if (!scroller) {
      return;
    }
    if (!previous.mounted || (previous.height === 0 && height > 0)) {
      // Opens at its end, and again once its height is known, which sets where the end is.
      scroller.scrollTop = scroller.scrollHeight;
    } else if (
      previous.firstTurnId !== undefined &&
      (previous.firstTurnId !== firstTurnId || previous.loadsOlder !== loadsOlder) &&
      previous.lastTurnId === lastTurnId
    ) {
      // Older messages arrived above what is in view, or the spinner came or went: the turn at
      // the top goes back to where it was, rather than being pushed.
      const anchor = held.current.find(({ id }) => turnElements.current.has(id));
      const element = anchor && turnElements.current.get(anchor.id);
      if (anchor && element) {
        scroller.scrollTop = element.offsetTop - anchor.top;
      }
    } else if (lastTurnId !== previous.lastTurnId && lastTurnId !== undefined) {
      // A new question pins to the top. A conversation replaced as a whole opens at its end.
      const continues = previous.lastTurnId !== undefined && turnElements.current.has(previous.lastTurnId);
      const element = turnElements.current.get(lastTurnId);
      if (continues && element) {
        scrollScroller(scroller, element.offsetTop, true);
      } else {
        scroller.scrollTop = scroller.scrollHeight;
      }
    }
    noteHeld();
    checkEnd();
  }, [checkEnd, firstTurnId, height, lastTurnId, loadsOlder, noteHeld]);

  // Loads older messages once the spinner above the turns has been in view a moment, and again
  // whenever the first turn changes while it is in view.
  const spinnerRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const spinner = spinnerRef.current;
    const scroller = scrollerRef.current;
    if (!loadsOlder || !spinner || !scroller || typeof IntersectionObserver === "undefined") {
      return;
    }
    let timer: ReturnType<typeof setTimeout> | undefined;
    const observer = new IntersectionObserver(
      ([visible]) => {
        clearTimeout(timer);
        if (visible?.isIntersecting) {
          timer = setTimeout(() => state.loadOlderMessages(), LOAD_OLDER_DELAY_MS);
        }
      },
      { root: scroller },
    );
    observer.observe(spinner);
    return () => {
      clearTimeout(timer);
      observer.disconnect();
    };
  }, [firstTurnId, loadsOlder, state]);

  const renderTurn = (turn: MessageListTurn) => {
    const isLatest = turn.id === lastTurnId;
    return (
      <TurnView
        clock={clock}
        isLatest={isLatest}
        key={turn.id}
        minHeight={isLatest && height ? Math.max(0, height - bottomInset) : undefined}
        offers={offers}
        register={registerTurn}
        showToolCalls={showToolCalls}
        thinking={isLatest && thinking}
        turn={turn}
        ui={ui}
        uiVersion={uiVersion}
      />
    );
  };

  return (
    <div className={cx("str-agents__message-list", className)}>
      <div className="str-agents__message-list__scroller" onScroll={onScroll} ref={scrollerRef}>
        {turns.length === 0 ? (
          // The footer can say why a first message isn't there, such as an error to retry.
          <div className="str-agents__message-list__empty" ref={contentRef} style={{ paddingBottom: bottomInset }}>
            <EmptyView />
            <Footer showToolCalls={showToolCalls} state={state} />
          </div>
        ) : (
          <div className="str-agents__message-list__turns" ref={contentRef} style={{ paddingBottom: bottomInset }}>
            {loadsOlder && (
              <div
                aria-label={strings.loadingOlderMessages}
                className="str-agents__message-list__loading-older"
                ref={spinnerRef}
                role="progressbar"
              >
                <IconLoading />
              </div>
            )}
            {turns.map(renderTurn)}
          </div>
        )}
      </div>
      {!isEndInView && turns.length > 0 && (
        <button
          aria-label={strings.scrollToLatest}
          className="str-agents__message-list__scroll-to-latest"
          onClick={() => scrollToEnd(true)}
          style={{ bottom: bottomInset }}
          title={strings.scrollToLatest}
          type="button"
        >
          <IconArrowDown />
        </button>
      )}
    </div>
  );
};
