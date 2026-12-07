import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/src/rtc/call_phase.dart';

void main() {
  group('CallPhase', () {
    test('enforces lifecycle transitions and generation staleness across all steps', () {
      for (final step in CallStep.values.where((step) => step != CallStep.idle)) {
        expect(CallPhase(step: step).join(), isNull, reason: 'no join starts while ${step.name}');
      }

      final joining = const CallPhase().join()!;
      expect(joining.step, CallStep.joining);
      expect(joining.isCurrent(joining.generation), isTrue);

      final joined = joining.joined(joining.generation)!;
      expect(joined.step, CallStep.joined);

      final retried = joining.failed(joining.generation)!;
      expect(retried.step, CallStep.idle);
      expect(retried.join(), isNotNull);

      final leaving = joining.leave();
      expect(leaving.step, CallStep.leaving);
      expect(leaving.isCurrent(joining.generation), isFalse);
      expect(leaving.joined(joining.generation), isNull);
      expect(leaving.failed(joining.generation), isNull);

      final ended = leaving.left();
      expect(ended.step, CallStep.ended);
      expect(ended.leave().step, CallStep.ended);
    });
  });
}
