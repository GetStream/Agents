//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Full-screen error state displayed when a session fails to connect.
///
/// Adapts its icon, title, and message automatically when ``isOffline`` is true.
@available(iOS 15.0, macOS 12.0, *)
public struct SessionErrorState: View {
    public let failed: SessionConnectionState.Failed
    public let onRetry: @MainActor () -> Void
    public let isOffline: Bool

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors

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
        VStack(spacing: 12) {
            ZStack {
                Circle()
                    .fill(Color(tokenColors.backgroundCoreSurfaceSubtle))
                    .frame(width: 56, height: 56)
                Image(systemName: isOffline ? "wifi.slash" : "exclamationmark.triangle")
                    .font(.system(size: 24, weight: .medium))
                    .foregroundStyle(Color(isOffline ? tokenColors.textSecondary : tokenColors.accentError))
            }
            Text(isOffline ? "You're offline" : "Couldn't connect")
                .font(.headline)
                .foregroundStyle(Color(tokenColors.textPrimary))
            Text(failed.message)
                .font(.subheadline)
                .foregroundStyle(Color(tokenColors.textSecondary))
                .multilineTextAlignment(.center)
                .fixedSize(horizontal: false, vertical: true)
            Button("Retry", action: onRetry)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(Color(tokenColors.textOnAccent))
                .padding(.horizontal, 24)
                .padding(.vertical, 10)
                .background(Color(tokenColors.accentPrimary), in: Capsule())
                .padding(.top, 4)
        }
        .padding(32)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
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
        HStack(spacing: 12) {
            Image(systemName: "wifi.slash")
                .font(.system(size: 16, weight: .semibold))
                .foregroundStyle(Color(tokenColors.accentError))
            VStack(alignment: .leading, spacing: 2) {
                Text(title)
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Color(tokenColors.textPrimary))
                Text(message)
                    .font(.caption)
                    .foregroundStyle(Color(tokenColors.textSecondary))
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 8)
            Button(retryLabel, action: onRetry)
                .font(.caption.weight(.semibold))
                .foregroundStyle(Color(tokenColors.accentPrimary))
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(
            Color(tokenColors.accentError).opacity(0.10),
            in: RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
        )
        .overlay(
            RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
                .strokeBorder(Color(tokenColors.accentError).opacity(0.28), lineWidth: 1)
        )
        .padding(.horizontal, layout.spacingMd)
        .padding(.vertical, 6)
    }
}
