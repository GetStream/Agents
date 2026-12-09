import { type ReactNode, useSyncExternalStore } from "react";
import { randomUUID } from "@stream-io/stream-agents/react";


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

/** A photo, or another file, the person picked for their next question. */
export type ComposerAttachment = {
  readonly id: string;
  /** Where it is on the device, such as a `file://` URL, or a web URL. */
  readonly uri: string;
  /** Its name, such as the file's. */
  readonly name?: string | undefined;
  /** Its media type, such as `image/jpeg`. A photo from the pickers may have none. */
  readonly mimeType?: string | undefined;
  readonly width?: number | undefined;
  readonly height?: number | undefined;
  /** Its size, in bytes. */
  readonly size?: number | undefined;
  /** Its bytes, in base64, which the pickers read with it so it can be sent inline. */
  readonly base64?: string | undefined;
};

/** A question of the person's they are changing in the composer, which sending saves. */
export type ComposerEditing = {
  /** Saves the person's new text, such as by asking the question again with it. */
  readonly onSave: (text: string) => void;
};

/** What the person is writing: `MessageComposerState.getSnapshot()`. */
export type MessageComposerStateValue = {
  readonly text: string;
  readonly attachments: readonly ComposerAttachment[];
  /** The ways to ask the menu offers. */
  readonly chatOptions: readonly ChatOption[];
  readonly selectedChatOption: ChatOption | undefined;
  /** Whether the sheet of photos and chat options is open. */
  readonly pickerShown: boolean;
  /**
   * The question the person is editing, if they are. The composer says so above the text, with
   * a button that cancels it, and sending saves the edit instead of asking anew.
   */
  readonly editing: ComposerEditing | undefined;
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
 * What the person is writing in a `MessageComposer`: its text, the photos they picked, the way to
 * ask they chose, and the question they are editing. A composer makes its own unless handed one,
 * such as to fill it from outside or keep a draft across screens.
 */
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
      editing: undefined,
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

  /** Adds the photos or files the person picked. */
  addAttachments(attachments: Iterable<Omit<ComposerAttachment, "id">>): void {
    const added = [...attachments].map((attachment) => Object.freeze({ ...attachment, id: randomUUID() }));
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

  /**
   * Puts the text of a question the person sent in the composer to change it: sending then calls
   * `onSave` with the new text rather than asking anew.
   */
  startEditing(text: string, onSave: (text: string) => void): void {
    this.update({ text, editing: Object.freeze({ onSave }) });
  }

  /** Stops editing a question, and empties the composer. */
  cancelEditing(): void {
    if (this.value.editing) {
      this.update({ editing: undefined, text: "" });
    }
  }

  /** Empties the composer once a question, or an edit, is sent. The way to ask stays picked. */
  clearAfterSending(): void {
    this.update({ text: "", attachments: [], editing: undefined });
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
