//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI
import UIKit

/// Full-screen error state displayed when a session fails to connect.
///
/// Adapts its icon, title, and message automatically when ``isOffline`` is true.
@available(iOS 15.0, macOS 12.0, *)
public struct SessionErrorState: View {
    public let failed: SessionConnectionState.Failed
    public let onRetry: @MainActor () -> Void
    public let isOffline: Bool

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(
        failed: SessionConnectionState.Failed,
        onRetry: @escaping @MainActor () -> Void,
        isOffline: Bool? = nil
    ) {
        self.failed = failed
        self.onRetry = onRetry
        self.isOffline = isOffline ?? failed.isOffline
    }

    public init(
        message: String,
        cause: AgentsError? = nil,
        isOffline: Bool = false,
        onRetry: @escaping @MainActor () -> Void
    ) {
        self.init(
            failed: SessionConnectionState.Failed(message: message, cause: cause, isOffline: isOffline),
            onRetry: onRetry,
            isOffline: isOffline
        )
    }

    public var body: some View {
        VStack(spacing: layout.spacingSm) {
            ZStack {
                Circle()
                    .fill(Color(tokenColors.backgroundCoreSurfaceSubtle))
                    .frame(width: 56, height: 56)
                Image(systemName: isOffline ? "wifi.slash" : "exclamationmark.triangle")
                    .font(tokenFonts.title2.weight(.medium))
                    .foregroundStyle(Color(isOffline ? tokenColors.textSecondary : tokenColors.accentError))
            }
            Text(isOffline ? "You're offline" : "Couldn't connect")
                .font(tokenFonts.headline)
                .foregroundStyle(Color(tokenColors.textPrimary))
            Text(failed.message)
                .font(tokenFonts.subheadline)
                .foregroundStyle(Color(tokenColors.textSecondary))
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
            Button("Retry", action: onRetry)
                .font(tokenFonts.subheadline.weight(.semibold))
                .foregroundStyle(Color(tokenColors.buttonPrimaryTextOnAccent))
                .padding(.horizontal, layout.spacingXl)
                .padding(.vertical, layout.buttonPaddingYMd)
                .background(Color(tokenColors.buttonPrimaryBackground), in: Capsule())
                .padding(.top, layout.spacingXxs)
            if let cause = failed.cause {
                FailureDetails(cause: cause)
            }
        }
        .padding(layout.spacing2xl)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

/// What went wrong for a developer, such as the router's status, its own text and the request id
/// to quote to support, behind a Details button, with a button that copies it.
@available(iOS 15.0, macOS 12.0, *)
struct FailureDetails: View {
    let cause: AgentsError
    var alignment: HorizontalAlignment = .center

    @State private var isShown = false
    @State private var isCopied = false

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        VStack(alignment: alignment, spacing: layout.spacingXxs) {
            Button {
                isShown.toggle()
            } label: {
                HStack(spacing: layout.spacingXxxs) {
                    Text(L10n.Failure.details)
                    Image(systemName: "chevron.down")
                        .rotationEffect(.degrees(isShown ? 180 : 0))
                        .accessibilityHidden(true)
                }
                .font(tokenFonts.caption1.weight(.semibold))
                .foregroundStyle(Color(tokenColors.textSecondary))
            }
            .buttonStyle(.plain)
            if isShown {
                Text(cause.localizedDescription)
                    .font(tokenFonts.caption1)
                    .foregroundStyle(Color(tokenColors.textTertiary))
                    .multilineTextAlignment(alignment == .leading ? .leading : .center)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                Button(isCopied ? L10n.MessageActions.copied : L10n.MessageActions.copy) {
                    UIPasteboard.general.string = cause.localizedDescription
                    isCopied = true
                    Task {
                        try? await Task.sleep(nanoseconds: 1_500_000_000)
                        isCopied = false
                    }
                }
                .font(tokenFonts.caption1.weight(.semibold))
                .foregroundStyle(Color(tokenColors.accentPrimary))
            }
        }
        // In a conversation's banner it sits at the end of the list, so the list scrolls to show
        // it open.
        .preference(key: MessageListEndOpened.self, value: isShown)
    }
}

/// Compact inline banner shown at the top of a conversation when the device loses network
/// connectivity while a session is active.
@available(iOS 15.0, macOS 12.0, *)
public struct OfflineBanner: View {
    public let onRetry: @MainActor () -> Void
    public let title: String
    public let message: String
    public let retryLabel: String

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(
        onRetry: @escaping @MainActor () -> Void,
        title: String = "You're offline",
        message: String = "Check your internet connection and try again.",
        retryLabel: String = "Retry"
    ) {
        self.onRetry = onRetry
        self.title = title
        self.message = message
        self.retryLabel = retryLabel
    }

    public var body: some View {
        HStack(spacing: layout.spacingSm) {
            Image(systemName: "wifi.slash")
                .font(.system(size: layout.iconSizeSm, weight: .semibold))
                .foregroundStyle(Color(tokenColors.accentError))
            VStack(alignment: .leading, spacing: layout.spacingXxxs) {
                Text(title)
                    .font(tokenFonts.subheadline.weight(.semibold))
                    .foregroundStyle(Color(tokenColors.textPrimary))
                Text(message)
                    .font(tokenFonts.caption1)
                    .foregroundStyle(Color(tokenColors.textSecondary))
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: layout.spacingXs)
            Button(retryLabel, action: onRetry)
                .font(tokenFonts.caption1.weight(.semibold))
                .foregroundStyle(Color(tokenColors.accentPrimary))
        }
        .padding(.horizontal, layout.spacingSm)
        .padding(.vertical, layout.spacingXs)
        .background(
            Color(tokenColors.accentError).opacity(0.10),
            in: RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
        )
        .overlay(
            RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
                .strokeBorder(Color(tokenColors.accentError).opacity(0.28), lineWidth: 1)
        )
        .padding(.horizontal, layout.spacingMd)
        .padding(.vertical, layout.spacingXxs)
    }
}
