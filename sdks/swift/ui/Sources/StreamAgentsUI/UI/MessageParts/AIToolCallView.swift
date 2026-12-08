//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// One tool call: what it is doing, where it runs, and how it went.
@available(iOS 15.0, macOS 12.0, *)
public struct AIToolCallView: View {
    var part: ToolCall
    var font: Font?

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.images) private var images
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    /// - Parameter font: The font of the call, `AIAppearance.fonts.messagePart` by default.
    public init(part: ToolCall, font: Font? = nil) {
        self.part = part
        self.font = font
    }

    public var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: layout.spacingXs) {
            icon
                .frame(width: layout.iconSizeSm)
            VStack(alignment: .leading, spacing: layout.spacingXxxs) {
                Text(title)
                    .foregroundStyle(Color(colors.toolCallTitle))
                if let detail {
                    Text(detail)
                        .font(fonts.toolCallDetail)
                        .foregroundStyle(Color(colors.toolCallDetail))
                        .lineLimit(2)
                }
            }
            Spacer(minLength: layout.spacingXs)
            if let duration = part.duration, part.status.isFinished {
                Text(Self.format(duration))
                    .font(fonts.toolCallDetail.monospacedDigit())
                    .foregroundStyle(Color(colors.toolCallDetail))
            }
        }
        .font(font ?? fonts.messagePart)
        .accessibilityElement(children: .combine)
    }

    private var title: String {
        part.title
    }

    private var detail: String? {
        switch part.status {
        case .awaitingApproval: part.detail ?? L10n.ToolCall.awaitingApproval
        case .awaitingAuthorization: part.detail ?? L10n.ToolCall.awaitingAuthorization
        case .failed: part.detail ?? L10n.ToolCall.failed
        case .cancelled: part.detail ?? L10n.ToolCall.cancelled
        default: part.detail
        }
    }

    /// A status this SDK doesn't know reads as still in progress.
    @ViewBuilder private var icon: some View {
        switch part.status {
        case .awaitingApproval:
            images.toolCallAwaitingApproval
                .foregroundStyle(Color(colors.toolCallAccent))
                .modifier(Shimmer(isActive: true, highlight: Color(colors.toolCallTitle)))
        case .awaitingAuthorization:
            images.toolCallAwaitingAuthorization
                .foregroundStyle(Color(colors.toolCallAccent))
                .modifier(Shimmer(isActive: true, highlight: Color(colors.toolCallTitle)))
        case .completed:
            images.toolCallCompleted.font(fonts.toolCallDetail.weight(.bold)).foregroundStyle(Color(colors.toolCallSuccess))
        case .failed:
            images.toolCallFailed.font(fonts.toolCallDetail.weight(.bold)).foregroundStyle(Color(colors.toolCallFailure))
        case .cancelled:
            images.toolCallCancelled.font(fonts.toolCallDetail.weight(.bold)).foregroundStyle(Color(colors.toolCallDetail))
        default:
            ProgressView().controlSize(.mini).tint(Color(colors.toolCallAccent))
        }
    }

    static func format(_ duration: TimeInterval) -> String {
        duration < 1 ? String(format: "%.1fs", duration) : DurationFormatting.minutesAndSeconds(Int(duration.rounded()))
    }
}
