import { AgentSessionState } from "@stream-io/stream-agents/chat";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react-native";
import { Modal } from "react-native";

import { MessageComposer } from "../src/composer/MessageComposer";
import { MessageComposerState } from "../src/composer/MessageComposerState";

type FakeAsset = { base64?: string; fileName?: string | null; mimeType: string; uri: string; width: number; height: number };

// `expo-image-picker` as the app would have it, with a library of one photo and a camera. Like the
// real one, it reads a photo's bytes only when asked to.
jest.mock(
  "expo-image-picker",
  () => {
    const withBytes = (assets: FakeAsset[], options: { base64?: boolean }) =>
      assets.map(({ base64, ...asset }) => (options.base64 ? { ...asset, base64 } : asset));
    const picker = {
      camera: { canAskAgain: false, granted: false },
      library: [{ base64: "AAAA", fileName: "ohrid.jpg", height: 800, mimeType: "image/jpeg", uri: "file:///ohrid.jpg", width: 1200 }],
      shot: [{ base64: "CCCC", fileName: null, height: 600, mimeType: "image/jpeg", uri: "file:///DCIM/shot.jpg", width: 800 }],
      getCameraPermissionsAsync: () => Promise.resolve(picker.camera),
      requestCameraPermissionsAsync: () => Promise.resolve(picker.camera),
      getMediaLibraryPermissionsAsync: () => Promise.resolve({ canAskAgain: true, granted: true }),
      requestMediaLibraryPermissionsAsync: () => Promise.resolve({ canAskAgain: true, granted: true }),
      launchImageLibraryAsync: (options: { base64?: boolean }) =>
        Promise.resolve({ assets: withBytes(picker.library, options), canceled: false }),
      launchCameraAsync: (options: { base64?: boolean }) =>
        Promise.resolve({ assets: withBytes(picker.shot, options), canceled: false }),
    };
    return picker;
  },
  { virtual: true },
);

const fakePicker = (): { camera: { canAskAgain: boolean; granted: boolean } } => require("expo-image-picker");

const setUp = (enableAttachments?: boolean) => {
  const state = AgentSessionState.preview({ messages: [], reply: null });
  const composer = new MessageComposerState();
  render(<MessageComposer composerState={composer} enableAttachments={enableAttachments} state={state} />);
  return { composer, state };
};

const openSheet = async () => {
  await act(async () => {
    fireEvent.press(screen.getByRole("button", { name: "Add attachments" }));
  });
};

// The sheet slides away before its modal goes.
const sheetClosed = () => waitFor(() => expect(screen.UNSAFE_getByType(Modal).props.visible).toBe(false));

describe("MessageComposer with a photo picker", () => {
  // Defect: picked photos not added to the composer, or read without their bytes, which leaves
  // only a local file URL the router can't reach.
  it("adds the photos picked from the library with their bytes, closes the sheet once the picker has, and asks with them", async () => {
    const { composer, state } = setUp();

    await openSheet();
    fireEvent.press(screen.getByRole("button", { name: "Photos" }));
    await sheetClosed();

    expect(composer.getSnapshot().attachments).toEqual([
      expect.objectContaining({ base64: "AAAA", mimeType: "image/jpeg", name: "ohrid.jpg", uri: "file:///ohrid.jpg" }),
    ]);
    expect(composer.getSnapshot().pickerShown).toBe(false);

    fireEvent.press(screen.getByRole("button", { name: "Send" }));
    await waitFor(() =>
      expect(state.state.getLatestValue().messages.at(-1)?.attachments.map(({ url }) => url)).toEqual([
        "data:image/jpeg;base64,AAAA",
      ]),
    );
  });

  // Defect: a camera the person may not use leaves the sheet open, or adds an empty photo; a photo
  // it takes has no name to show or remove it by.
  it("adds nothing when the camera isn't allowed, and a named photo once it is", async () => {
    const { composer } = setUp();
    fakePicker().camera = { canAskAgain: false, granted: false };

    await openSheet();
    fireEvent.press(screen.getByRole("button", { name: "Camera" }));
    await sheetClosed();
    expect(composer.getSnapshot().attachments).toEqual([]);

    fakePicker().camera = { canAskAgain: true, granted: true };
    await openSheet();
    fireEvent.press(screen.getByRole("button", { name: "Camera" }));
    await sheetClosed();

    expect(composer.getSnapshot().attachments).toEqual([
      expect.objectContaining({ base64: "CCCC", name: expect.stringMatching(/^image_.+\.jpg$/), uri: "file:///DCIM/shot.jpg" }),
    ]);
    expect(screen.getByRole("button", { name: `Remove ${composer.getSnapshot().attachments[0]!.name}` })).toBeTruthy();
  });

  // Defect: photos offered though the app turned attachments off.
  it("offers no photos with attachments off", () => {
    setUp(false);

    expect(screen.queryByRole("button", { name: "Add attachments" })).toBeNull();
  });
});
