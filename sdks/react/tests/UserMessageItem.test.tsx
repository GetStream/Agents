import { type MessageAttachment, previewMessage } from "@stream-io/stream-agents/chat";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";

import { type BranchSwitch, UserMessageItem } from "../src/index.js";
import { byLabel, buttonsNamed, click, keyDown, queryByLabel, render, typeInto, waitFor } from "./render.js";

const message = previewMessage({ id: "q1", role: "user", text: "What time is it?" });

const ATTACHMENTS: MessageAttachment[] = [
  { kind: "image", url: "https://cdn.example.com/a.png", name: "a.png", size: undefined, mimeType: "image/png", extraData: {} },
  { kind: "image", url: "https://cdn.example.com/a.png", name: "again.png", size: undefined, mimeType: "image/png", extraData: {} },
  { kind: "file", url: "3", name: "three.pdf", size: undefined, mimeType: "application/pdf", extraData: {} },
  { kind: "file", url: undefined, name: "none.pdf", size: undefined, mimeType: "application/pdf", extraData: {} },
];

const bubble = (container: HTMLElement) => container.querySelector(".str-agents__user-message__bubble")?.textContent;
const editor = (container: HTMLElement) => queryByLabel(container, "Edit message") as HTMLTextAreaElement | undefined;
const save = (container: HTMLElement) => buttonsNamed(container, "Save")[0]!;

/**
 * A question with its versions, as a conversation keeps them: saving an edit adds a version and
 * shows it, and the switcher shows the others. `editable` false takes the edit away.
 */
const Question = ({ editable = true, first = "What time is it?" }: { editable?: boolean; first?: string }) => {
  const [versions, setVersions] = useState([first]);
  const [index, setIndex] = useState(1);
  const branch: BranchSwitch = {
    index,
    count: versions.length,
    onPrevious: index > 1 ? () => setIndex(index - 1) : undefined,
    onNext: index < versions.length ? () => setIndex(index + 1) : undefined,
  };
  const text = versions[index - 1]!;
  return (
    <UserMessageItem
      attachments={[]}
      branch={branch}
      message={message}
      onEdit={
        editable
          ? (next) => {
              setVersions([...versions, next]);
              setIndex(versions.length + 1);
            }
          : undefined
      }
      text={text}
    />
  );
};

