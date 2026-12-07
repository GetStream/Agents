//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Asks for a tool call's sign-in, saying which provider it needs and what signing in means,
/// with buttons to connect or to say not now, and whether the answer is on its way or failed.
@available(iOS 15.0, macOS 12.0, *)
public struct AIToolAuthorizationCard: View {
    var authorization: ToolAuthorization
    var connect: @MainActor @Sendable () -> Void
    var decline: @MainActor @Sendable () -> Void

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(
        authorization: ToolAuthorization,
        connect: @escaping @MainActor @Sendable () -> Void,
        decline: @escaping @MainActor @Sendable () -> Void
    ) {
        self.authorization = authorization
        self.connect = connect
        self.decline = decline
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: layout.spacingSm) {
            VStack(alignment: .leading, spacing: layout.spacingXxs) {
                Text(authorization.title)
                    .fontWeight(.semibold)
                    .foregroundStyle(Color(colors.toolApprovalTitle))
                if !authorization.message.isEmpty {
                    Text(authorization.message)
                        .font(fonts.toolApprovalMessage)
                        .foregroundStyle(Color(colors.toolApprovalMessage))
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            HStack(spacing: layout.spacingXs) {
                Button(authorization.isSending ? L10n.ToolAuthorization.connecting : L10n.ToolAuthorization.connect) { connect() }
                    .buttonStyle(.borderedProminent)
                Button(L10n.ToolAuthorization.decline) { decline() }
                    .buttonStyle(.bordered)
                if authorization.isSending {
                    ProgressView().controlSize(.small)
                }
            }
            .controlSize(.small)
            .tint(Color(colors.toolApprovalAccent))
            .disabled(authorization.isSending)
            if authorization.failed {
                Text(L10n.ToolApproval.notSent)
                    .font(fonts.toolApprovalFailure)
                    .foregroundStyle(Color(colors.toolApprovalFailure))
            }
        }
        .font(fonts.messagePart)
        .padding(layout.spacingSm)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color(colors.toolApprovalBackground), in: RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous).strokeBorder(Color(colors.toolApprovalBorder)))
        .accessibilityElement(children: .contain)
    }
}
