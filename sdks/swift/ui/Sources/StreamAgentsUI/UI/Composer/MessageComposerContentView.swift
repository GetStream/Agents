//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

// What a MessageComposer shows, following the composer state it is given.
@available(iOS 15.0, macOS 12.0, *)
struct MessageComposerContentView<Factory: MessageComposerFactory>: View {
    let viewFactory: Factory
    @ObservedObject var composerState: MessageComposerState
    @ObservedObject var speechHandler: SpeechHandler
    let onMessageSend: (MessageData) -> Void
    let onStopGenerating: (() -> Void)?

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.tokens.layout) private var layout
    // While it dictates: when it started recording, and the text before, which cancelling puts back.
    @State private var dictationStartedAt: Date?
    @State private var textBeforeDictation = ""

    var body: some View {
        HStack(alignment: .bottom, spacing: layout.spacingXs) {
            viewFactory.makeLeadingComposerView(
                options: .init(onTap: {
                    composerState.sheetShown = true
                })
            )
            // A smaller view sits level with the field's last line.
            .frame(minHeight: layout.buttonVisualHeightLg)

            VStack(spacing: layout.spacingXs) {
                if speechHandler.isRecording, let dictationStartedAt {
                    viewFactory.makeComposerRecordingView(
                        options: .init(
                            speechHandler: speechHandler,
                            startedAt: dictationStartedAt,
                            onCancel: {
                                // Stopped first, so nothing it still hears comes back after the
                                // text is put back.
                                speechHandler.stop()
                                composerState.text = textBeforeDictation
                            }
                        )
                    )
                }

                viewFactory.makeComposerInputView(
                    options: .init(
                        composerState: composerState,
                        speechHandler: speechHandler,
                        onMessageSend: onMessageSend,
                        onStopGenerating: onStopGenerating
                    )
                )
                // Only the field: a view beside it, such as a filled button, keeps its own colors.
                .foregroundStyle(Color(colors.composerText))
            }

            viewFactory.makeTrailingComposerView(options: .init())
                .frame(minHeight: layout.buttonVisualHeightLg)
        }
        .padding(.horizontal, layout.spacingMd)
        .padding(.vertical, layout.spacingXs)
        .sheet(isPresented: $composerState.sheetShown) {
            let picker = viewFactory.makeComposerPickerView(options: .init(composerState: composerState))
            if #available(iOS 16, *) {
                picker.presentationDetents([.medium, .large])
            } else {
                picker
            }
        }
        .onDisappear {
            // Ends dictation, which silences other audio while it is active, or cancels it while
            // it still waits for a permission or the audio session, so it doesn't start off screen.
            speechHandler.stop()
        }
        .onChange(of: speechHandler.isRecording) { isRecording in
            guard isRecording else {
                dictationStartedAt = nil
                return
            }
            dictationStartedAt = Date()
            textBeforeDictation = composerState.text
            // The keyboard goes down, so tapping into the field is what ends dictation.
            composerState.isTextFieldFocused = false
            UIAccessibility.post(notification: .announcement, argument: L10n.Composer.dictationStarted)
        }
        .onChange(of: composerState.isTextFieldFocused) { isFocused in
            // Tapping into the field ends dictation and keeps what it heard, to edit.
            if isFocused, speechHandler.isRecording {
                speechHandler.stop()
            }
        }
        .onChange(of: ObjectIdentifier(composerState)) { _ in
            // What the person says belongs in the draft they started it in, not another
            // conversation's.
            speechHandler.stop()
        }
        // A stack would split its height evenly between the messages and the composer. Sized
        // first, the field grows to five lines, and gives lines back only on a short screen.
        .layoutPriority(1)
    }
}
