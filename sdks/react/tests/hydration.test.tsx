import { act } from "react";
import { hydrateRoot } from "react-dom/client";
import { renderToString } from "react-dom/server";
import { afterEach, describe, expect, it } from "vitest";

import { SpeechToTextButton, StreamingReasoningView } from "../src/index.js";
import { installFakeSpeechRecognition, uninstallFakeSpeechRecognition } from "./fakeSpeechRecognition.js";
import { queryByLabel, waitFor } from "./render.js";

describe("hydration", () => {
  afterEach(() => {
    uninstallFakeSpeechRecognition();
    document.body.innerHTML = "";
  });

  it("hydrates server markup made without speech recognition in a browser that has it, then offers dictation", async () => {
    const ui = (
      <div>
        <StreamingReasoningView isThinking={false} summary="Checked the forecast" text="Check the forecast." duration={2} />
        <SpeechToTextButton onTranscript={() => undefined} />
      </div>
    );
    // The server: no speech recognition.
    const html = renderToString(ui);
    installFakeSpeechRecognition();
    const container = document.createElement("div");
    container.innerHTML = html;
    document.body.append(container);
    const mismatches: unknown[] = [];

    const root = await act(async () => hydrateRoot(container, ui, { onRecoverableError: (error) => mismatches.push(error) }));

    expect(mismatches).toEqual([]);
    await waitFor(() => expect(queryByLabel(container, "Start dictation")).toBeDefined());
    act(() => root.unmount());
  });
});
