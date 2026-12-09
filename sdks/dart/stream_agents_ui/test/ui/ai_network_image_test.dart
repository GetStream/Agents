import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/src/ui/ai_network_image.dart';

void main() {
  group('AINetworkImage', () {
    testWidgets('decodes at the cache size it is given', (tester) async {
      await tester.pumpWidget(
        const Directionality(
          textDirection: TextDirection.ltr,
          child: AINetworkImage('https://a.dev/x.png', cacheWidth: 120, cacheHeight: 80),
        ),
      );

      final provider = tester.widget<Image>(find.byType(Image)).image as ResizeImage;
      expect(provider.width, 120);
      expect(provider.height, 80);
    });

    testWidgets('decodes at the image size without a cache size', (tester) async {
      await tester.pumpWidget(
        const Directionality(
          textDirection: TextDirection.ltr,
          child: AINetworkImage('https://a.dev/x.png'),
        ),
      );

      expect(tester.widget<Image>(find.byType(Image)).image, isA<NetworkImage>());
    });

    testWidgets('hands the load error to its error builder', (tester) async {
      Object? failure;
      await tester.pumpWidget(
        Directionality(
          textDirection: TextDirection.ltr,
          child: AINetworkImage(
            'https://a.dev/x.png',
            errorBuilder: (context, error, stackTrace) {
              failure = error;
              return const Text('broken');
            },
          ),
        ),
      );
      // The test binding answers every request with a 400, off the fake clock.
      final deadline = DateTime.now().add(const Duration(seconds: 5));
      while (failure == null && DateTime.now().isBefore(deadline)) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 10)));
        await tester.pump();
      }

      expect(find.text('broken'), findsOneWidget);
      expect(failure, isA<NetworkImageLoadException>());
    });
  });
}
