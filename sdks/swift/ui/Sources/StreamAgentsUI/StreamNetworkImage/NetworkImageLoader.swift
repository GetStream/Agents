import CoreGraphics
import Foundation

/// A type that loads and caches images.
@available(iOS 15.0, macOS 12.0, *)
protocol NetworkImageLoader: AnyObject, Sendable {
  /// Loads and returns the image from a given URL.
  func image(from url: URL) async throws -> CGImage
}

/// Bridges the nonisolated `NetworkImageLoader` environment default to `RemoteImageLoader.shared`.
@available(iOS 15.0, macOS 12.0, *)
final class DefaultNetworkImageLoader: NetworkImageLoader, Sendable {
  static let shared = DefaultNetworkImageLoader()

  func image(from url: URL) async throws -> CGImage {
    try await RemoteImageLoader.shared.image(from: url)
  }
}

@available(iOS 15.0, macOS 12.0, *)
extension NetworkImageLoader where Self == DefaultNetworkImageLoader {
  /// The shared default network image loader.
  static var `default`: Self {
    .shared
  }
}
