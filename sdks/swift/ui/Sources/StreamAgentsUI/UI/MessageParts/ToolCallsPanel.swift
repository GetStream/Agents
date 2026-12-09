//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

@available(iOS 15.0, macOS 12.0, *)
private struct ShowToolCallsKey: EnvironmentKey {
    static let defaultValue: Bool = true
}

@available(iOS 15.0, macOS 12.0, *)
public extension EnvironmentValues {
    /// Controls visibility of passive tool call status rows inside ``AgentSessionView``,
    /// ``MessageList``, ``AssistantMessageItem``, and ``ToolCallsPanel``. Defaults to `true`.
    /// Interactive approval, authorization, and sign-in retry prompts remain visible even when
    /// `false`.
    var showToolCalls: Bool {
        get { self[ShowToolCallsKey.self] }
        set { self[ShowToolCallsKey.self] = newValue }
    }
}

/// Renders tool call status rows with live ticking elapsed timers for running calls, frozen final
/// durations once finished, and a retry action when a connector sign-in expired or failed.
///
/// Visibility follows `showToolCalls` (defaulting to `@Environment(\.showToolCalls)`).
@available(iOS 15.0, macOS 12.0, *)
public struct ToolCallsPanel: View {
    public let toolCalls: [ToolCall]
    public let showToolCalls: Bool?
    public let containerColor: Color?
    public let borderColor: Color?
    public let onRetryAuthorization: (@MainActor (ToolCall) -> Void)?

    @Environment(\.showToolCalls) private var envShowToolCalls
    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(
        toolCalls: [ToolCall],
        showToolCalls: Bool? = nil,
        containerColor: Color? = nil,
        borderColor: Color? = nil,
        onRetryAuthorization: (@MainActor (ToolCall) -> Void)? = nil
    ) {
        self.toolCalls = toolCalls
        self.showToolCalls = showToolCalls
        self.containerColor = containerColor
        self.borderColor = borderColor
        self.onRetryAuthorization = onRetryAuthorization
    }

    public var body: some View {
        let visible = showToolCalls ?? envShowToolCalls
        if visible, !toolCalls.isEmpty {
            let bg = containerColor ?? Color(tokenColors.backgroundCoreSurfaceSubtle)
            let border = borderColor ?? Color(tokenColors.borderCoreDefault)
            VStack(alignment: .leading, spacing: layout.spacingXs) {
                ForEach(toolCalls) { call in
                    ToolCallStatusRow(
                        call: call,
                        containerColor: bg,
                        borderColor: border,
                        cornerRadius: layout.radiusLg,
                        onRetryAuthorization: onRetryAuthorization
                    )
                }
            }
        }
    }
}

@available(iOS 15.0, macOS 12.0, *)
private struct ToolCallStatusRow: View {
    let call: ToolCall
    let containerColor: Color
    let borderColor: Color
    let cornerRadius: CGFloat
    let onRetryAuthorization: (@MainActor (ToolCall) -> Void)?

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
                if let detail = resolvedDetail {
                    Text(detail)
                        .font(fonts.toolCallDetail)
                        .foregroundStyle(detailColor)
                        .lineLimit(2)
                }
            }
            Spacer(minLength: layout.spacingXs)
            if call.authorization?.canRetry == true, let onRetryAuthorization {
                Button("Try again") {
                    onRetryAuthorization(call)
                }
                .font(fonts.toolCallDetail.weight(.semibold))
                .foregroundStyle(Color(colors.toolCallAccent))
            }
            ToolCallElapsedLabel(
                call: call,
                font: fonts.toolCallDetail.monospacedDigit(),
                color: Color(colors.toolCallDetail)
            )
        }
        .padding(.horizontal, layout.spacingSm)
        .padding(.vertical, layout.spacingXs)
        .background(containerColor, in: RoundedRectangle(cornerRadius: cornerRadius, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: cornerRadius, style: .continuous)
                .strokeBorder(borderColor, lineWidth: 1)
        )
    }

    private var resolvedDetail: String? {
        switch call.status {
        case .awaitingApproval: call.detail ?? "Waiting for approval"
        case .awaitingAuthorization: call.detail ?? "Sign-in required"
        case .failed: call.detail ?? "Failed"
        case .cancelled: call.detail ?? "Cancelled"
        default: call.detail
        }
    }

    private var detailColor: Color {
        switch call.status {
        case .failed: Color(colors.toolCallFailure)
        default: Color(colors.toolCallDetail)
        }
    }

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

/// Isolated ticking timer subview so only the elapsed text re-renders every 100 ms while a tool
/// call is running.
@available(iOS 15.0, macOS 12.0, *)
private struct ToolCallElapsedLabel: View {
    let call: ToolCall
    let font: Font
    let color: Color

    var body: some View {
        if call.isRunning, call.startedAt != nil {
            TimelineView(.periodic(from: .now, by: 0.1)) { context in
                let elapsed = call.elapsed(at: context.date)
                Text(formatToolCallDuration(elapsed, isRunning: true))
                    .font(font)
                    .foregroundStyle(color)
            }
        } else if let duration = call.duration, duration > 0 {
            Text(formatToolCallDuration(duration, isRunning: false))
                .font(font)
                .foregroundStyle(color)
        }
    }
}

/// Formats a tool call duration for display: `"42ms"` for sub-100ms finished calls, `"0.4s"` /
/// `"2.7s"` under a minute, and `"1m 04s"` for a minute or longer.
public func formatToolCallDuration(_ duration: TimeInterval, isRunning: Bool = false) -> String {
    let clamped = max(0, duration)
    if !isRunning, clamped < 0.1 {
        let ms = max(1, Int((clamped * 1000).rounded()))
        return "\(ms)ms"
    }
    if clamped < 60 {
        return String(format: "%.1fs", clamped)
    }
    let totalSeconds = Int(clamped.rounded(.down))
    let minutes = totalSeconds / 60
    let seconds = totalSeconds % 60
    return String(format: "%dm %02ds", minutes, seconds)
}
