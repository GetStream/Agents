//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

// What sits above the turns in view. When it changes, they would be pushed down or up.
@available(iOS 15.0, macOS 12.0, *)
struct MessageListAbove: Hashable {
    var firstTurnID: AnyHashable?
    var loadsOlder: Bool
}

// The scrolling of a MessageList: it brings a message the person sent to the top, keeps
// what is in view in place as older messages arrive above it, opens a conversation at its end,
// follows what the person opens at the end, and offers a button back to the end.
@available(iOS 15.0, macOS 12.0, *)
struct MessageListScrollView<Content: View>: View {
    var turnIDs: [AnyHashable]
    var above: MessageListAbove
    var positions: AITurnPositions
    // The turns, or what shows while there are none, in a list that tall.
    var content: (CGFloat) -> Content

    @State private var shownAbove: MessageListAbove?
    @State private var lastTurnID: AnyHashable?
    @State private var isEndInView = true
    @State private var isEndOpened = false

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        let animation: Animation? = reduceMotion ? nil : .default
        return GeometryReader { geometry in
            let height = geometry.size.height
            let slack = layout.spacingXl
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(spacing: 0) {
                        content(height)

                        Color.clear
                            .frame(height: 0)
                            .background {
                                GeometryReader { end in
                                    Color.clear.preference(
                                        key: MessageListEndOffset.self,
                                        value: end.frame(in: .named(MessageListEnd.space)).minY
                                    )
                                }
                            }
                    }
                }
                .coordinateSpace(name: MessageListEnd.space)
                .modifier(OpensAtEnd())
                .onPreferenceChange(AITurnFrames.self) { frames in
                    positions.update(frames, height: height)
                }
                .onPreferenceChange(MessageListEndOffset.self) { end in
                    let inView = end <= height + slack
                    guard inView != isEndInView else { return }
                    withAnimation(reduceMotion ? nil : .easeInOut(duration: 0.2)) {
                        isEndInView = inView
                    }
                }
                .onPreferenceChange(MessageListEndOpened.self) { opened in
                    isEndOpened = opened
                }
                .modifier(OnChange(value: isEndOpened) {
                    // What the person opened, such as a failure's details, grew below the
                    // screen: the end of the latest turn comes into view once it is laid out.
                    guard isEndOpened, let last = turnIDs.last else { return }
                    DispatchQueue.main.async {
                        withAnimation(animation) {
                            proxy.scrollTo(last, anchor: .bottom)
                        }
                    }
                })
                .overlay(alignment: .bottom) {
                    if !isEndInView {
                        ScrollToLatestButton {
                            guard let last = turnIDs.last else { return }
                            withAnimation(animation) {
                                proxy.scrollTo(last, anchor: .bottom)
                            }
                        }
                        .padding(.bottom, layout.spacingXs)
                        .transition(.opacity.combined(with: .scale(scale: 0.8)))
                    }
                }
                .onAppear {
                    shownAbove = above
                    lastTurnID = turnIDs.last
                    if let last = turnIDs.last {
                        scrollToEnd(at: last, with: proxy)
                    }
                }
                .modifier(OnChange(value: above) {
                    let previous = shownAbove
                    shownAbove = above
                    // Older messages arrived above what is in view, or the spinner came or went:
                    // the turn at the top goes back to where it was, rather than being pushed.
                    guard previous?.firstTurnID != nil,
                          let held = positions.heldTurn(among: Set(turnIDs)) else {
                        positions.release()
                        return
                    }
                    let anchor = held.anchor(in: height)
                    DispatchQueue.main.async {
                        proxy.scrollTo(held.id, anchor: anchor)
                        positions.release()
                    }
                })
                .modifier(OnChange(value: turnIDs.last) {
                    let scroll = MessageListScroll(previousLastTurnID: lastTurnID, turnIDs: turnIDs)
                    lastTurnID = turnIDs.last
                    // Scrolls once the new turn is laid out, at least as tall as the list.
                    DispatchQueue.main.async {
                        switch scroll {
                        case let .toTop(turnID):
                            withAnimation(animation) {
                                proxy.scrollTo(turnID, anchor: .top)
                            }
                        case .toEnd:
                            if let last = turnIDs.last {
                                scrollToEnd(at: last, with: proxy)
                            }
                        case .none:
                            break
                        }
                    }
                })
            }
        }
    }

    // Shows the end of the latest turn. The turns above it may have only estimated heights until
    // it is laid out, which leaves it short of the end, so it scrolls there again once they are.
    private func scrollToEnd(at last: AnyHashable, with proxy: ScrollViewProxy) {
        proxy.scrollTo(last, anchor: .bottom)
        DispatchQueue.main.async {
            proxy.scrollTo(last, anchor: .bottom)
        }
    }
}

@available(iOS 15.0, macOS 12.0, *)
enum MessageListEnd {
    static let space = "MessageList.scroll"
}

// Whether the person opened something at the end of the list, such as a failure's details,
// which the list then scrolls to show.
@available(iOS 15.0, macOS 12.0, *)
struct MessageListEndOpened: PreferenceKey {
    static let defaultValue = false

    static func reduce(value: inout Bool, nextValue: () -> Bool) {
        value = value || nextValue()
    }
}

// How far down the list's end is, from the top of what is visible.
@available(iOS 15.0, macOS 12.0, *)
private struct MessageListEndOffset: PreferenceKey {
    static let defaultValue: CGFloat = 0

    static func reduce(value: inout CGFloat, nextValue: () -> CGFloat) {
        value = nextValue()
    }
}

// Shows a conversation that is already there at its end from the first frame. Earlier
// systems scroll there as the list appears.
@available(iOS 15.0, macOS 12.0, *)
private struct OpensAtEnd: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 18.0, *) {
            content.defaultScrollAnchor(.bottom, for: .initialOffset)
        } else {
            content
        }
    }
}
