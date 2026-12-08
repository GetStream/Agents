//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsCore
import StreamCore
import SwiftUI

/// The tool calls of the agent's latest answer, displayed inside ``VoiceView`` as the chat's
/// `ToolCallsPanel` shows them: each call's status, title and detail, with a timer that ticks
/// while it runs and its duration once it ended. A few rows show at once, and more scroll, so
/// the indicator and the captions stay where they are.
@available(iOS 15.0, macOS 12.0, *)
public struct VoiceToolCalls: View {
    public let toolCalls: [ToolCall]

    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(toolCalls: [ToolCall]) {
        self.toolCalls = toolCalls
    }

    public var body: some View {
        if !toolCalls.isEmpty {
            ScrollView {
                VStack(alignment: .leading, spacing: layout.spacingXs) {
                    ForEach(toolCalls) { call in
                        VoiceToolCallRow(call: call)
                    }
                }
            }
            .frame(maxHeight: 132)
            .fixedSize(horizontal: false, vertical: true)
        }
    }
}

@available(iOS 15.0, macOS 12.0, *)
private struct VoiceToolCallRow: View {
    let call: ToolCall

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        HStack(alignment: .center, spacing: layout.spacingXs) {
            statusIcon
                .frame(width: layout.iconSizeSm, height: layout.iconSizeSm)
            VStack(alignment: .leading, spacing: layout.spacingXxxs) {
                Text(call.title)
                    .font(tokenFonts.footnote.weight(.medium))
                    .foregroundStyle(Color(colors.toolCallTitle))
                    .lineLimit(1)
                if let detail {
                    Text(detail)
                        .font(fonts.toolCallDetail)
                        .foregroundStyle(call.status == .failed ? Color(colors.toolCallFailure) : Color(colors.toolCallDetail))
                        .lineLimit(2)
                }
            }
            Spacer(minLength: layout.spacingXs)
            VoiceToolCallElapsed(
                call: call,
                font: fonts.toolCallDetail.monospacedDigit(),
                color: Color(colors.toolCallDetail)
            )
        }
        .padding(.horizontal, layout.spacingSm)
        .padding(.vertical, layout.spacingXs)
        .background(
            Color(tokenColors.backgroundCoreSurfaceSubtle),
            in: RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
        )
        .overlay(
            RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
                .strokeBorder(Color(tokenColors.borderCoreDefault), lineWidth: 1)
        )
        .accessibilityElement(children: .combine)
    }

    private var detail: String? {
        switch call.status {
        case .awaitingApproval: call.detail ?? L10n.ToolCall.awaitingApproval
        case .awaitingAuthorization: call.detail ?? L10n.ToolCall.awaitingAuthorization
        case .failed: call.detail ?? L10n.ToolCall.failed
        case .cancelled: call.detail ?? L10n.ToolCall.cancelled
        default: call.detail
        }
    }

    /// A status this SDK doesn't know reads as still in progress.
    @ViewBuilder
    private var statusIcon: some View {
        switch call.status {
        case .completed:
            Image(systemName: "checkmark.circle.fill")
                .font(fonts.toolCallDetail.weight(.semibold))
                .foregroundStyle(Color(colors.toolCallSuccess))
        case .failed:
            Image(systemName: "xmark.circle.fill")
                .font(fonts.toolCallDetail.weight(.semibold))
                .foregroundStyle(Color(colors.toolCallFailure))
        case .cancelled:
            Image(systemName: "minus.circle.fill")
                .font(fonts.toolCallDetail.weight(.semibold))
                .foregroundStyle(Color(colors.toolCallDetail))
        case .awaitingApproval, .awaitingAuthorization:
            Circle()
                .fill(Color(tokenColors.accentWarning))
                .frame(width: layout.spacingXs, height: layout.spacingXs)
        default:
            ProgressView()
                .controlSize(.mini)
                .tint(Color(colors.toolCallAccent))
        }
    }
}

/// The elapsed time alone ticks every 100 ms while a call runs, not its row.
@available(iOS 15.0, macOS 12.0, *)
private struct VoiceToolCallElapsed: View {
    let call: ToolCall
    let font: Font
    let color: Color

    var body: some View {
        if call.isRunning, call.startedAt != nil {
            TimelineView(.periodic(from: .now, by: 0.1)) { context in
                Text(Self.format(call.elapsed(at: context.date), isRunning: true))
                    .font(font)
                    .foregroundStyle(color)
            }
        } else if let duration = call.duration, duration > 0 {
            Text(Self.format(duration, isRunning: false))
                .font(font)
                .foregroundStyle(color)
        }
    }

    /// `"42ms"` for a call done in under 100 ms, `"0.4s"` and `"2.7s"` under a minute, and
    /// `"1m 04s"` from a minute, as the chat's rows read.
    static func format(_ duration: TimeInterval, isRunning: Bool) -> String {
        let clamped = max(0, duration)
        if !isRunning, clamped < 0.1 {
            return "\(max(1, Int((clamped * 1000).rounded())))ms"
        }
        if clamped < 60 {
            return String(format: "%.1fs", clamped)
        }
        let seconds = Int(clamped.rounded(.down))
        return String(format: "%dm %02ds", seconds / 60, seconds % 60)
    }
}
