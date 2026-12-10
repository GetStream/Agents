//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// The row ``MessageComposer`` shows above its text field while it dictates: a button that
/// cancels, the microphone's level, and how long it has been recording.
///
/// The default of ``MessageComposerFactory/makeComposerRecordingView(options:)``. With Reduce
/// Motion on, the level's bars stay still and light up as far as the level reaches.
@available(iOS 15.0, macOS 12.0, *)
public struct DictationRecordingView: View {
    private let options: MessageComposerRecordingViewOptions

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.images) private var images
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(options: MessageComposerRecordingViewOptions) {
        self.options = options
    }

    public var body: some View {
        HStack(spacing: layout.spacingXs) {
            Button(action: options.onCancel) {
                images.composerCancelDictation
                    .font(fonts.composerIcon)
                    .foregroundStyle(Color(colors.composerIcon))
                    .frame(width: layout.iconSizeMd, height: layout.iconSizeMd)
                    .padding(layout.buttonPaddingYSm)
                    .contentShape(Circle())
            }
            .accessibilityLabel(L10n.Composer.cancelDictation)

            DictationLevelView(speechHandler: options.speechHandler)
                .frame(height: layout.iconSizeMd)
                .accessibilityHidden(true)

            TimelineView(.periodic(from: options.startedAt, by: 1)) { context in
                Text(Self.elapsed(context.date.timeIntervalSince(options.startedAt)))
                    .font(fonts.composerDictationTimer)
                    .foregroundStyle(Color(colors.composerDictationTimer))
            }
        }
        .padding(.horizontal, layout.spacingXs)
    }

    // How long it has been recording, as minutes and seconds: "0:07", "1:05".
    static func elapsed(_ interval: TimeInterval) -> String {
        let seconds = Int(max(0, interval))
        return String(format: "%d:%02d", seconds / 60, seconds % 60)
    }
}

// The microphone's level as bars, the newest at the trailing edge, sampled from the speech
// handler while it shows. With Reduce Motion on the bars stay still, and as many light up from
// the leading edge as the level reaches.
@available(iOS 15.0, macOS 12.0, *)
struct DictationLevelView: View {
    let speechHandler: SpeechHandler

    // A level every tenth of a second, as many as the widest row shows.
    private static let sampleInterval: UInt64 = 100_000_000
    private static let capacity = 160

    @State private var levels: [Float] = []
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        let samples = levels
        let reduceMotion = reduceMotion
        let bar = layout.iconStrokeEmphasis
        let step = bar + layout.spacingXxxs
        let lit = Color(colors.composerDictationLevel)
        let track = Color(colors.composerDictationLevelTrack)
        Canvas { context, size in
            let count = max(0, Int((size.width + step - bar) / step))
            let current = samples.last ?? 0
            for slot in 0..<count {
                let x = size.width - bar - CGFloat(slot) * step
                let height: CGFloat
                let color: Color
                if reduceMotion {
                    height = size.height / 2
                    color = Float(count - slot) <= current * Float(count) ? lit : track
                } else if slot < samples.count {
                    height = max(bar, CGFloat(samples[samples.count - 1 - slot]) * size.height)
                    color = lit
                } else {
                    height = bar
                    color = track
                }
                let rect = CGRect(x: x, y: (size.height - height) / 2, width: bar, height: height)
                context.fill(Path(roundedRect: rect, cornerRadius: bar / 2), with: .color(color))
            }
        }
        .task {
            while !Task.isCancelled {
                levels.append(speechHandler.audioLevel)
                if levels.count > Self.capacity {
                    levels.removeFirst(levels.count - Self.capacity)
                }
                try? await Task.sleep(nanoseconds: Self.sampleInterval)
            }
        }
    }
}
