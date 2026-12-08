import { type ReactNode, useSyncExternalStore } from "react";

/**
 * A way to ask that the person picks for their next questions, such as "Think harder", which
 * asks with a `reasoningEffort`. It stays picked until they remove it.
 */
export type ChatOption = {
  readonly id: string;
  /** Its name in the menu, such as "Think harder". */
  readonly title: string;
  /** A line under the title in the menu, such as "Takes longer, for a more thorough answer". */
  readonly description?: string | undefined;
  /** An icon shown in the menu and on the chip. */
  readonly icon?: ReactNode | undefined;
  /** Its name on the chip once picked, such as "Think". `title` by default. */
  readonly shortTitle?: string | undefined;
  /** How hard the model thinks on a question asked with it, such as `high`. */
  readonly reasoningEffort?: string | undefined;
};

/** A file the person picked for their next question. */
export type ComposerAttachment = {
  readonly id: string;
  readonly file: File;
};

/** What the person is writing: `MessageComposerState.getSnapshot()`. */
export type MessageComposerStateValue = {
  readonly text: string;
  readonly attachments: readonly ComposerAttachment[];
  /** The ways to ask the menu offers. */
  readonly chatOptions: readonly ChatOption[];
  readonly selectedChatOption: ChatOption | undefined;
  /** Whether the chat options' menu is open. */
  readonly pickerShown: boolean;
};

const sameChatOptions = (a: readonly ChatOption[], b: readonly ChatOption[]) =>
  a.length === b.length &&
  a.every((option, index) => {
    const other = b[index];
    return (
      option.id === other?.id &&
      option.title === other.title &&
      option.description === other.description &&
      option.shortTitle === other.shortTitle &&
      option.reasoningEffort === other.reasoningEffort
    );
  });

/**
 * What the person is writing in a `MessageComposer`: its text, the files they picked and the way
 * to ask they chose. A composer makes its own unless handed one, such as to fill it from outside
 * or keep a draft across screens.
 */
// Each picked file's key. A count rather than `crypto.randomUUID`, which a page served over
// plain HTTP, such as one on a local network, doesn't have.
let attachmentCount = 0;

export class MessageComposerState {
  private value: MessageComposerStateValue;
  private readonly listeners = new Set<() => void>();

  constructor(initial: Partial<Pick<MessageComposerStateValue, "text" | "chatOptions" | "selectedChatOption">> = {}) {
    this.value = Object.freeze({
      text: initial.text ?? "",
      attachments: [],
      chatOptions: initial.chatOptions ?? [],
      selectedChatOption: initial.selectedChatOption,
      pickerShown: false,
    });
  }

  /** What the person is writing now. */
  getSnapshot = (): MessageComposerStateValue => this.value;

  /** Calls `listener` each time it changes, until the returned function is called. */
  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  setText(text: string): void {
    this.update({ text });
  }

  /** Adds the files the person picked. */
  addFiles(files: Iterable<File>): void {
    const added = [...files].map((file) => ({ id: `attachment-${++attachmentCount}`, file }));
    if (added.length) {
      this.update({ attachments: [...this.value.attachments, ...added] });
    }
  }

  removeAttachment(id: string): void {
    this.update({ attachments: this.value.attachments.filter((attachment) => attachment.id !== id) });
  }

  /** Picks a way to ask, or with undefined, none. */
  selectChatOption(option: ChatOption | undefined): void {
    this.update({ selectedChatOption: option, pickerShown: false });
  }

  /**
   * Offers `chatOptions`. Options equal to those offered, but for their icons, change nothing: an
   * app may write them anew on each render.
   */
  setChatOptions(chatOptions: readonly ChatOption[]): void {
    if (!sameChatOptions(chatOptions, this.value.chatOptions)) {
      this.update({ chatOptions });
    }
  }

  setPickerShown(pickerShown: boolean): void {
    this.update({ pickerShown });
  }

  /** Empties the composer once a question is sent. The way to ask stays picked. */
  clearAfterSending(): void {
    this.update({ text: "", attachments: [] });
  }

  /**
   * Takes out of the composer what was sent, `sent`, as it was when sending began, and keeps
   * whatever the person wrote or added since: their photos are read before a question goes.
   */
  clearSent(sent: Pick<MessageComposerStateValue, "text" | "attachments">): void {
    const { text } = this.value;
    const ids = new Set(sent.attachments.map(({ id }) => id));
    this.update({
      text: text === sent.text ? "" : text.startsWith(sent.text) ? text.slice(sent.text.length).trimStart() : text,
      attachments: this.value.attachments.filter(({ id }) => !ids.has(id)),
    });
  }

  private update(change: Partial<MessageComposerStateValue>): void {
    const next = { ...this.value, ...change };
    if ((Object.keys(change) as (keyof MessageComposerStateValue)[]).every((key) => next[key] === this.value[key])) {
      return;
    }
    this.value = Object.freeze(next);
    this.listeners.forEach((listener) => listener());
  }
}

/** What the person is writing in `composer`, following it as it changes. */
export const useMessageComposerState = (composer: MessageComposerState): MessageComposerStateValue =>
  useSyncExternalStore(composer.subscribe, composer.getSnapshot, composer.getSnapshot);
