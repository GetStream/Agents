import { createContext } from "react";

/** What `UserMessageItem` edits a question in: the `MessageComposerState` a `MessageList` was handed. */
export type EditingComposer = {
  startEditing(text: string, onSave: (text: string) => void): void;
};

export const EditingComposerContext = createContext<EditingComposer | undefined>(undefined);