describe("UserMessageItem", () => {
  it("opens an editor filled with the text, focused, and saving it asks the new version", () => {
    const { container } = render(<Question />);
    click(byLabel(container, "Edit"));

    const input = editor(container)!;
    expect(input.value).toBe("What time is it?");
    expect(document.activeElement).toBe(input);
    typeInto(input, "What day is it?");
    click(save(container));

    expect(editor(container)).toBeUndefined();
    expect(bubble(container)).toBe("What day is it?");
    expect(byLabel(container, "Version 2 of 2")).toBeDefined();
    click(byLabel(container, "Previous version"));
    expect(bubble(container)).toBe("What time is it?");
  });

  it("cancels the edit without asking anything", () => {
    const { container } = render(<Question first="Hi" />);
    click(byLabel(container, "Edit"));
    typeInto(editor(container)!, "Hello");
    click(buttonsNamed(container, "Cancel")[0]!);

    expect(editor(container)).toBeUndefined();
    expect(bubble(container)).toBe("Hi");
    expect(container.querySelector('[role="group"]')).toBeNull();
  });

  it("saves on Enter, keeps Shift+Enter for a new line, and cancels on Escape", () => {
    const { container } = render(<Question first="Hi" />);
    click(byLabel(container, "Edit"));
    typeInto(editor(container)!, "Hello");
    keyDown(editor(container)!, { key: "Enter", shiftKey: true });
    expect(editor(container)).toBeDefined();

    keyDown(editor(container)!, { key: "Enter" });
    expect(bubble(container)).toBe("Hello");

    click(byLabel(container, "Edit"));
    typeInto(editor(container)!, "Hey");
    keyDown(editor(container)!, { key: "Escape" });
    expect(editor(container)).toBeUndefined();
    expect(bubble(container)).toBe("Hello");
    expect(byLabel(container, "Version 2 of 2")).toBeDefined();
  });

  it("neither saves nor closes on an Enter or Escape that ends an input method's composition", () => {
    const { container } = render(<Question first="Hi" />);
    click(byLabel(container, "Edit"));
    typeInto(editor(container)!, "こんにちは");
    keyDown(editor(container)!, { key: "Enter", isComposing: true });
    keyDown(editor(container)!, { key: "Escape", isComposing: true });

    expect(editor(container)?.value).toBe("こんにちは");
    expect(container.querySelector('[role="group"]')).toBeNull();
  });

  it("returns focus to the edit button once the editor closes", async () => {
    const { container } = render(<Question first="Hi" />);
    click(byLabel(container, "Edit"));
    typeInto(editor(container)!, "Hello");
    click(save(container));

    await waitFor(() => expect(document.activeElement).toBe(byLabel(container, "Edit")));
  });

  it("does not save the text unchanged, or emptied", () => {
    const { container } = render(<Question first="Hi" />);
    click(byLabel(container, "Edit"));
    expect(save(container)).toHaveProperty("disabled", true);

    typeInto(editor(container)!, " Hi \n");
    expect(save(container)).toHaveProperty("disabled", true);
    keyDown(editor(container)!, { key: "Enter" });
    typeInto(editor(container)!, "   ");
    expect(save(container)).toHaveProperty("disabled", true);
    keyDown(editor(container)!, { key: "Enter" });

    expect(editor(container)).toBeDefined();
    expect(container.querySelector('[role="group"]')).toBeNull();
  });

  it("closes the editor once editing goes away, such as while the agent answers, and offers no edit meanwhile", () => {
    const { container, rerender } = render(<Question first="Hi" />);
    click(byLabel(container, "Edit"));
    typeInto(editor(container)!, "Hello");

    rerender(<Question editable={false} first="Hi" />);
    expect(editor(container)).toBeUndefined();
    expect(queryByLabel(container, "Edit")).toBeUndefined();
    expect(bubble(container)).toBe("Hi");

    rerender(<Question first="Hi" />);
    expect(editor(container)).toBeUndefined();
  });

  it("closes the editor when another version shows, so it can't save over the wrong one", () => {
    const versions = { count: 2, onNext: undefined, onPrevious: undefined };
    const { container, rerender } = render(
      <UserMessageItem attachments={[]} branch={{ ...versions, index: 2 }} message={message} onEdit={() => undefined} text="Hello" />,
    );
    click(byLabel(container, "Edit"));
    typeInto(editor(container)!, "Hello there");

    // Another version that reads the same, as a third edit back to the first words would.
    rerender(<UserMessageItem attachments={[]} branch={{ ...versions, index: 1 }} message={message} onEdit={() => undefined} text="Hello" />);

    expect(editor(container)).toBeUndefined();
    expect(bubble(container)).toBe("Hello");
  });

  it("shows a question on its way as pending, without an edit button when it can't be edited", () => {
    const { container } = render(
      <UserMessageItem attachments={[]} message={previewMessage({ id: "q2", role: "user", text: "Hi", isPending: true })} text="Hi" />,
    );

    expect(container.querySelector(".str-agents__user-message--pending")).not.toBeNull();
    expect(queryByLabel(container, "Edit")).toBeUndefined();
  });

  it("shows the photos sent with the question", () => {
    const { container } = render(
      <UserMessageItem
        attachments={[
          { kind: "image", url: "https://cdn.example.com/a.png", name: "a.png", size: undefined, mimeType: "image/png", extraData: {} },
          { kind: "image", url: "https://cdn.example.com/b.png", name: "b.png", size: undefined, mimeType: "image/png", extraData: {} },
        ]}
        message={message}
        text=""
      />,
    );

    expect([...container.querySelectorAll(".str-agents__user-message__attachments img")].map((image) => image.getAttribute("alt"))).toEqual([
      "a.png",
      "b.png",
    ]);
    expect(container.querySelector(".str-agents__user-message__bubble")).toBeNull();
  });

  it("shows every attachment, two of the same address or one with none among them, without mixing them up", () => {
    const errors = vi.spyOn(console, "error").mockImplementation(() => undefined);
    try {
      const { container } = render(<UserMessageItem attachments={ATTACHMENTS} message={message} text="" />);

      expect(container.querySelector(".str-agents__user-message__attachments")?.children).toHaveLength(4);
      expect(errors.mock.calls.flat().join(" ")).not.toContain("same key");
    } finally {
      errors.mockRestore();
    }
  });
});
